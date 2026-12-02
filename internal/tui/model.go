package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/tmp-it-play/zerogravity/internal/acp"
	"github.com/tmp-it-play/zerogravity/internal/config"
	"github.com/tmp-it-play/zerogravity/internal/router"
)

// SessionClient abstracts *acp.Client for clean TUI unit testing.
type SessionClient interface {
	Initialize(ctx context.Context, clientName, clientVersion string) (*acp.InitializeResult, error)
	NewSessionWithOptions(ctx context.Context, opts acp.NewSessionOptions) (*acp.NewSessionResult, error)
	ListSessions(ctx context.Context, cwd string) ([]acp.SessionSummary, error)
	ResumeSession(ctx context.Context, sessionID, cwd string) (*acp.NewSessionResult, error)
	CloseSession(ctx context.Context, sessionID string) error
	SetMode(ctx context.Context, sessionID, modeID string) error
	SetModel(ctx context.Context, sessionID, modelID string) error
	SetConfigOption(ctx context.Context, sessionID, configID, value string) (*acp.SetConfigOptionResult, error)
	Prompt(ctx context.Context, sessionID, text string) (*acp.PromptResult, error)
	Cancel(sessionID string) error
	Events() <-chan acp.Event
	Close() error
}

// Config configures the Bubble Tea TUI model.
type Config struct {
	Client     SessionClient
	Cwd        string
	GitBranch  string
	AppVersion string
	ClientName string
	Theme      string
	// Background forces the "light" or "dark" theme variant; empty detects it via OSC 11.
	Background string
	// ConfigPath is where /theme persists its choice; empty disables saving.
	ConfigPath string
	// Roles is the role -> model/effort matrix used by /roles and /role.
	Roles router.Matrix
	// ShowThinking / ShowDiffs restore saved transcript display preferences.
	ShowThinking bool
	ShowDiffs    bool
	// SystemPromptAppend is sent once per new session (cache-friendly fixed prefix).
	SystemPromptAppend string
}

// --- Bubble Tea internal messages ---

type sessionReadyMsg struct {
	initRes *acp.InitializeResult
	sessRes *acp.NewSessionResult
	err     error
	isReset bool
	// resumed is set when sessRes came from session/resume.
	resumed *acp.SessionSummary
}

type sessionsLoadedMsg struct {
	sessions []acp.SessionSummary
	err      error
	// openPicker opens the /sessions modal once the list arrives.
	openPicker bool
}

type acpEventMsg struct {
	event acp.Event
}

type promptDoneMsg struct {
	result *acp.PromptResult
	err    error
}

type actionResultMsg struct {
	notice string
	err    error
	config []acp.ConfigOption
	modeID string
	model  string
	role   string
}

type Model struct {
	cfg    Config
	styles Styles

	width  int
	height int
	ready  bool

	// Session state
	connecting      bool
	connected       bool
	agentInfo       acp.AgentInfo
	planTier        string
	sessionID       string
	sessionTitle    string
	currentModelID  string
	availableModels []acp.ModelInfo
	currentModeID   string
	availableModes  []acp.ModeInfo
	configOptions   []acp.ConfigOption
	serverCommands  []acp.AvailableCommand
	usageUsed       int
	usageSize       int
	turns           int
	activeRole      string
	recentSessions  []acp.SessionSummary
	sessionsLoaded  bool

	// Telemetry
	stats        usageStats
	turnStart    time.Time
	firstChunkAt time.Time
	ctxWarned    bool

	// Runtime state
	streaming   bool
	cancelling  bool
	statusErr   string
	shellActive int

	// UI components
	transcript *Transcript
	viewport   viewport.Model
	autoFollow bool
	input      textarea.Model
	spin       spinner.Model

	// Input history
	history      []string
	historyIdx   int
	historyDraft string

	// Overlays
	permQueue  []*acp.PermissionEvent
	activePerm *PermissionPrompt
	selector   *SelectorModal
	// modelPicker is the /model base-model + effort picker.
	modelPicker   *ModelPicker
	rolePicker    *RolePicker
	settingsModal *SettingsModal

	// Slash command palette
	paletteIdx    int
	paletteHidden bool

	// darkBG selects the dark theme variant.
	darkBG bool

	// Double-Esc rewind detection
	lastEsc time.Time
}

const doubleEscWindow = 500 * time.Millisecond

func NewModel(cfg Config) *Model {
	ta := textarea.New()
	ta.Placeholder = "Message the agent  (/ commands, ! shell)"
	ta.ShowLineNumbers = false
	ta.Prompt = "> "
	ta.CharLimit = 0
	ta.SetHeight(1)
	ta.KeyMap.InsertNewline.SetKeys("ctrl+j", "alt+enter", "shift+enter")
	// Real terminal cursor so Windows IME preedit (e.g. Hangul composition) renders at the caret.
	ta.SetVirtualCursor(false)
	ta.Focus()

	sp := spinner.New()
	sp.Spinner = spinner.Spinner{
		Frames: []string{"|", "/", "-", "\\"},
		FPS:    120 * time.Millisecond,
	}

	vp := viewport.New(viewport.WithWidth(80), viewport.WithHeight(20))
	vp.MouseWheelEnabled = true
	vp.MouseWheelDelta = 3

	m := &Model{
		cfg:        cfg,
		connecting: true,
		transcript: NewTranscript(),
		viewport:   vp,
		autoFollow: true,
		input:      ta,
		spin:       sp,
		historyIdx: -1,
	}
	m.transcript.ShowThinking = cfg.ShowThinking
	m.transcript.ShowDiffs = cfg.ShowDiffs
	m.darkBG = cfg.Background == "dark"
	theme, _ := LookupTheme(cfg.Theme, m.darkBG)
	m.applyTheme(theme)
	return m
}

func (m *Model) applyTheme(t Theme) {
	m.styles = NewStyles(t)
	ts := m.input.Styles()
	ts.Focused = textarea.StyleState{
		Prompt:      m.styles.UserMarker,
		Text:        m.styles.Text,
		Placeholder: m.styles.Label,
	}
	ts.Blurred = ts.Focused
	ts.Cursor.Color = m.styles.Theme.Accent
	m.input.SetStyles(ts)
	m.spin.Style = m.styles.StatusBusy
}

func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{
		m.spin.Tick,
		m.bootstrapCmd(false),
	}
	if m.cfg.Background == "" {
		// OSC 11 query; until it answers the light variant is used (it stays legible on dark too).
		cmds = append(cmds, tea.RequestBackgroundColor)
	}
	if m.cfg.Client != nil {
		cmds = append(cmds, waitACPEventCmd(m.cfg.Client.Events()))
	}
	return tea.Batch(cmds...)
}

func (m *Model) bootstrapCmd(isReset bool) tea.Cmd {
	client := m.cfg.Client
	cwd := m.cfg.Cwd
	appVer := m.cfg.AppVersion
	clientName := m.cfg.ClientName
	oldSession := m.sessionID
	sysAppend := m.cfg.SystemPromptAppend
	return func() tea.Msg {
		if client == nil {
			return sessionReadyMsg{err: fmt.Errorf("ACP client is nil"), isReset: isReset}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		var initRes *acp.InitializeResult
		if !isReset {
			var err error
			initRes, err = client.Initialize(ctx, clientName, appVer)
			if err != nil {
				return sessionReadyMsg{err: fmt.Errorf("initialize failed: %w", err), isReset: isReset}
			}
		} else if oldSession != "" {
			_ = client.CloseSession(ctx, oldSession)
		}

		sessRes, err := client.NewSessionWithOptions(ctx, acp.NewSessionOptions{Cwd: cwd, SystemPromptAppend: sysAppend})
		if err != nil {
			return sessionReadyMsg{initRes: initRes, err: fmt.Errorf("session/new failed: %w", err), isReset: isReset}
		}
		return sessionReadyMsg{
			initRes: initRes,
			sessRes: sessRes,
			isReset: isReset,
		}
	}
}

func waitACPEventCmd(ch <-chan acp.Event) tea.Cmd {
	if ch == nil {
		return nil
	}
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return acpEventMsg{event: acp.ClosedEvent{}}
		}
		return acpEventMsg{event: ev}
	}
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.ready = true
		m.recalcLayout()
		m.refreshViewport()
		return m, nil

	case tea.BackgroundColorMsg:
		if m.cfg.Background == "" && msg.IsDark() != m.darkBG {
			m.darkBG = msg.IsDark()
			theme, _ := LookupTheme(m.styles.Theme.Name, m.darkBG)
			m.applyTheme(theme)
			m.refreshViewport()
		}
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd

	case sessionReadyMsg:
		m.connecting = false
		if msg.err != nil {
			m.statusErr = msg.err.Error()
			m.transcript.AddError(msg.err.Error())
			m.refreshViewport()
			return m, nil
		}
		if msg.initRes != nil {
			m.agentInfo = msg.initRes.AgentInfo
		}
		m.connected = true
		m.statusErr = ""
		m.applySessionState(msg.sessRes)
		switch {
		case msg.resumed != nil:
			m.resetSessionStats()
			m.transcript.Clear()
			m.sessionTitle = msg.resumed.Title
			m.transcript.AddSystem(fmt.Sprintf("Resumed session %s %q. The agent keeps its history; earlier messages are not replayed here.",
				shortID(m.sessionID), nonEmpty(msg.resumed.Title, "(untitled)")))
		case msg.isReset:
			m.transcript.AddSystem("Started new session (" + shortID(m.sessionID) + ").")
		}
		m.recalcLayout()
		m.refreshViewport()
		// Load recent sessions in the background so launch is never blocked on it.
		return m, m.listSessionsCmd(false)

	case resumeFailedMsg:
		m.connecting = false
		m.transcript.AddError(msg.err.Error())
		m.refreshViewport()
		return m, nil

	case sessionsLoadedMsg:
		m.sessionsLoaded = true
		if msg.err != nil {
			if msg.openPicker {
				m.transcript.AddError("session/list failed: " + msg.err.Error())
			}
		} else {
			m.recentSessions = workspaceSessions(msg.sessions, m.cfg.Cwd, m.sessionID)
		}
		if msg.openPicker && msg.err == nil {
			m.openSessionPicker()
		}
		m.recalcLayout()
		m.refreshViewport()
		return m, nil

	case acpEventMsg:
		cmd := m.handleACPEvent(msg.event)
		if cmd != nil {
			cmds = append(cmds, cmd)
		}
		if _, closed := msg.event.(acp.ClosedEvent); !closed && m.cfg.Client != nil {
			cmds = append(cmds, waitACPEventCmd(m.cfg.Client.Events()))
		}
		return m, tea.Batch(cmds...)

	case promptDoneMsg:
		m.streaming = false
		m.cancelling = false
		if msg.err != nil {
			m.transcript.FinishAssistant("error", 0)
			m.transcript.AddError(msg.err.Error())
		} else if msg.result != nil {
			tokens := 0
			if msg.result.Usage != nil {
				tokens = msg.result.Usage.TotalTokens
			}
			m.transcript.FinishAssistant(msg.result.StopReason, tokens)
			var ttft, elapsed time.Duration
			if !m.firstChunkAt.IsZero() {
				ttft = m.firstChunkAt.Sub(m.turnStart)
			}
			if !m.turnStart.IsZero() {
				elapsed = time.Since(m.turnStart)
				m.transcript.SetTurnMetrics(elapsed, ttft, msg.result.Usage)
			}
			m.stats.Add(msg.result.Usage, ttft, elapsed)
		} else {
			m.transcript.FinishAssistant("end_turn", 0)
		}
		m.recalcLayout()
		m.refreshViewport()
		return m, nil

	case shellDoneMsg:
		m.shellActive--
		msg.entry.Streaming = false
		msg.entry.Output = msg.output
		msg.entry.ExitCode = msg.exitCode
		m.recalcLayout()
		m.refreshViewport()
		return m, nil

	case actionResultMsg:
		if msg.err != nil {
			m.transcript.AddError(msg.err.Error())
		} else {
			if len(msg.config) > 0 {
				m.configOptions = mergeConfigOptions(m.configOptions, msg.config)
				m.syncModelAndModeFromConfig()
			}
			if msg.modeID != "" {
				m.currentModeID = msg.modeID
			}
			if msg.model != "" {
				m.currentModelID = msg.model
				m.activeRole = msg.role
				m.syncConfigFromModelID()
			}
			if msg.notice != "" {
				m.transcript.AddSystem(msg.notice)
			}
		}
		m.recalcLayout()
		m.refreshViewport()
		return m, nil

	case tea.MouseWheelMsg:
		var cmd tea.Cmd
		m.viewport, cmd = m.viewport.Update(msg)
		m.autoFollow = m.viewport.AtBottom()
		return m, cmd

	case tea.KeyPressMsg:
		return m.handleKeyMsg(msg)
	}

	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	if cmd != nil {
		cmds = append(cmds, cmd)
	}
	return m, tea.Batch(cmds...)
}

func (m *Model) handleKeyMsg(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	// 1. Permission prompt has top priority
	if m.activePerm != nil {
		if key == "ctrl+c" {
			return m, m.resolvePermission(PermissionDecision{Handled: true, Cancelled: true})
		}
		decision := m.activePerm.HandleKey(msg)
		if decision.Handled {
			return m, m.resolvePermission(decision)
		}
		return m, nil
	}

	// 2. Selector modal has next priority
	if m.selector != nil {
		if key == "ctrl+c" {
			m.selector = nil
			m.recalcLayout()
			return m, nil
		}
		decision := m.selector.HandleKey(msg)
		if decision.Closed {
			kind := m.selector.Kind
			m.selector = nil
			m.recalcLayout()
			if decision.Selected != nil {
				return m, m.applySelectorChoice(kind, *decision.Selected)
			}
		}
		return m, nil
	}

	if m.modelPicker != nil {
		decision := m.modelPicker.HandleKey(msg)
		if key == "ctrl+c" {
			decision = ModelPickerDecision{Closed: true}
		}
		if decision.Closed {
			m.modelPicker = nil
			m.recalcLayout()
			if decision.ModelID != "" {
				return m, m.setModelCmd(decision.ModelID)
			}
		}
		return m, nil
	}

	if m.rolePicker != nil {
		decision := m.rolePicker.HandleKey(msg)
		if key == "ctrl+c" {
			decision = RolePickerDecision{Closed: true}
		}
		if decision.Closed {
			m.rolePicker = nil
			m.recalcLayout()
			if decision.Role != nil {
				return m, m.applyRoleCmd(*decision.Role)
			}
		}
		return m, nil
	}

	if m.settingsModal != nil {
		if key == "ctrl+c" {
			m.settingsModal = nil
			m.recalcLayout()
			return m, nil
		}
		action := m.settingsModal.HandleKey(msg, m.settingsItems())
		if action.Closed {
			m.settingsModal = nil
			m.recalcLayout()
			return m, nil
		}
		if action.ToggleID != "" {
			cmd := m.applySettingToggle(action.ToggleID)
			m.recalcLayout()
			return m, cmd
		}
		m.recalcLayout()
		return m, nil
	}

	// 3. Slash command palette
	if matches := m.paletteMatches(); len(matches) > 0 {
		switch key {
		case "up":
			m.paletteIdx = (m.paletteIdx - 1 + len(matches)) % len(matches)
			return m, nil
		case "down":
			m.paletteIdx = (m.paletteIdx + 1) % len(matches)
			return m, nil
		case "tab":
			m.setInput(matches[m.paletteIdx].Name + " ")
			return m, nil
		case "enter":
			m.setInput(matches[m.paletteIdx].Name)
			return m, m.handleSubmit()
		case "esc":
			m.paletteHidden = true
			m.recalcLayout()
			return m, nil
		}
	}

	// 4. Global shortcuts
	switch key {
	case "ctrl+o":
		m.transcript.ToggleDiffs()
		m.refreshViewport()
		return m, nil

	case "ctrl+t":
		shown := m.transcript.ToggleThinking()
		if !m.transcript.HasThinking() {
			state := "expanded"
			if !shown {
				state = "collapsed"
			}
			m.transcript.AddSystem("Thinking display set to " + state + ".")
		}
		m.refreshViewport()
		return m, nil

	case "pgup", "ctrl+u":
		m.viewport.HalfPageUp()
		m.autoFollow = m.viewport.AtBottom()
		return m, nil

	case "pgdown", "ctrl+d":
		m.viewport.HalfPageDown()
		m.autoFollow = m.viewport.AtBottom()
		return m, nil

	case "home":
		if strings.TrimSpace(m.input.Value()) == "" {
			m.viewport.GotoTop()
			m.autoFollow = false
			return m, nil
		}

	case "end":
		if strings.TrimSpace(m.input.Value()) == "" {
			m.viewport.GotoBottom()
			m.autoFollow = true
			return m, nil
		}

	case "esc":
		if m.streaming {
			if !m.cancelling {
				return m, m.cancelActivePromptCmd()
			}
			return m, nil
		}
		now := time.Now()
		if now.Sub(m.lastEsc) <= doubleEscWindow {
			m.lastEsc = time.Time{}
			m.openRewindConfirm()
			return m, nil
		}
		m.lastEsc = now
		return m, nil

	case "ctrl+c":
		if m.streaming {
			if !m.cancelling {
				return m, m.cancelActivePromptCmd()
			}
			return m, nil
		}
		if strings.TrimSpace(m.input.Value()) != "" {
			m.input.Reset()
			m.historyIdx = -1
			m.historyDraft = ""
			m.recalcLayout()
			return m, nil
		}
		return m, tea.Quit
	}

	// 5. Multiline newline shortcuts (Windows Terminal + PowerShell safe)
	if key == "ctrl+j" || key == "shift+enter" || key == "alt+enter" {
		m.input.InsertRune('\n')
		m.recalcLayout()
		return m, nil
	}

	// 6. Submit on Enter
	if key == "enter" {
		return m, m.handleSubmit()
	}

	// 7. Input history navigation at first/last line
	if key == "up" && m.input.Line() == 0 && len(m.history) > 0 {
		if m.historyIdx == -1 {
			m.historyDraft = m.input.Value()
			m.historyIdx = len(m.history) - 1
		} else if m.historyIdx > 0 {
			m.historyIdx--
		}
		m.input.SetValue(m.history[m.historyIdx])
		m.input.CursorEnd()
		m.paletteHidden = true // keep Up/Down on history while recalling "/..." entries
		m.recalcLayout()
		return m, nil
	}
	if key == "down" && m.historyIdx != -1 && m.input.Line() == m.input.LineCount()-1 {
		if m.historyIdx < len(m.history)-1 {
			m.historyIdx++
			m.input.SetValue(m.history[m.historyIdx])
		} else {
			m.historyIdx = -1
			m.input.SetValue(m.historyDraft)
		}
		m.input.CursorEnd()
		m.paletteHidden = true
		m.recalcLayout()
		return m, nil
	}

	// 8. Normal textarea input
	prev := m.input.Value()
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	if m.input.Value() != prev {
		m.paletteIdx = 0
		m.paletteHidden = false
	}
	m.recalcLayout()
	return m, cmd
}

func (m *Model) setInput(v string) {
	m.input.SetValue(v)
	m.input.CursorEnd()
	m.paletteIdx = 0
	m.recalcLayout()
}

// paletteMatches returns the commands to show in the slash palette, or nil when it is closed.
func (m *Model) paletteMatches() []SlashCommand {
	if m.paletteHidden || m.modalOpen() {
		return nil
	}
	matches := MatchSlashCommands(m.input.Value(), m.serverCommands)
	if m.paletteIdx >= len(matches) {
		m.paletteIdx = 0
	}
	return matches
}

func (m *Model) openRewindConfirm() {
	if !m.transcript.HasUserTurn() {
		return
	}
	m.selector = NewSelectorModal(SelectorRewind, "Rewind the last turn?", []SelectorItem{
		{ID: "rewind", Name: "Rewind", Description: "Remove the last prompt and reply here and put the prompt back in the input"},
		{ID: "keep", Name: "Keep"},
	})
	m.recalcLayout()
}

func (m *Model) handleSubmit() tea.Cmd {
	raw := strings.TrimSpace(m.input.Value())
	if raw == "" {
		return nil
	}

	m.pushHistory(raw)
	m.input.Reset()
	m.historyIdx = -1
	m.historyDraft = ""
	m.paletteHidden = false
	m.recalcLayout()

	if strings.HasPrefix(raw, "!") {
		line := strings.TrimSpace(raw[1:])
		if line == "" {
			return nil
		}
		if m.streaming {
			m.transcript.AddSystem("Shell commands run between turns. Wait for the response or press Esc.")
			m.refreshViewport()
			return nil
		}
		entry := m.transcript.AddShell(line)
		m.shellActive++
		m.autoFollow = true
		m.recalcLayout()
		m.refreshViewport()
		return runShellCmd(entry, m.cfg.Cwd, line)
	}

	if cmdName, args, isSlash := ParseSlashCommand(raw); isSlash && IsBuiltinSlashCommand(cmdName) {
		return m.handleBuiltinCommand(cmdName, args)
	}

	if !m.connected || m.sessionID == "" {
		m.transcript.AddError("Not connected to ACP session yet.")
		m.refreshViewport()
		return nil
	}
	if m.streaming {
		m.transcript.AddSystem("A response is already streaming. Press Esc to cancel it first.")
		m.refreshViewport()
		return nil
	}

	m.transcript.AddUser(raw)
	m.transcript.StartAssistant()
	m.turns++
	// Fast path: the prompt goes straight to the one live session, no extra LLM calls.
	m.turnStart = time.Now()
	m.firstChunkAt = time.Time{}
	m.streaming = true
	m.cancelling = false
	m.autoFollow = true
	m.refreshViewport()

	client := m.cfg.Client
	sessionID := m.sessionID
	return func() tea.Msg {
		res, err := client.Prompt(context.Background(), sessionID, raw)
		return promptDoneMsg{result: res, err: err}
	}
}

func (m *Model) handleBuiltinCommand(cmdName, args string) tea.Cmd {
	switch cmdName {
	case "/quit", "/exit":
		return tea.Quit

	case "/help":
		m.transcript.AddSystem(RenderHelpText(len(m.serverCommands)))
		m.autoFollow = true
		m.refreshViewport()
		return nil

	case "/clear":
		if m.streaming {
			m.transcript.AddSystem("Wait for the current turn to finish or press Esc before /clear.")
			m.refreshViewport()
			return nil
		}
		m.transcript.Clear()
		m.sessionTitle = ""
		m.resetSessionStats()
		m.connecting = true
		m.autoFollow = true
		m.refreshViewport()
		return m.bootstrapCmd(true)

	case "/settings", "/config":
		m.settingsModal = NewSettingsModal(SettingsTabConfig)
		m.recalcLayout()
		return nil

	case "/status":
		m.settingsModal = NewSettingsModal(SettingsTabStatus)
		m.recalcLayout()
		return nil

	case "/usage":
		m.settingsModal = NewSettingsModal(SettingsTabUsage)
		m.recalcLayout()
		return nil

	case "/roles":
		m.rolePicker = NewRolePicker(m.roleMatrix().Roles(), buildModelChoices(m.configOptions, m.availableModels), m.activeRole)
		m.recalcLayout()
		return nil

	case "/role":
		if args == "" {
			return m.handleBuiltinCommand("/roles", "")
		}
		role, ok := m.roleMatrix().Get(args)
		if !ok {
			names := []string{}
			for _, r := range m.roleMatrix().Roles() {
				names = append(names, r.Name)
			}
			m.transcript.AddError(fmt.Sprintf("Unknown role %q. Available: %s", args, strings.Join(names, ", ")))
			m.refreshViewport()
			return nil
		}
		return m.applyRoleCmd(role)

	case "/sessions", "/resume":
		if args == "" {
			if !m.sessionsLoaded {
				return m.listSessionsCmd(true)
			}
			m.openSessionPicker()
			return nil
		}
		return m.resumeByPrefix(args)

	case "/mode":
		if args == "" {
			if len(m.availableModes) == 0 {
				m.transcript.AddSystem("No selectable modes reported by ACP server.")
				m.refreshViewport()
				return nil
			}
			items := make([]SelectorItem, 0, len(m.availableModes))
			for _, mode := range m.availableModes {
				items = append(items, SelectorItem{
					ID:          mode.ID,
					Name:        mode.Name,
					Description: mode.Description,
					Active:      mode.ID == m.currentModeID,
				})
			}
			m.selector = NewSelectorModal(SelectorMode, "Select Execution Mode", items)
			m.recalcLayout()
			return nil
		}
		return m.setModeCmd(args)

	case "/model":
		if args == "" {
			models := buildModelChoices(m.configOptions, m.availableModels)
			if len(models) == 0 {
				m.transcript.AddSystem("No selectable models reported by ACP server.")
				m.refreshViewport()
				return nil
			}
			m.modelPicker = NewModelPicker(models, effortLevels(m.configOptions), m.currentModelID, m.currentEffort())
			m.recalcLayout()
			return nil
		}
		return m.setModelCmd(m.resolveModelArg(args))

	case "/effort", "/think":
		opt := m.findConfigOption("thought_level")
		efforts := effortLevels(m.configOptions)
		mc, known := m.currentModelChoice()
		if known {
			efforts = mc.Efforts
		}
		if opt == nil || len(efforts) == 0 {
			m.transcript.AddSystem("Effort levels are not available for " + m.currentModelLabel() + ".")
			m.refreshViewport()
			return nil
		}
		if args == "" {
			items := make([]SelectorItem, 0, len(efforts))
			for _, e := range efforts {
				items = append(items, SelectorItem{ID: e.Value, Name: e.Name, Active: e.Value == m.currentEffort()})
			}
			m.selector = NewSelectorModal(SelectorThink, "Select Effort", items)
			m.recalcLayout()
			return nil
		}
		level := strings.ToLower(args)
		values := make([]string, 0, len(efforts))
		for _, e := range efforts {
			if e.Value == level {
				return m.setConfigOptionCmd("thought_level", level)
			}
			values = append(values, e.Value)
		}
		m.transcript.AddError(fmt.Sprintf("Effort %q is not available for %s (%s).", level, m.currentModelLabel(), strings.Join(values, ", ")))
		m.refreshViewport()
		return nil

	case "/theme":
		if args == "" {
			items := make([]SelectorItem, 0, len(ThemeNames))
			for _, name := range ThemeNames {
				items = append(items, SelectorItem{ID: name, Name: name, Description: themeDescriptions[name], Active: name == m.styles.Theme.Name})
			}
			m.selector = NewSelectorModal(SelectorTheme, "Select Theme", items)
			m.recalcLayout()
			return nil
		}
		m.setTheme(strings.ToLower(args), true)
		return nil
	}
	return nil
}

var themeDescriptions = map[string]string{
	"orbital": "Indigo with cyan, the zerogravity default",
	"violet":  "Violet accents",
	"teal":    "Teal accents",
	"mono":    "Neutral grayscale",
}

func (m *Model) saveConfig(key, val string) error {
	if m.cfg.ConfigPath == "" {
		return nil
	}
	return config.Set(m.cfg.ConfigPath, key, val)
}

func (m *Model) saveConfigBool(key string, val bool) {
	v := "false"
	if val {
		v = "true"
	}
	_ = m.saveConfig(key, v)
}

func (m *Model) setTheme(name string, announce bool) {
	theme, ok := LookupTheme(name, m.darkBG)
	if !ok {
		if announce {
			m.transcript.AddError(fmt.Sprintf("Unknown theme %q. Available: %s", name, strings.Join(ThemeNames, ", ")))
			m.refreshViewport()
		}
		return
	}
	m.applyTheme(theme)
	notice := "Theme set to " + theme.Name + "."
	if err := m.saveConfig("theme", theme.Name); err != nil {
		notice += " (not saved: " + err.Error() + ")"
	}
	if announce {
		m.transcript.AddSystem(notice)
	}
	m.recalcLayout()
	m.refreshViewport()
}

func (m *Model) rewindLastTurn() {
	text, ok := m.transcript.RewindLastTurn()
	if !ok {
		return
	}
	m.turns = max(0, m.turns-1)
	m.setInput(text)
	m.paletteHidden = true
	m.transcript.AddSystem("Rewound the last turn in zgy. The agent still remembers it; use /clear for a fresh context.")
	m.refreshViewport()
}

func (m *Model) applySelectorChoice(kind SelectorKind, item SelectorItem) tea.Cmd {
	switch kind {
	case SelectorTheme:
		m.setTheme(item.ID, true)
	case SelectorRewind:
		if item.ID == "rewind" {
			m.rewindLastTurn()
		}
	case SelectorMode:
		return m.setModeCmd(item.ID)
	case SelectorSession:
		for _, s := range m.recentSessions {
			if s.SessionID == item.ID {
				return m.resumeCmd(s)
			}
		}
	case SelectorThink:
		return m.setConfigOptionCmd("thought_level", item.ID)
	}
	return nil
}

func (m *Model) setModeCmd(modeID string) tea.Cmd {
	client := m.cfg.Client
	sessionID := m.sessionID
	return func() tea.Msg {
		if client == nil || sessionID == "" {
			return actionResultMsg{err: fmt.Errorf("not connected")}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := client.SetMode(ctx, sessionID, modeID); err != nil {
			return actionResultMsg{err: fmt.Errorf("set mode %q: %w", modeID, err)}
		}
		return actionResultMsg{
			modeID: modeID,
			notice: "Mode changed to " + modeID + ".",
		}
	}
}

func (m *Model) setModelCmd(modelID string) tea.Cmd {
	client := m.cfg.Client
	sessionID := m.sessionID
	return func() tea.Msg {
		if client == nil || sessionID == "" {
			return actionResultMsg{err: fmt.Errorf("not connected")}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := client.SetModel(ctx, sessionID, modelID); err != nil {
			return actionResultMsg{err: fmt.Errorf("set model %q: %w", modelID, err)}
		}
		return actionResultMsg{
			model:  modelID,
			notice: "Model changed to " + modelID + ".",
		}
	}
}

func (m *Model) setConfigOptionCmd(configID, value string) tea.Cmd {
	client := m.cfg.Client
	sessionID := m.sessionID
	return func() tea.Msg {
		if client == nil || sessionID == "" {
			return actionResultMsg{err: fmt.Errorf("not connected")}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		res, err := client.SetConfigOption(ctx, sessionID, configID, value)
		if err != nil {
			return actionResultMsg{err: fmt.Errorf("set %s=%q: %w", configID, value, err)}
		}
		var cfg []acp.ConfigOption
		if res != nil {
			cfg = res.ConfigOptions
		}
		return actionResultMsg{
			config: cfg,
			notice: fmt.Sprintf("Updated %s to %s.", configID, value),
		}
	}
}

func (m *Model) cancelActivePromptCmd() tea.Cmd {
	m.cancelling = true
	client := m.cfg.Client
	sessionID := m.sessionID
	return func() tea.Msg {
		if client != nil && sessionID != "" {
			if err := client.Cancel(sessionID); err != nil {
				return actionResultMsg{err: fmt.Errorf("cancel failed: %w", err)}
			}
		}
		return actionResultMsg{}
	}
}

func (m *Model) handleACPEvent(ev acp.Event) tea.Cmd {
	switch e := ev.(type) {
	case acp.UpdateEvent:
		// One agy process can host several sessions; ignore updates for any other one.
		if sid := e.Notification.SessionID; sid != "" && m.sessionID != "" && sid != m.sessionID {
			return nil
		}
		m.applySessionUpdate(e.Notification.Update)
		m.refreshViewport()

	case *acp.PermissionEvent:
		m.permQueue = append(m.permQueue, e)
		if m.activePerm == nil {
			m.activePerm = NewPermissionPrompt(m.permQueue[0])
		}
		m.recalcLayout()
		m.refreshViewport()

	case acp.ClosedEvent:
		m.connected = false
		m.streaming = false
		m.cancelling = false
		msg := "ACP server connection closed."
		if e.Err != nil {
			msg = fmt.Sprintf("ACP server exited: %v", e.Err)
		}
		if strings.TrimSpace(e.Stderr) != "" {
			msg += "\n" + truncateMultiline(e.Stderr, 5, max(24, m.width-8))
		}
		m.statusErr = "disconnected"
		m.transcript.AddError(msg)
		m.refreshViewport()
	}
	return nil
}

func (m *Model) resolvePermission(d PermissionDecision) tea.Cmd {
	if m.activePerm == nil {
		return nil
	}
	ev := m.activePerm.Event
	if len(m.permQueue) > 0 {
		m.permQueue = m.permQueue[1:]
	}
	if len(m.permQueue) > 0 {
		m.activePerm = NewPermissionPrompt(m.permQueue[0])
	} else {
		m.activePerm = nil
	}

	toolTitle := ev.Params.ToolCall.Title
	if toolTitle == "" {
		toolTitle = ev.Params.ToolCall.Name
	}
	if d.Cancelled {
		m.transcript.AddSystem(fmt.Sprintf("Permission cancelled for %s.", toolTitle))
	} else {
		m.transcript.AddSystem(fmt.Sprintf("Permission [%s] selected for %s.", d.OptionLbl, toolTitle))
	}
	m.recalcLayout()
	m.refreshViewport()

	return func() tea.Msg {
		var err error
		if d.Cancelled {
			err = ev.RespondCancelled()
		} else {
			err = ev.RespondSelected(d.OptionID)
		}
		if err != nil {
			return actionResultMsg{err: fmt.Errorf("permission response failed: %w", err)}
		}
		return actionResultMsg{}
	}
}

func (m *Model) applySessionState(res *acp.NewSessionResult) {
	if res == nil {
		return
	}
	m.sessionID = res.SessionID
	m.activeRole = ""
	if res.Models != nil {
		m.currentModelID = res.Models.CurrentModelID
		m.availableModels = res.Models.AvailableModels
	}
	if res.Modes != nil {
		m.currentModeID = res.Modes.CurrentModeID
		m.availableModes = res.Modes.AvailableModes
	}
	if len(res.ConfigOptions) > 0 {
		m.configOptions = res.ConfigOptions
	}
	if tier := parsePlanTier(res.Meta); tier != "" {
		m.planTier = tier
	}
}

func (m *Model) applySessionUpdate(u acp.SessionUpdate) {
	switch u.SessionUpdate {
	case "agent_thought_chunk", "agent_message_chunk", "tool_call":
		if m.streaming && m.firstChunkAt.IsZero() {
			m.firstChunkAt = time.Now()
		}
	}
	switch u.SessionUpdate {
	case "agent_thought_chunk":
		if u.Content != nil && u.Content.Text != "" {
			m.transcript.AppendThought(u.Content.Text)
		}
	case "agent_message_chunk":
		if u.Content != nil && u.Content.Text != "" {
			m.transcript.AppendAssistantText(u.Content.Text)
		}
	case "tool_call", "tool_call_update":
		m.transcript.UpsertToolCall(u)
	case "usage_update":
		m.usageUsed = u.Used
		if u.Size > 0 {
			m.usageSize = u.Size
		}
		if !m.ctxWarned && ctxPercent(m.usageUsed, m.usageSize) >= ctxCritPct {
			m.ctxWarned = true
			m.transcript.AddSystem(fmt.Sprintf("Context is %d%% full. Run %s to keep turns fast and cheap.",
				ctxPercent(m.usageUsed, m.usageSize), m.ctxRemedy(true)))
		}
	case "session_info_update":
		if u.Title != "" {
			m.sessionTitle = u.Title
		}
	case "current_mode_update":
		if u.CurrentModeID != "" {
			m.currentModeID = u.CurrentModeID
		}
	case "config_option_update":
		if len(u.ConfigOptions) > 0 {
			m.configOptions = mergeConfigOptions(m.configOptions, u.ConfigOptions)
			m.syncModelAndModeFromConfig()
		}
	case "available_commands_update":
		m.serverCommands = u.AvailableCommands
	}
}

func (m *Model) syncModelAndModeFromConfig() {
	if modeOpt := m.findConfigOption("mode"); modeOpt != nil && modeOpt.CurrentValue != "" {
		m.currentModeID = modeOpt.CurrentValue
	}
	modelOpt := m.findConfigOption("model")
	thinkOpt := m.findConfigOption("thought_level")
	if modelOpt != nil && modelOpt.CurrentValue != "" {
		candidate := modelOpt.CurrentValue
		if thinkOpt != nil && thinkOpt.CurrentValue != "" {
			combined := candidate + "-" + thinkOpt.CurrentValue
			for _, av := range m.availableModels {
				if av.ModelID == combined {
					m.currentModelID = combined
					return
				}
			}
		}
		for _, av := range m.availableModels {
			if av.ModelID == candidate {
				m.currentModelID = candidate
				return
			}
		}
	}
}

func (m *Model) findConfigOption(id string) *acp.ConfigOption {
	for i := range m.configOptions {
		if m.configOptions[i].ID == id || m.configOptions[i].Category == id {
			return &m.configOptions[i]
		}
	}
	return nil
}

func (m *Model) pushHistory(entry string) {
	if len(m.history) > 0 && m.history[len(m.history)-1] == entry {
		return
	}
	m.history = append(m.history, entry)
	if len(m.history) > 200 {
		m.history = m.history[len(m.history)-200:]
	}
}

func (m *Model) showHeader() bool { return len(m.transcript.Entries) > 0 }

func (m *Model) recalcLayout() {
	if m.width <= 0 || m.height <= 0 {
		return
	}

	m.input.SetWidth(max(16, m.width-6))
	m.input.SetHeight(min(5, max(1, m.input.LineCount())))

	chromeH := 2 + 1 + 1 // input border, status line, hint bar
	if m.showHeader() {
		chromeH += 2 // header + divider
	}
	used := chromeH + m.input.Height()
	if overlay := m.renderOverlay(); overlay != "" {
		used += lipgloss.Height(overlay)
	}
	if m.renderActivity() != "" {
		used++
	}
	m.viewport.SetWidth(m.width)
	m.viewport.SetHeight(max(3, m.height-used))
}

func (m *Model) refreshViewport() {
	if !m.ready {
		return
	}
	m.recalcLayout()
	content := m.transcript.Render(m.viewport.Width(), m.styles, m.renderCockpit(m.viewport.Width()))
	m.viewport.SetContent(content)
	switch {
	case len(m.transcript.Entries) == 0:
		m.viewport.GotoTop() // launch cockpit reads top-down
	case m.autoFollow:
		m.viewport.GotoBottom()
	}
}

func (m *Model) View() tea.View {
	v := tea.NewView("Initializing zgy...")
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	if !m.ready {
		return v
	}

	var sections []string
	if m.showHeader() {
		sections = append(sections, m.renderHeader(), m.renderDivider())
	}
	sections = append(sections, m.viewport.View())
	if activity := m.renderActivity(); activity != "" {
		sections = append(sections, activity)
	}
	if overlay := m.renderOverlay(); overlay != "" {
		sections = append(sections, overlay)
	}
	above := strings.Join(sections, "\n")

	inputStyle := m.styles.InputBox
	if m.streaming || m.connecting {
		inputStyle = m.styles.InputBoxBusy
	}
	v.SetContent(strings.Join([]string{
		above,
		inputStyle.Width(max(20, m.width)).Render(m.input.View()),
		m.renderStatusLine(),
		m.renderHintBar(),
	}, "\n"))
	v.Cursor = m.inputCursor(lipgloss.Height(above), inputStyle)
	return v
}

// inputCursor maps the textarea's caret to screen coordinates so the real terminal
// cursor (and any IME preedit drawn there) sits inside the input box. Hidden while a
// modal owns the keyboard.
func (m *Model) inputCursor(top int, box lipgloss.Style) *tea.Cursor {
	if m.modalOpen() {
		return nil
	}
	c := m.input.Cursor()
	if c == nil {
		return nil
	}
	c.X += box.GetBorderLeftSize() + box.GetPaddingLeft()
	c.Y += top + box.GetBorderTopSize() + box.GetPaddingTop()
	return c
}

func (m *Model) renderOverlay() string {
	switch {
	case m.activePerm != nil:
		return m.activePerm.View(m.width, len(m.permQueue), m.styles)
	case m.settingsModal != nil:
		return m.renderSettingsModal(m.width)
	case m.selector != nil:
		return m.selector.View(m.width, m.styles)
	case m.modelPicker != nil:
		return m.modelPicker.View(m.width, m.styles)
	case m.rolePicker != nil:
		return m.rolePicker.View(m.width, m.styles)
	}
	return m.renderPalette()
}

func (m *Model) modalOpen() bool {
	return m.activePerm != nil || m.settingsModal != nil || m.selector != nil || m.modelPicker != nil || m.rolePicker != nil
}

const paletteRows = 6

func (m *Model) renderPalette() string {
	matches := m.paletteMatches()
	if len(matches) == 0 {
		return ""
	}
	start := max(0, m.paletteIdx-paletteRows+1)
	end := min(len(matches), start+paletteRows)
	nameW := 0
	for _, c := range matches[start:end] {
		nameW = max(nameW, lipgloss.Width(c.Name))
	}
	var lines []string
	for i := start; i < end; i++ {
		c := matches[i]
		cursor, style := "  ", m.styles.ModalItem
		if i == m.paletteIdx {
			cursor, style = "> ", m.styles.ModalSelected
		}
		name := style.Render(cursor + c.Name + strings.Repeat(" ", nameW-lipgloss.Width(c.Name)))
		desc := m.styles.Label.Render(truncateSingleLine(c.Description, max(8, m.width-nameW-12)))
		lines = append(lines, name+"  "+desc)
	}
	if len(matches) > paletteRows {
		lines = append(lines, m.styles.Label.Render(fmt.Sprintf("  %d/%d", m.paletteIdx+1, len(matches))))
	}
	return m.styles.ModalBox.Width(max(28, m.width)).Render(strings.Join(lines, "\n"))
}

// renderActivity summarizes what the current turn is doing, one line above the input.
func (m *Model) renderActivity() string {
	var parts []string
	if m.streaming {
		var e *TranscriptEntry
		if n := len(m.transcript.Entries); n > 0 && m.transcript.Entries[n-1].Role == RoleAssistant {
			e = m.transcript.Entries[n-1]
		}
		switch {
		case m.cancelling:
			parts = append(parts, "cancelling")
		case e != nil && len(e.ToolCalls) > 0:
			done, running := 0, ""
			for _, tc := range e.ToolCalls {
				if tc.Status == "completed" || tc.IsError {
					done++
				} else if running == "" {
					running = nonEmpty(tc.Title, tc.Name)
				}
			}
			s := fmt.Sprintf("tools %d/%d", done, len(e.ToolCalls))
			if running != "" {
				s += "  now: " + running
			}
			parts = append(parts, s)
		case e != nil && e.Text != "":
			parts = append(parts, "writing")
		case e != nil && e.Thinking != "":
			parts = append(parts, "thinking")
		default:
			parts = append(parts, "waiting for agent")
		}
	}
	if m.shellActive > 0 {
		parts = append(parts, "shell running")
	}
	if len(parts) == 0 {
		return ""
	}
	line := m.spin.View() + " " + m.styles.Label.Render(strings.Join(parts, "  |  "))
	return " " + truncateSingleLine(line, max(16, m.width-2))
}

func (m *Model) renderHeader() string {
	left := m.styles.Brand.Render("zgy") + "  " + m.styles.PathText.Render(shortenPath(m.cfg.Cwd))
	if m.cfg.GitBranch != "" {
		left += "  " + m.styles.BranchBadge.Render(m.cfg.GitBranch)
	}
	left = " " + truncateSingleLine(left, max(12, m.width-2))

	right := ""
	if title := m.sessionTitle; title != "" {
		room := m.width - lipgloss.Width(left) - 4
		if room >= 12 {
			right = m.styles.Label.Render(truncateSingleLine(title, room))
		}
	}
	gap := max(1, m.width-lipgloss.Width(left)-lipgloss.Width(right)-1)
	return left + strings.Repeat(" ", gap) + right
}

func (m *Model) renderStatusLine() string {
	mode := nonEmpty(m.currentModeID, "default")
	modelLbl := m.currentModelLabel()
	stat := func(k, v string) string { return m.styles.Label.Render(k+" ") + m.styles.Text.Render(v) }
	segs := []string{
		m.styles.ModelBadge.Render(modelLbl),
		m.styles.Label.Render("mode ") + m.styles.ModeStyle(mode).Render(mode),
	}
	// Only show effort separately when the model label does not already include it in parentheses.
	if eff := m.currentEffort(); eff != "" && !strings.Contains(strings.ToLower(modelLbl), "("+strings.ToLower(eff)+")") {
		if mc, known := m.currentModelChoice(); !known || len(mc.Efforts) > 0 {
			segs = append(segs, stat("effort", eff))
		}
	}
	if m.activeRole != "" {
		segs = append(segs, stat("role", m.activeRole))
	}
	// Context watchdog sits early so narrow terminals never truncate it away.
	if m.usageSize > 0 {
		pct := ctxPercent(m.usageUsed, m.usageSize)
		val := fmt.Sprintf("%s %d%%", formatTokenCount(m.usageUsed), pct)
		switch {
		case pct >= ctxCritPct:
			segs = append(segs, m.styles.StatusError.Render("ctx "+val+" "+m.ctxRemedy(true)))
		case pct >= ctxWarnPct:
			segs = append(segs, m.styles.StatusBusy.Render("ctx "+val+" "+m.ctxRemedy(false)))
		default:
			segs = append(segs, stat("ctx", val))
		}
	}
	segs = append(segs, stat("turn", fmt.Sprint(m.turns)))
	if pct, ok := m.stats.CacheHitRate(); ok {
		segs = append(segs, stat("cache", fmt.Sprintf("%d%%", pct)))
	}

	var state string
	switch {
	case m.statusErr != "":
		state = m.styles.StatusError.Render("error")
	case m.connecting:
		state = m.styles.StatusBusy.Render("connecting")
	case m.activePerm != nil:
		state = m.styles.StatusBusy.Render("needs approval")
	case m.streaming:
		state = m.styles.StatusBusy.Render("working")
	default:
		state = m.styles.StatusIdle.Render("ready")
	}

	right := state + " "
	left := " " + truncateSingleLine(strings.Join(segs, "  "), max(12, m.width-lipgloss.Width(right)-3))
	gap := max(1, m.width-lipgloss.Width(left)-lipgloss.Width(right))
	return left + strings.Repeat(" ", gap) + right
}

func (m *Model) renderDivider() string {
	if !m.autoFollow && len(m.transcript.Entries) > 0 {
		label := " scrolled up - End to return "
		rem := max(2, m.width-lipgloss.Width(label))
		left := rem / 2
		return m.styles.Divider.Render(strings.Repeat("─", left)) +
			m.styles.Label.Render(label) +
			m.styles.Divider.Render(strings.Repeat("─", rem-left))
	}
	return m.styles.Divider.Render(strings.Repeat("─", max(1, m.width)))
}

func (m *Model) renderHintBar() string {
	var hints string
	switch {
	case m.activePerm != nil:
		hints = "Up/Dn select | Enter confirm | 1-9 quick pick | y allow | a always | n reject | Esc cancel"
	case m.settingsModal != nil:
		hints = "<-/-> or Tab switch tab | Up/Dn navigate | Enter toggle | Esc close"
	case m.selector != nil:
		hints = "Up/Dn select | Enter apply | Esc close"
	case m.modelPicker != nil, m.rolePicker != nil:
		hints = "Enter apply | Esc cancel"
	case len(m.paletteMatches()) > 0:
		hints = "Up/Dn pick | Tab complete | Enter run | Esc dismiss"
	case m.streaming:
		hints = "Esc cancel | Ctrl+T thinking | Ctrl+O diffs | PgUp/Dn scroll"
	default:
		hints = "Enter send | Ctrl+J newline | / commands | ! shell | Ctrl+T thinking | Ctrl+O diffs | Esc Esc rewind | Ctrl+C quit"
	}
	return m.styles.HintBar.Render(truncateSingleLine(hints, max(16, m.width-2)))
}

// currentModelChoice returns the base model entry for the active model ID.
func (m *Model) currentModelChoice() (modelChoice, bool) {
	base, _ := splitModelID(m.currentModelID, effortLevels(m.configOptions))
	for _, mc := range buildModelChoices(m.configOptions, m.availableModels) {
		if mc.ID == base || mc.ID == m.currentModelID {
			return mc, true
		}
	}
	return modelChoice{}, false
}

// currentEffort is the effort encoded in the model ID, else the thought_level value.
func (m *Model) currentEffort() string {
	if _, effort := splitModelID(m.currentModelID, effortLevels(m.configOptions)); effort != "" {
		return effort
	}
	if opt := m.findConfigOption("thought_level"); opt != nil {
		return opt.CurrentValue
	}
	return ""
}

// resolveModelArg accepts a full model ID ("gemini-4-carbon-low") or a base model ID
// ("gemini-4-carbon"); bases keep the current effort when supported.
func (m *Model) resolveModelArg(arg string) string {
	arg = strings.TrimSpace(arg)
	for _, a := range m.availableModels {
		if strings.EqualFold(a.ModelID, arg) {
			return a.ModelID
		}
	}
	levels := effortLevels(m.configOptions)
	for _, mc := range buildModelChoices(m.configOptions, m.availableModels) {
		if strings.EqualFold(mc.ID, arg) {
			return mc.modelIDFor(mc.effectiveEffort(m.currentEffort(), levels))
		}
	}
	return arg
}

// syncConfigFromModelID mirrors a set_model result into the model/thought_level options.
func (m *Model) syncConfigFromModelID() {
	base, effort := splitModelID(m.currentModelID, effortLevels(m.configOptions))
	for i := range m.configOptions {
		o := &m.configOptions[i]
		switch {
		case o.ID == "model" || o.Category == "model":
			o.CurrentValue = base
		case effort != "" && (o.ID == "thought_level" || o.Category == "thought_level"):
			o.CurrentValue = effort
		}
	}
}

// mergeConfigOptions updates options by ID so partial responses keep the rest.
func mergeConfigOptions(cur, upd []acp.ConfigOption) []acp.ConfigOption {
	out := append([]acp.ConfigOption(nil), cur...)
	for _, u := range upd {
		replaced := false
		for i := range out {
			if out[i].ID == u.ID {
				if len(u.Options) == 0 {
					u.Options = out[i].Options
				}
				out[i] = u
				replaced = true
				break
			}
		}
		if !replaced {
			out = append(out, u)
		}
	}
	return out
}

func (m *Model) currentModelLabel() string {
	for _, mdl := range m.availableModels {
		if mdl.ModelID == m.currentModelID {
			return mdl.Name
		}
	}
	if m.currentModelID != "" {
		return m.currentModelID
	}
	return "loading..."
}

func shortenPath(p string) string {
	if p == "" {
		return "."
	}
	home, err := os.UserHomeDir()
	if err == nil && home != "" && strings.HasPrefix(strings.ToLower(p), strings.ToLower(home)) {
		rel := p[len(home):]
		if rel == "" {
			return "~"
		}
		return "~" + filepath.ToSlash(rel)
	}
	return filepath.ToSlash(p)
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func nonEmpty(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}
