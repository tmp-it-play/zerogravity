package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tmp-it-play/zerogravity/internal/acp"
	"github.com/tmp-it-play/zerogravity/internal/router"
)

func (m *Model) resetSessionStats() {
	m.usageUsed = 0
	m.turns = 0
	m.stats = usageStats{}
	m.ctxWarned = false
	m.turnStart, m.firstChunkAt = time.Time{}, time.Time{}
}

func (m *Model) roleMatrix() router.Matrix {
	if len(m.cfg.Roles.Roles()) == 0 {
		return router.Default()
	}
	return m.cfg.Roles
}

// ctxRemedy suggests how to free context; agy's own /compact is preferred when offered.
func (m *Model) ctxRemedy(critical bool) string {
	hasCompact := false
	for _, c := range m.serverCommands {
		if strings.TrimPrefix(c.Name, "/") == "compact" {
			hasCompact = true
		}
	}
	switch {
	case hasCompact && critical:
		return "/compact or /clear"
	case hasCompact:
		return "/compact"
	}
	return "/clear"
}

func (m *Model) usageReport() string {
	s := m.stats
	var b strings.Builder
	fmt.Fprintf(&b, "Session usage (%d turns)\n", s.Turns)
	fmt.Fprintf(&b, "  input       %s\n", formatTokenCount(s.Input))
	fmt.Fprintf(&b, "  output      %s\n", formatTokenCount(s.Output))
	fmt.Fprintf(&b, "  thought     %s\n", formatTokenCount(s.Thought))
	fmt.Fprintf(&b, "  cached read %s\n", formatTokenCount(s.Cached))
	if pct, ok := s.CacheHitRate(); ok {
		fmt.Fprintf(&b, "  cache hit   %d%%\n", pct)
	} else {
		b.WriteString("  cache hit   -\n")
	}
	if m.usageSize > 0 {
		fmt.Fprintf(&b, "  context     %s / %s (%d%%)\n", formatTokenCount(m.usageUsed), formatTokenCount(m.usageSize), ctxPercent(m.usageUsed, m.usageSize))
	}
	if avg := s.AvgTTFT(); avg > 0 {
		fmt.Fprintf(&b, "  avg TTFT    %s\n", formatDuration(avg))
	}
	return strings.TrimRight(b.String(), "\n")
}

// applyRoleCmd switches the session to a role's model, walking its fallback chain
// until agy accepts one (failover on unavailable or rejected models).
func (m *Model) applyRoleCmd(role router.Role) tea.Cmd {
	var available func(string) bool
	if len(m.availableModels) > 0 {
		ids := make(map[string]bool, len(m.availableModels))
		for _, a := range m.availableModels {
			ids[a.ModelID] = true
		}
		available = func(id string) bool { return ids[id] }
	}
	chain := router.Candidates(role.Chain(), available)
	if len(chain) == 0 {
		m.transcript.AddError(fmt.Sprintf("No model for role %s is offered by agy (%s).", role.Name, role.Primary))
		m.refreshViewport()
		return nil
	}
	client, sessionID := m.cfg.Client, m.sessionID
	primary := role.Primary.ID()
	return func() tea.Msg {
		if client == nil || sessionID == "" {
			return actionResultMsg{err: fmt.Errorf("not connected")}
		}
		var errs []string
		for _, spec := range chain {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			err := client.SetModel(ctx, sessionID, spec.ID())
			cancel()
			if err != nil {
				errs = append(errs, spec.ID()+": "+err.Error())
				continue
			}
			notice := fmt.Sprintf("Role %s: %s.", role.Name, spec)
			if spec.ID() != primary {
				notice = fmt.Sprintf("Role %s: %s (fallback; %s unavailable).", role.Name, spec, role.Primary)
			}
			return actionResultMsg{model: spec.ID(), role: role.Name, notice: notice}
		}
		return actionResultMsg{err: fmt.Errorf("role %s: every model failed: %s", role.Name, strings.Join(errs, "; "))}
	}
}

func (m *Model) listSessionsCmd(openPicker bool) tea.Cmd {
	client, cwd := m.cfg.Client, m.cfg.Cwd
	if client == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		sessions, err := client.ListSessions(ctx, cwd)
		return sessionsLoadedMsg{sessions: sessions, err: err, openPicker: openPicker}
	}
}

func (m *Model) openSessionPicker() {
	if len(m.recentSessions) == 0 {
		m.transcript.AddSystem("No earlier sessions in this workspace.")
		m.refreshViewport()
		return
	}
	now := time.Now()
	items := make([]SelectorItem, 0, len(m.recentSessions))
	for _, s := range m.recentSessions {
		items = append(items, SelectorItem{
			ID:          s.SessionID,
			Name:        nonEmpty(s.Title, "(untitled)"),
			Description: strings.TrimSpace(shortID(s.SessionID) + "  " + ago(s.UpdatedAt, now)),
		})
	}
	m.selector = NewSelectorModal(SelectorSession, "Resume a session", items)
	m.recalcLayout()
}

// resumeByPrefix resumes the workspace session whose ID starts with prefix; an
// unknown prefix is passed through as a full ID so agy can validate it.
func (m *Model) resumeByPrefix(prefix string) tea.Cmd {
	prefix = strings.ToLower(strings.TrimSpace(prefix))
	var matches []acp.SessionSummary
	for _, s := range m.recentSessions {
		if strings.HasPrefix(strings.ToLower(s.SessionID), prefix) {
			matches = append(matches, s)
		}
	}
	switch len(matches) {
	case 0:
		return m.resumeCmd(acp.SessionSummary{SessionID: prefix})
	case 1:
		return m.resumeCmd(matches[0])
	}
	m.transcript.AddError(fmt.Sprintf("%d sessions start with %q; type more of the ID or use /sessions.", len(matches), prefix))
	m.refreshViewport()
	return nil
}

func (m *Model) resumeCmd(target acp.SessionSummary) tea.Cmd {
	if m.streaming {
		m.transcript.AddSystem("Wait for the current turn to finish or press Esc before resuming.")
		m.refreshViewport()
		return nil
	}
	if target.SessionID == m.sessionID {
		m.transcript.AddSystem("That session is already active.")
		m.refreshViewport()
		return nil
	}
	client, cwd, old := m.cfg.Client, m.cfg.Cwd, m.sessionID
	m.connecting = true
	return func() tea.Msg {
		if client == nil {
			return sessionReadyMsg{err: fmt.Errorf("ACP client is nil")}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		res, err := client.ResumeSession(ctx, target.SessionID, cwd)
		if err != nil {
			// Keep the current session usable when resume fails.
			return resumeFailedMsg{err: fmt.Errorf("session/resume %s: %w", shortID(target.SessionID), err)}
		}
		if old != "" {
			_ = client.CloseSession(ctx, old)
		}
		return sessionReadyMsg{sessRes: res, resumed: &target}
	}
}

type resumeFailedMsg struct{ err error }
