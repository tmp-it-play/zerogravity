package tui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/tmp-it-play/zerogravity/internal/acp"
)

var skillDomains = []string{"harness", "plan", "code", "ops", "agy"}

var domainKeywords = map[string][]string{
	"plan": {"plan", "grill", "design", "spec", "research", "brainstorm", "think", "architect"},
	"code": {"code", "refactor", "test", "debug", "fix", "review", "lint", "implement", "build"},
	"ops":  {"schedule", "deploy", "git", "release", "commit", "ci", "docker", "monitor", "cron"},
}

// classifySkill files an agy command under a domain by its name, then its description.
func classifySkill(name, desc string) string {
	for _, text := range []string{strings.ToLower(name), strings.ToLower(desc)} {
		for _, d := range []string{"plan", "code", "ops"} {
			for _, kw := range domainKeywords[d] {
				if strings.Contains(text, kw) {
					return d
				}
			}
		}
	}
	return "agy"
}

// skillCatalog groups zgy harness commands and agy skills by domain.
func skillCatalog(server []acp.AvailableCommand) map[string][]string {
	out := map[string][]string{}
	for _, c := range BuiltinCommands {
		if c.Name != "/quit" && c.Name != "/help" && c.Name != "/clear" {
			out["harness"] = append(out["harness"], c.Name)
		}
	}
	for _, sc := range server {
		name := "/" + strings.TrimPrefix(sc.Name, "/")
		if IsBuiltinSlashCommand(name) {
			continue
		}
		d := classifySkill(sc.Name, sc.Description)
		out[d] = append(out[d], name)
	}
	return out
}

const (
	catalogColW    = 22
	catalogColRows = 5
)

func renderCatalog(cat map[string][]string, width int, s Styles) string {
	var cols []string
	for _, d := range skillDomains {
		names := cat[d]
		if len(names) == 0 {
			continue
		}
		lines := []string{s.Label.Render(d)}
		for i, n := range names {
			if i == catalogColRows && len(names) > catalogColRows+1 {
				lines = append(lines, s.Label.Render(fmt.Sprintf("+%d more", len(names)-catalogColRows)))
				break
			}
			lines = append(lines, s.ModalItem.Render(truncateSingleLine(n, catalogColW-2)))
		}
		cols = append(cols, lipgloss.NewStyle().Width(catalogColW).Render(strings.Join(lines, "\n")))
	}
	perRow := max(1, width/catalogColW)
	var rows []string
	for i := 0; i < len(cols); i += perRow {
		rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Top, cols[i:min(i+perRow, len(cols))]...))
	}
	return strings.Join(rows, "\n\n")
}

func card(title string, rows []string, width int, s Styles) string {
	inner := max(8, width-4)
	lines := []string{s.WelcomeTitle.Render(title)}
	for _, r := range rows {
		lines = append(lines, ansi.Truncate(r, inner, "..."))
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(s.Theme.Border).
		Padding(0, 1).Width(width).Render(strings.Join(lines, "\n"))
}

// renderCockpit is the launch screen shown until the first message.
func (m *Model) renderCockpit(width int) string {
	s := m.styles
	w := max(24, width-2)
	kv := func(k, v string) string { return s.Label.Render(padRight(k, 8)) + s.Text.Render(v) }

	var head []string
	if mark := wordmarkFor(w); mark != "" {
		head = append(head, renderWordmark(mark, s.Theme))
	}
	sub := s.Brand.Render("ZEROGRAVITY") + s.Label.Render(" v"+m.cfg.AppVersion+" · ") + s.Text.Render(shortenPath(m.cfg.Cwd))
	if m.cfg.GitBranch != "" {
		sub += " " + s.BranchBadge.Render("["+m.cfg.GitBranch+"]")
	}
	head = append(head, ansi.Truncate(sub, w, "..."))
	switch {
	case m.statusErr != "":
		head = append(head, s.StatusError.Render("agy acp: "+m.statusErr))
	case m.connected && m.agentInfo.Name != "":
		head = append(head, s.Label.Render(fmt.Sprintf("%s %s", m.agentInfo.Name, m.agentInfo.Version)))
	case !m.connected:
		head = append(head, s.Label.Render("connecting to agy acp..."))
	}

	model, effort := m.currentModelLabel(), nonEmpty(m.currentEffort(), "n/a")
	if mc, ok := m.currentModelChoice(); ok {
		model = mc.Name
		if len(mc.Efforts) == 0 {
			effort = "n/a"
		}
	}
	session := []string{
		kv("model", model),
		kv("effort", effort),
		kv("role", nonEmpty(m.activeRole, "-")),
		kv("session", nonEmpty(shortID(m.sessionID), "starting...")),
	}
	if len(m.recentSessions) > 0 {
		last := m.recentSessions[0]
		session = append(session,
			kv("last", nonEmpty(last.Title, "(untitled)")+s.Label.Render("  "+ago(last.UpdatedAt, time.Now()))),
			s.Label.Render("        /resume to continue"))
	} else if m.sessionsLoaded {
		session = append(session, kv("last", s.Label.Render("no earlier sessions here")))
	}

	quick := []string{}
	for _, q := range [][2]string{
		{"/roles", "role matrix"}, {"/resume", "continue a session"}, {"/model", "model and effort"},
		{"/settings", "status, config, usage"}, {"/usage", "context and cache"}, {"/theme", "colors"}, {"/help", "all keys"},
	} {
		quick = append(quick, s.ModalSelected.Render(padRight(q[0], 10))+s.Label.Render(q[1]))
	}

	var cards string
	if w >= 76 {
		lw := w / 2
		cards = lipgloss.JoinHorizontal(lipgloss.Top,
			card("Session", session, lw, s), " ", card("Quick start", quick, w-lw-1, s))
	} else {
		cards = card("Session", session, w, s) + "\n" + card("Quick start", quick, w, s)
	}

	out := []string{"", indentBlock(strings.Join(head, "\n"), 1), "", indentBlock(cards, 1), "",
		" " + s.WelcomeTitle.Render("Skills & workflows"),
		indentBlock(renderCatalog(skillCatalog(m.serverCommands), w, s), 1)}
	return strings.Join(out, "\n")
}

func indentBlock(s string, n int) string {
	pad := strings.Repeat(" ", n)
	return pad + strings.ReplaceAll(s, "\n", "\n"+pad)
}

// workspaceSessions keeps sessions from this workspace (agy may return all of them),
// newest first, excluding the live session.
func workspaceSessions(all []acp.SessionSummary, cwd, currentID string) []acp.SessionSummary {
	key := acp.NormalizeACPCwd(cwd)
	var out []acp.SessionSummary
	for _, s := range all {
		if s.SessionID != currentID && acp.NormalizeACPCwd(s.Cwd) == key {
			out = append(out, s)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return parseTime(out[i].UpdatedAt).After(parseTime(out[j].UpdatedAt)) })
	return out
}

func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

func ago(ts string, now time.Time) string {
	t := parseTime(ts)
	if t.IsZero() {
		return ""
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}
