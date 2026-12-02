package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/tmp-it-play/zerogravity/internal/acp"
)

type fakeClient struct {
	mu           sync.Mutex
	events       chan acp.Event
	lastMode     string
	lastModel    string
	lastConfigID string
	lastConfigV  string
	cancelledID  string
	closedID     string
	promptText   string
	promptCh     chan *acp.PromptResult
	sessionOpts  acp.NewSessionOptions
	sessions     []acp.SessionSummary
	resumedID    string
	failModels   map[string]bool
	modelCalls   []string
}

func newFakeClient() *fakeClient {
	return &fakeClient{
		events:   make(chan acp.Event, 32),
		promptCh: make(chan *acp.PromptResult, 4),
	}
}

func (f *fakeClient) Initialize(_ context.Context, _, _ string) (*acp.InitializeResult, error) {
	return &acp.InitializeResult{
		ProtocolVersion: 1,
		AgentInfo:       acp.AgentInfo{Name: "Antigravity ACP Server", Version: "1.5.21"},
	}, nil
}

func (f *fakeClient) ListSessions(_ context.Context, _ string) ([]acp.SessionSummary, error) {
	return f.sessions, nil
}

func (f *fakeClient) ResumeSession(ctx context.Context, sessionID, cwd string) (*acp.NewSessionResult, error) {
	f.mu.Lock()
	f.resumedID = sessionID
	f.mu.Unlock()
	res, _ := f.NewSessionWithOptions(ctx, acp.NewSessionOptions{Cwd: cwd})
	res.SessionID = sessionID
	return res, nil
}

func (f *fakeClient) NewSessionWithOptions(_ context.Context, opts acp.NewSessionOptions) (*acp.NewSessionResult, error) {
	f.mu.Lock()
	f.sessionOpts = opts
	f.mu.Unlock()
	// Mirrors the shape of a real agy acp 1.5.21 session/new response.
	return &acp.NewSessionResult{
		SessionID: "sess-test-1234",
		Models: &acp.ModelsState{
			CurrentModelID: "gemini-4-neon-high",
			AvailableModels: []acp.ModelInfo{
				{ModelID: "gemini-4-neon-high", Name: "Gemini 4 Neon (High)"},
				{ModelID: "gemini-4-neon-xhigh", Name: "Gemini 4 Neon (XHigh)"},
				{ModelID: "gemini-4-neon-medium", Name: "Gemini 4 Neon (Medium)"},
				{ModelID: "gemini-4-neon-low", Name: "Gemini 4 Neon (Low)"},
				{ModelID: "gemini-4-carbon-medium", Name: "Gemini 4 Carbon (Medium)"},
				{ModelID: "gemini-4-carbon-high", Name: "Gemini 4 Carbon (High)"},
				{ModelID: "gemini-4-carbon-low", Name: "Gemini 4 Carbon (Low)"},
				{ModelID: "gemini-pro-orchestrator-neon", Name: "Orchestrator (Neon)"},
				{ModelID: "gemini-pro-orchestrator", Name: "Orchestrator (Carbon)"},
				{ModelID: "claude-opus-5-5-low", Name: "Claude Opus 5.5 (Low)"},
				{ModelID: "claude-opus-5-5-medium", Name: "Claude Opus 5.5 (Medium)"},
				{ModelID: "claude-opus-5-5-high", Name: "Claude Opus 5.5 (High)"},
			},
		},
		Modes: &acp.ModesState{
			CurrentModeID: "default",
			AvailableModes: []acp.ModeInfo{
				{ID: "default", Name: "Default", Description: "Ask before edits"},
				{ID: "plan", Name: "Plan", Description: "Plan carefully"},
			},
		},
		ConfigOptions: []acp.ConfigOption{
			{
				ID: "model", Name: "Model", Category: "model", CurrentValue: "gemini-4-neon",
				Options: []acp.ConfigOptionValue{
					{Value: "gemini-4-neon", Name: "Gemini 4 Neon"},
					{Value: "gemini-4-carbon", Name: "Gemini 4 Carbon"},
					{Value: "gemini-pro-orchestrator-neon", Name: "Orchestrator (Neon)"},
					{Value: "gemini-pro-orchestrator", Name: "Orchestrator (Carbon)"},
					{Value: "claude-opus-5-5", Name: "Claude Opus 5.5"},
				},
			},
			{
				ID: "thought_level", Name: "Thinking Level", Category: "thought_level", CurrentValue: "high",
				Options: []acp.ConfigOptionValue{
					{Value: "low", Name: "Low"},
					{Value: "medium", Name: "Medium"},
					{Value: "high", Name: "High"},
					{Value: "xhigh", Name: "Extra"},
				},
			},
		},
	}, nil
}

func (f *fakeClient) CloseSession(_ context.Context, sessionID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closedID = sessionID
	return nil
}

func (f *fakeClient) SetMode(_ context.Context, _, modeID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastMode = modeID
	return nil
}

func (f *fakeClient) SetModel(_ context.Context, _, modelID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.modelCalls = append(f.modelCalls, modelID)
	if f.failModels[modelID] {
		return fmt.Errorf("model %s unavailable", modelID)
	}
	f.lastModel = modelID
	return nil
}

func (f *fakeClient) SetConfigOption(_ context.Context, _, configID, value string) (*acp.SetConfigOptionResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastConfigID = configID
	f.lastConfigV = value
	return &acp.SetConfigOptionResult{
		ConfigOptions: []acp.ConfigOption{
			{ID: configID, CurrentValue: value},
		},
	}, nil
}

func (f *fakeClient) Prompt(_ context.Context, _, text string) (*acp.PromptResult, error) {
	f.mu.Lock()
	f.promptText = text
	f.mu.Unlock()
	res := <-f.promptCh
	return res, nil
}

func (f *fakeClient) Cancel(sessionID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancelledID = sessionID
	return nil
}

func (f *fakeClient) Events() <-chan acp.Event { return f.events }
func (f *fakeClient) Close() error             { return nil }

func setupReadyModel(t *testing.T) (*Model, *fakeClient) {
	t.Helper()
	fc := newFakeClient()
	m := NewModel(Config{
		Client:     fc,
		Cwd:        `C:\work\zerogravity`,
		GitBranch:  "main",
		AppVersion: "0.1.0",
		ClientName: "zerogravity",
	})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	msg := m.bootstrapCmd(false)()
	m.Update(msg)
	return m, fc
}

func TestBootstrapAndHeaderView(t *testing.T) {
	m, _ := setupReadyModel(t)
	launchView := ansi.Strip(m.View().Content)
	for _, want := range []string{"ZEROGRAVITY", "main", "Gemini 4 Neon (High)", "default", "ready", "C:/work/zerogravity", pixelChar} {
		if !strings.Contains(launchView, want) {
			t.Errorf("expected launch view to contain %q, got:\n%s", want, launchView)
		}
	}

	// Once a conversation starts, the compact top header appears.
	m.transcript.AddUser("hi")
	m.refreshViewport()
	chatView := ansi.Strip(m.View().Content)
	if !strings.Contains(chatView, "zgy  C:/work/zerogravity") {
		t.Errorf("expected compact header after first message, got:\n%s", chatView)
	}
}

func TestStreamingThinkingToolCallsAndToggle(t *testing.T) {
	m, _ := setupReadyModel(t)

	m.transcript.AddUser("안녕 테스트")
	m.transcript.StartAssistant()
	m.streaming = true

	// Thought chunk
	m.Update(acpEventMsg{event: acp.UpdateEvent{
		Notification: acp.SessionUpdateNotification{
			SessionID: m.sessionID,
			Update: acp.SessionUpdate{
				SessionUpdate: "agent_thought_chunk",
				Content:       &acp.ContentBlock{Type: "text", Text: "hidden reasoning line"},
			},
		},
	}})

	// Tool call & completion
	m.Update(acpEventMsg{event: acp.UpdateEvent{
		Notification: acp.SessionUpdateNotification{
			SessionID: m.sessionID,
			Update: acp.SessionUpdate{
				SessionUpdate: "tool_call",
				ToolCallID:    "tc-1",
				Name:          "run_command",
				Kind:          "execute",
				Status:        "in_progress",
				Title:         "go test ./...",
			},
		},
	}})
	m.Update(acpEventMsg{event: acp.UpdateEvent{
		Notification: acp.SessionUpdateNotification{
			SessionID: m.sessionID,
			Update: acp.SessionUpdate{
				SessionUpdate: "tool_call_update",
				ToolCallID:    "tc-1",
				Name:          "run_command",
				Kind:          "execute",
				Status:        "completed",
				Title:         "go test ./...",
				ToolContent: []acp.ContentBlock{
					{Type: "content", Content: &acp.ContentBlock{Type: "text", Text: "PASS\n"}},
				},
			},
		},
	}})

	// Message chunk + finish
	m.Update(acpEventMsg{event: acp.UpdateEvent{
		Notification: acp.SessionUpdateNotification{
			SessionID: m.sessionID,
			Update: acp.SessionUpdate{
				SessionUpdate: "agent_message_chunk",
				Content:       &acp.ContentBlock{Type: "text", Text: "테스트가 모두 통과했습니다."},
			},
		},
	}})
	m.Update(promptDoneMsg{result: &acp.PromptResult{
		StopReason: "end_turn",
		Usage:      &acp.PromptUsage{TotalTokens: 1500},
	}})

	viewCollapsed := ansi.Strip(m.View().Content)
	if !strings.Contains(viewCollapsed, "테스트가 모두 통과했습니다.") {
		t.Fatalf("expected assistant response in view")
	}
	if !strings.Contains(viewCollapsed, "[OK ]") || !strings.Contains(viewCollapsed, "run_command") {
		t.Fatalf("expected completed tool call in view")
	}
	if !strings.Contains(viewCollapsed, "> Thinking") {
		t.Fatalf("expected collapsed thinking indicator")
	}

	// Toggle thinking expand via Ctrl+T
	m.Update(tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl})
	viewExpanded := ansi.Strip(m.View().Content)
	if !strings.Contains(viewExpanded, "v Thinking") || !strings.Contains(viewExpanded, "hidden reasoning line") {
		t.Fatalf("expected expanded thinking body after Ctrl+T, got:\n%s", viewExpanded)
	}
}

func TestPermissionPromptApproveAndCancel(t *testing.T) {
	m, _ := setupReadyModel(t)

	var gotOutcome acp.RequestPermissionResult
	permEv := &acp.PermissionEvent{
		Params: acp.RequestPermissionParams{
			SessionID: m.sessionID,
			ToolCall: acp.PermissionToolCall{
				ToolCallID: "tc-9",
				Name:       "run_command",
				Title:      "rm -rf temp",
				Kind:       "execute",
				RawInput:   json.RawMessage(`{"CommandLine":"rm -rf temp"}`),
			},
			Options: []acp.PermissionOption{
				{OptionID: "allow_once", Name: "Allow once", Kind: "allow_once"},
				{OptionID: "reject_once", Name: "Reject", Kind: "reject_once"},
			},
		},
	}
	// Inject via exported helper? Use PermissionPrompt directly for key check,
	// and verify View + HandleKey thoroughly.
	prompt := NewPermissionPrompt(permEv)
	view := prompt.View(100, 1, m.styles)
	if !strings.Contains(view, "Permission Request") || !strings.Contains(view, "Allow once") {
		t.Fatalf("unexpected permission view:\n%s", view)
	}

	dec := prompt.HandleKey(tea.KeyPressMsg{Code: 'y', Text: string('y')})
	if !dec.Handled || dec.Cancelled || dec.OptionID != "allow_once" {
		t.Fatalf("expected allow_once on 'y', got %+v", dec)
	}

	decReject := prompt.HandleKey(tea.KeyPressMsg{Code: 'n', Text: string('n')})
	if !decReject.Handled || decReject.Cancelled || decReject.OptionID != "reject_once" {
		t.Fatalf("expected reject_once on 'n', got %+v", decReject)
	}

	decEsc := prompt.HandleKey(tea.KeyPressMsg{Code: tea.KeyEsc})
	if !decEsc.Handled || !decEsc.Cancelled {
		t.Fatalf("expected cancelled on Esc, got %+v", decEsc)
	}
	_ = gotOutcome
}

func TestSlashCommandsAndHistory(t *testing.T) {
	m, fc := setupReadyModel(t)

	// /help
	m.input.SetValue("/help")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if last := m.transcript.Entries[len(m.transcript.Entries)-1]; !strings.Contains(last.Text, "Built-in commands") || !strings.Contains(ansi.Strip(m.View().Content), "Ctrl+C") {
		t.Fatalf("expected help output in viewport")
	}

	// /mode plan
	m.input.SetValue("/mode plan")
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatalf("expected command for /mode plan")
	}
	m.Update(cmd())
	if fc.lastMode != "plan" || m.currentModeID != "plan" {
		t.Fatalf("expected mode=plan, got client=%q model=%q", fc.lastMode, m.currentModeID)
	}

	// /model opens the base-model picker; Down moves to Carbon and keeps effort "high"
	m.input.SetValue("/model")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.modelPicker == nil {
		t.Fatalf("expected model picker to open")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	_, selCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.modelPicker != nil || selCmd == nil {
		t.Fatalf("expected picker to close with a set_model command")
	}
	m.Update(selCmd())
	if fc.lastModel != "gemini-4-carbon-high" {
		t.Fatalf("expected gemini-4-carbon-high, got %q", fc.lastModel)
	}

	// Input history Up navigation
	m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	if m.input.Value() != "/model" {
		t.Fatalf("expected last history item '/model', got %q", m.input.Value())
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	if m.input.Value() != "/mode plan" {
		t.Fatalf("expected previous history item '/mode plan', got %q", m.input.Value())
	}

	// Esc while streaming triggers Cancel
	m.streaming = true
	_, cancelCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if cancelCmd != nil {
		m.Update(cancelCmd())
	}
	if fc.cancelledID != m.sessionID {
		t.Fatalf("expected Cancel(%q), got %q", m.sessionID, fc.cancelledID)
	}
}
