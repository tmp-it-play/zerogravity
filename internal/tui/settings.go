package tui

import (
	"encoding/json"
	"fmt"
	"image/color"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type SettingsTab int

const (
	SettingsTabStatus SettingsTab = iota
	SettingsTabConfig
	SettingsTabUsage
)

var settingsTabLabels = []string{"Status", "Config", "Usage"}

type SettingItemID string

const (
	SettingTheme        SettingItemID = "theme"
	SettingBackground   SettingItemID = "background"
	SettingMode         SettingItemID = "mode"
	SettingEffort       SettingItemID = "effort"
	SettingShowThinking SettingItemID = "show_thinking"
	SettingShowDiffs    SettingItemID = "show_diffs"
	SettingOpenModel    SettingItemID = "open_model"
	SettingOpenRoles    SettingItemID = "open_roles"
)

type SettingItem struct {
	ID       SettingItemID
	Label    string
	Value    string
	Note     string
	Disabled bool
}

type SettingsAction struct {
	Closed   bool
	ToggleID SettingItemID
}

// SettingsModal renders the tabbed Status / Config / Usage panel.
type SettingsModal struct {
	Tab    SettingsTab
	Search string
	Cursor int
	Offset int
}

func NewSettingsModal(tab SettingsTab) *SettingsModal {
	return &SettingsModal{Tab: tab}
}

func (s *SettingsModal) HandleKey(msg tea.KeyPressMsg, items []SettingItem) SettingsAction {
	key := msg.String()
	filtered := filterSettings(items, s.Search)
	if len(filtered) == 0 {
		s.Cursor = 0
		s.Offset = 0
	} else if s.Cursor >= len(filtered) {
		s.Cursor = len(filtered) - 1
	}

	switch key {
	case "esc":
		if s.Tab == SettingsTabConfig && s.Search != "" {
			s.Search = ""
			s.Cursor = 0
			s.Offset = 0
			return SettingsAction{}
		}
		return SettingsAction{Closed: true}

	case "tab", "right":
		s.Tab = SettingsTab((int(s.Tab) + 1) % len(settingsTabLabels))
		return SettingsAction{}

	case "shift+tab", "left":
		s.Tab = SettingsTab((int(s.Tab) - 1 + len(settingsTabLabels)) % len(settingsTabLabels))
		return SettingsAction{}
	}

	if s.Tab != SettingsTabConfig {
		return SettingsAction{}
	}

	switch key {
	case "up":
		if len(filtered) > 0 {
			s.Cursor = (s.Cursor - 1 + len(filtered)) % len(filtered)
			s.ensureVisible()
		}
		return SettingsAction{}

	case "down":
		if len(filtered) > 0 {
			s.Cursor = (s.Cursor + 1) % len(filtered)
			s.ensureVisible()
		}
		return SettingsAction{}

	case "enter", "space":
		if len(filtered) > 0 && s.Cursor >= 0 && s.Cursor < len(filtered) {
			it := filtered[s.Cursor]
			if !it.Disabled {
				return SettingsAction{ToggleID: it.ID}
			}
		}
		return SettingsAction{}

	case "backspace":
		if len(s.Search) > 0 {
			r := []rune(s.Search)
			s.Search = string(r[:len(r)-1])
			s.Cursor = 0
			s.Offset = 0
		}
		return SettingsAction{}

	default:
		if msg.Text != "" && !strings.ContainsAny(msg.Text, "\r\n\t") {
			s.Search += msg.Text
			s.Cursor = 0
			s.Offset = 0
		}
	}
	return SettingsAction{}
}

const maxVisibleSettings = 8

func (s *SettingsModal) ensureVisible() {
	if s.Cursor < s.Offset {
		s.Offset = s.Cursor
	}
	if s.Cursor >= s.Offset+maxVisibleSettings {
		s.Offset = s.Cursor - maxVisibleSettings + 1
	}
	if s.Offset < 0 {
		s.Offset = 0
	}
}

func filterSettings(items []SettingItem, query string) []SettingItem {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return items
	}
	var out []SettingItem
	for _, it := range items {
		if strings.Contains(strings.ToLower(it.Label), q) ||
			strings.Contains(strings.ToLower(it.Value), q) ||
			strings.Contains(strings.ToLower(it.Note), q) {
			out = append(out, it)
		}
	}
	return out
}

func (m *Model) currentModelEfforts() []effortChoice {
	if m.findConfigOption("thought_level") == nil {
		return nil
	}
	if mc, known := m.currentModelChoice(); known {
		return mc.Efforts
	}
	return effortLevels(m.configOptions)
}

func (m *Model) settingsItems() []SettingItem {
	bgVal := nonEmpty(m.cfg.Background, "auto")
	if m.cfg.Background == "" {
		if m.darkBG {
			bgVal = "auto (dark)"
		} else {
			bgVal = "auto (light)"
		}
	}
	effortVal := nonEmpty(m.currentEffort(), "n/a")
	effortDisabled := len(m.currentModelEfforts()) == 0
	effortNote := ""
	if effortDisabled {
		effortNote = fmt.Sprintf("Effort levels are not supported by %s", m.currentModelLabel())
	}
	onOff := func(v bool) string {
		if v {
			return "on"
		}
		return "off"
	}
	modeVal := nonEmpty(m.currentModeID, "default")
	roleVal := nonEmpty(m.activeRole, "manual")
	return []SettingItem{
		{ID: SettingTheme, Label: "Color theme", Value: m.styles.Theme.Name},
		{ID: SettingBackground, Label: "Terminal background", Value: bgVal},
		{ID: SettingMode, Label: "Execution mode", Value: modeVal},
		{ID: SettingEffort, Label: "Effort level", Value: effortVal, Note: effortNote, Disabled: effortDisabled},
		{ID: SettingShowThinking, Label: "Show thinking blocks", Value: onOff(m.transcript.ShowThinking)},
		{ID: SettingShowDiffs, Label: "Expand diffs & shell output", Value: onOff(m.transcript.ShowDiffs)},
		{ID: SettingOpenModel, Label: "Model & effort picker", Value: m.currentModelLabel() + " >"},
		{ID: SettingOpenRoles, Label: "Role matrix", Value: roleVal + " >"},
	}
}

func (m *Model) applySettingToggle(id SettingItemID) tea.Cmd {
	switch id {
	case SettingTheme:
		next := ThemeNames[0]
		for i, name := range ThemeNames {
			if name == m.styles.Theme.Name {
				next = ThemeNames[(i+1)%len(ThemeNames)]
				break
			}
		}
		m.setTheme(next, false)

	case SettingBackground:
		switch m.cfg.Background {
		case "":
			m.cfg.Background = "light"
			m.darkBG = false
		case "light":
			m.cfg.Background = "dark"
			m.darkBG = true
		default:
			m.cfg.Background = ""
		}
		t, _ := LookupTheme(m.styles.Theme.Name, m.darkBG)
		m.applyTheme(t)
		m.saveConfig("background", m.cfg.Background)
		if m.cfg.Background == "" {
			return tea.RequestBackgroundColor
		}

	case SettingMode:
		if len(m.availableModes) == 0 {
			return nil
		}
		next := m.availableModes[0].ID
		for i, md := range m.availableModes {
			if md.ID == m.currentModeID {
				next = m.availableModes[(i+1)%len(m.availableModes)].ID
				break
			}
		}
		return m.setModeCmd(next)

	case SettingEffort:
		efforts := m.currentModelEfforts()
		if len(efforts) == 0 {
			return nil
		}
		cur := m.currentEffort()
		next := efforts[0].Value
		for i, e := range efforts {
			if e.Value == cur {
				next = efforts[(i+1)%len(efforts)].Value
				break
			}
		}
		return m.setConfigOptionCmd("thought_level", next)

	case SettingShowThinking:
		m.transcript.ToggleThinking()
		m.saveConfigBool("show_thinking", m.transcript.ShowThinking)
		m.refreshViewport()

	case SettingShowDiffs:
		m.transcript.ToggleDiffs()
		m.saveConfigBool("show_diffs", m.transcript.ShowDiffs)
		m.refreshViewport()

	case SettingOpenModel:
		m.settingsModal = nil
		return m.handleBuiltinCommand("/model", "")

	case SettingOpenRoles:
		m.settingsModal = nil
		return m.handleBuiltinCommand("/roles", "")
	}
	return nil
}

func (m *Model) renderSettingsModal(width int) string {
	sm := m.settingsModal
	if sm == nil {
		return ""
	}
	s := m.styles
	w := max(36, width)
	inner := max(28, w-4)

	rule := lipgloss.NewStyle().Foreground(s.Theme.Accent).Render(strings.Repeat("─", inner))

	// Tab strip: Settings  [Status]  Config  Usage
	pillFg := color.Color(lipgloss.Color("#FFFFFF"))
	if s.Theme.Dark {
		pillFg = lipgloss.Color("#111827")
	}
	activeTabStyle := lipgloss.NewStyle().Background(s.Theme.Accent).Foreground(pillFg).Bold(true).Padding(0, 1)
	inactiveTabStyle := lipgloss.NewStyle().Foreground(s.Theme.Text).Padding(0, 1)

	tabParts := []string{lipgloss.NewStyle().Foreground(s.Theme.Accent).Bold(true).Render("Settings")}
	for i, lbl := range settingsTabLabels {
		if SettingsTab(i) == sm.Tab {
			tabParts = append(tabParts, activeTabStyle.Render(lbl))
		} else {
			tabParts = append(tabParts, inactiveTabStyle.Render(lbl))
		}
	}
	tabLine := strings.Join(tabParts, " ")

	var body string
	var footer string
	switch sm.Tab {
	case SettingsTabStatus:
		body = m.renderSettingsStatus(inner)
		footer = "<-/-> or Tab to switch · Esc to close"
	case SettingsTabConfig:
		body = m.renderSettingsConfig(inner)
		footer = "Up/Dn navigate · Enter/Space toggle · type to search · <-/-> switch · Esc close"
	case SettingsTabUsage:
		body = m.renderSettingsUsage(inner)
		footer = "<-/-> or Tab to switch · Esc to close"
	}

	content := strings.Join([]string{
		rule,
		tabLine,
		"",
		body,
		"",
		s.Label.Render(ansi.Truncate(footer, inner, "...")),
	}, "\n")

	return lipgloss.NewStyle().Padding(0, 2).Width(w).Render(content)
}

func (m *Model) renderSettingsStatus(width int) string {
	s := m.styles
	const keyW = 16
	valW := max(12, width-keyW)
	row := func(k, v string, muted bool) string {
		val := ansi.Truncate(v, valW, "...")
		vs := s.Text
		if muted {
			vs = s.Label
		}
		return lipgloss.NewStyle().Bold(true).Foreground(s.Theme.Text).Render(padRight(k, keyW)) + vs.Render(val)
	}

	backend := "connecting..."
	backendMuted := true
	if m.statusErr != "" {
		backend = "error: " + m.statusErr
		backendMuted = false
	} else if m.connected {
		backend = strings.TrimSpace(m.agentInfo.Name + " " + m.agentInfo.Version)
		if backend == "" {
			backend = "agy acp"
		}
		backendMuted = false
	}

	sessName := m.sessionTitle
	sessNameMuted := false
	if sessName == "" {
		sessName = "(untitled)"
		sessNameMuted = true
	}

	modelVal := m.currentModelLabel()
	if m.currentModelID != "" && m.currentModelID != modelVal {
		modelVal = fmt.Sprintf("%s (%s)", modelVal, m.currentModelID)
	}
	bgMode := "light"
	if m.darkBG {
		bgMode = "dark"
	}
	cfgSource := nonEmpty(m.cfg.ConfigPath, "(in-memory)")

	lines := []string{
		row("Version:", "zgy "+m.cfg.AppVersion, false),
		row("Backend:", backend, backendMuted),
	}
	if m.planTier != "" {
		lines = append(lines, row("Plan tier:", m.planTier, false))
	}
	lines = append(lines,
		row("Session name:", sessName, sessNameMuted),
		row("Session ID:", nonEmpty(m.sessionID, "-"), m.sessionID == ""),
		row("cwd:", m.cfg.Cwd, false),
	)
	if m.cfg.GitBranch != "" {
		lines = append(lines, row("Git branch:", m.cfg.GitBranch, false))
	}
	lines = append(lines,
		"",
		row("Model:", modelVal, false),
		row("Effort:", nonEmpty(m.currentEffort(), "n/a"), m.currentEffort() == ""),
		row("Mode:", nonEmpty(m.currentModeID, "default"), false),
		row("Active role:", nonEmpty(m.activeRole, "manual"), m.activeRole == ""),
		row("Theme:", fmt.Sprintf("%s (%s)", m.styles.Theme.Name, bgMode), false),
		row("Config path:", shortenPath(cfgSource), false),
	)
	return strings.Join(lines, "\n")
}

func (m *Model) renderSettingsConfig(width int) string {
	sm := m.settingsModal
	s := m.styles

	searchText := s.Label.Render("/ Search settings...")
	if sm.Search != "" {
		searchText = s.Text.Render("/ " + sm.Search)
	}
	searchBox := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(s.Theme.Border).
		Padding(0, 1).
		Width(width).
		Render(ansi.Truncate(searchText, max(8, width-4), "..."))

	filtered := filterSettings(m.settingsItems(), sm.Search)
	if len(filtered) == 0 {
		return searchBox + "\n\n" + s.Label.Render("  No matching settings.")
	}

	labelW := min(32, max(18, width/2))
	valW := max(10, width-labelW-4)
	end := min(len(filtered), sm.Offset+maxVisibleSettings)

	rows := []string{searchBox, ""}
	for i := sm.Offset; i < end; i++ {
		it := filtered[i]
		cursor := "  "
		lblStyle := s.ModalItem
		valStyle := s.Text
		if it.Disabled {
			lblStyle = s.Label
			valStyle = s.Label
		}
		if i == sm.Cursor {
			cursor = "> "
			if !it.Disabled {
				lblStyle = s.ModalSelected
				valStyle = s.ModalSelected
			}
		}
		left := padRight(truncateSingleLine(it.Label, labelW-2), labelW)
		right := truncateSingleLine(it.Value, valW)
		rows = append(rows, lblStyle.Render(cursor+left)+valStyle.Render(right))
		if it.Note != "" {
			rows = append(rows, "  "+s.Label.Render(truncateSingleLine(it.Note, max(10, width-4))))
		}
	}
	if end < len(filtered) {
		rows = append(rows, s.Label.Render(fmt.Sprintf("  v %d more", len(filtered)-end)))
	}
	return strings.Join(rows, "\n")
}

func (m *Model) renderSettingsUsage(width int) string {
	s := m.styles
	barW := min(30, max(14, width-28))

	// 1. Context window meter
	ctxPct := ctxPercent(m.usageUsed, m.usageSize)
	ctxBarColor := s.Theme.Accent
	ctxStatus := "Healthy"
	ctxStatusStyle := s.StatusIdle
	switch {
	case ctxPct >= ctxCritPct:
		ctxBarColor = s.Theme.Err
		ctxStatus = "High context - run " + m.ctxRemedy(true)
		ctxStatusStyle = s.StatusError
	case ctxPct >= ctxWarnPct:
		ctxBarColor = s.Theme.Warn
		ctxStatus = "Growing context - consider " + m.ctxRemedy(false)
		ctxStatusStyle = s.StatusBusy
	}
	ctxSummary := "0 / -"
	if m.usageSize > 0 {
		ctxSummary = fmt.Sprintf("%s / %s tokens", formatTokenCount(m.usageUsed), formatTokenCount(m.usageSize))
	}

	// 2. Prompt cache meter
	cachePct, hasCache := m.stats.CacheHitRate()
	cacheBar := renderProgressBar(0, barW, s.Theme.Info, s.Theme.Border)
	cacheLabel := "- (no turns yet)"
	if hasCache {
		cacheBar = renderProgressBar(cachePct, barW, s.Theme.OK, s.Theme.Border)
		cacheLabel = fmt.Sprintf("%d%% cache hit", cachePct)
	}

	lines := []string{
		lipgloss.NewStyle().Bold(true).Foreground(s.Theme.Text).Render("Context window"),
		fmt.Sprintf("%s  %s  %s",
			renderProgressBar(ctxPct, barW, ctxBarColor, s.Theme.Border),
			lipgloss.NewStyle().Bold(true).Foreground(s.Theme.Text).Render(fmt.Sprintf("%d%% used", ctxPct)),
			s.Label.Render(ctxSummary),
		),
		ctxStatusStyle.Render(ctxStatus),
		"",
		lipgloss.NewStyle().Bold(true).Foreground(s.Theme.Text).Render("Prompt cache efficiency"),
		fmt.Sprintf("%s  %s", cacheBar, s.Text.Render(cacheLabel)),
		s.Label.Render(fmt.Sprintf("Cached read: %s  ·  Fresh input: %s",
			formatTokenCount(m.stats.Cached), formatTokenCount(m.stats.Input))),
		"",
		lipgloss.NewStyle().Bold(true).Foreground(s.Theme.Text).Render(fmt.Sprintf("Session tokens (%d turns)", m.stats.Turns)),
	}

	if m.planTier != "" {
		lines = append(lines, s.Label.Render("Plan tier: ")+s.Text.Render(m.planTier))
	}
	lines = append(lines,
		fmt.Sprintf("%s %s   %s %s",
			s.Label.Render(padRight("Input", 12)), s.Text.Render(padRight(formatTokenCount(m.stats.Input), 8)),
			s.Label.Render(padRight("Cached read", 12)), s.Text.Render(formatTokenCount(m.stats.Cached)),
		),
		fmt.Sprintf("%s %s   %s %s",
			s.Label.Render(padRight("Output", 12)), s.Text.Render(padRight(formatTokenCount(m.stats.Output), 8)),
			s.Label.Render(padRight("Thought", 12)), s.Text.Render(formatTokenCount(m.stats.Thought)),
		),
		fmt.Sprintf("%s %s",
			s.Label.Render(padRight("Total", 12)),
			lipgloss.NewStyle().Bold(true).Foreground(s.Theme.Text).Render(formatTokenCount(m.stats.Total())),
		),
	)

	avgTTFT, avgTurn := "-", "-"
	if d := m.stats.AvgTTFT(); d > 0 {
		avgTTFT = formatDuration(d)
	}
	if d := m.stats.AvgElapsed(); d > 0 {
		avgTurn = formatDuration(d)
	}
	latencyLine := fmt.Sprintf("Avg TTFT: %s  ·  Avg turn: %s", avgTTFT, avgTurn)
	if m.stats.LastElapsed > 0 {
		latencyLine += fmt.Sprintf("  ·  Last: %s", formatDuration(m.stats.LastElapsed))
	}
	lines = append(lines, "", s.Label.Render(ansi.Truncate(latencyLine, width, "...")))

	return strings.Join(lines, "\n")
}

func renderProgressBar(pct, width int, fillColor, trackColor color.Color) string {
	pct = min(100, max(0, pct))
	filled := (pct * width) / 100
	if pct > 0 && filled == 0 {
		filled = 1
	}
	empty := width - filled
	return lipgloss.NewStyle().Foreground(fillColor).Render(strings.Repeat("█", filled)) +
		lipgloss.NewStyle().Foreground(trackColor).Render(strings.Repeat("░", empty))
}

func parsePlanTier(meta json.RawMessage) string {
	if len(meta) == 0 {
		return ""
	}
	var env struct {
		Antigravity struct {
			Tier struct {
				Name string `json:"name"`
			} `json:"tier"`
		} `json:"antigravity"`
	}
	if json.Unmarshal(meta, &env) != nil {
		return ""
	}
	return strings.TrimSpace(env.Antigravity.Tier.Name)
}
