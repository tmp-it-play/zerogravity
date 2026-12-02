package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/tmp-it-play/zerogravity/internal/acp"
	"github.com/tmp-it-play/zerogravity/internal/router"
)

func submit(t *testing.T, m *Model, input string) {
	t.Helper()
	m.input.SetValue(input)
	_, cmd := m.Update(key(tea.KeyEnter))
	if cmd == nil {
		t.Fatalf("%s produced no command", input)
	}
	m.Update(cmd())
}

func lastText(m *Model) string { return m.transcript.Entries[len(m.transcript.Entries)-1].Text }

func TestRoleSwitchFailoverAndCrossModelVerifier(t *testing.T) {
	m, fc := setupReadyModel(t)

	submit(t, m, "/role scout")
	if fc.lastModel != "gemini-4-carbon-low" || m.activeRole != "scout" {
		t.Fatalf("scout -> %q role=%q", fc.lastModel, m.activeRole)
	}
	if !strings.Contains(ansi.Strip(m.renderStatusLine()), "role scout") {
		t.Fatalf("status line should show the active role")
	}

	// Verifier follows the builder's opposite family: builder is claude -> gemini neon high.
	submit(t, m, "/role verifier")
	if fc.lastModel != "gemini-4-neon-high" || m.activeRole != "verifier" {
		t.Fatalf("verifier -> %q", fc.lastModel)
	}

	// Primary rejected by agy -> next model in the chain.
	m.cfg.Roles = router.FromConfig(map[string]string{"role.scout.fallback": "gemini-4-hydrogen:low, gemini-4-neon:low"})
	fc.failModels = map[string]bool{"gemini-4-carbon-low": true}
	submit(t, m, "/role scout")
	if fc.lastModel != "gemini-4-neon-low" || !strings.Contains(lastText(m), "fallback") {
		t.Fatalf("failover -> %q, notice %q", fc.lastModel, lastText(m))
	}
	// hydrogen is not offered by agy, so it must be skipped without a set_model call.
	for _, id := range fc.modelCalls {
		if strings.HasPrefix(id, "gemini-4-hydrogen") {
			t.Fatalf("unavailable model was tried: %v", fc.modelCalls)
		}
	}

	// Manual /model clears the role badge.
	submit(t, m, "/model gemini-4-carbon-high")
	if m.activeRole != "" {
		t.Fatalf("manual model change should clear the role")
	}

	m.input.SetValue("/role nope")
	m.Update(key(tea.KeyEnter))
	if m.transcript.Entries[len(m.transcript.Entries)-1].Role != RoleError {
		t.Fatalf("unknown role should error")
	}
}

func TestRolesPickerTunesEffortAndApplies(t *testing.T) {
	m, fc := setupReadyModel(t)
	m.input.SetValue("/roles")
	m.Update(key(tea.KeyEnter))
	if m.rolePicker == nil || m.View().Cursor != nil {
		t.Fatalf("/roles should open a modal and hide the input cursor")
	}
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"scout", "builder", "planner", "verifier", "fallback:", "Effort: [ *low* | medium | high ]"} {
		if !strings.Contains(view, want) {
			t.Fatalf("roles view missing %q:\n%s", want, view)
		}
	}
	m.Update(key(tea.KeyDown))  // builder: claude-opus-5-5 medium
	m.Update(key(tea.KeyRight)) // -> high
	_, cmd := m.Update(key(tea.KeyEnter))
	if m.rolePicker != nil || cmd == nil {
		t.Fatalf("Enter should close and apply")
	}
	m.Update(cmd())
	if fc.lastModel != "claude-opus-5-5-high" || m.activeRole != "builder" {
		t.Fatalf("roles apply -> %q role=%q", fc.lastModel, m.activeRole)
	}
}

func TestTurnTelemetryUsageAndCacheRate(t *testing.T) {
	m, _ := setupReadyModel(t)
	m.input.SetValue("hello")
	m.Update(key(tea.KeyEnter)) // starts the turn; the blocking Prompt cmd is not run
	m.turnStart = time.Now().Add(-1500 * time.Millisecond)
	m.Update(acpEventMsg{event: acp.UpdateEvent{Notification: acp.SessionUpdateNotification{
		SessionID: m.sessionID,
		Update:    acp.SessionUpdate{SessionUpdate: "agent_message_chunk", Content: &acp.ContentBlock{Type: "text", Text: "OK"}},
	}}})
	// Real agy numbers: inputTokens excludes cache reads.
	m.Update(promptDoneMsg{result: &acp.PromptResult{StopReason: "end_turn", Usage: &acp.PromptUsage{
		InputTokens: 2127, OutputTokens: 5, CachedReadTokens: 11364, TotalTokens: 13496,
	}}})

	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"end_turn | 1.5s (TTFT 1.5s) | 13.5k tok | cache 84%"} {
		if !strings.Contains(view, want) {
			t.Fatalf("footer missing %q:\n%s", want, view)
		}
	}
	if !strings.Contains(ansi.Strip(m.renderStatusLine()), "cache 84%") {
		t.Fatalf("status line should show session cache hit rate")
	}

	m.input.SetValue("/usage")
	m.Update(key(tea.KeyEnter))
	if m.settingsModal == nil || m.settingsModal.Tab != SettingsTabUsage {
		t.Fatalf("/usage should open Settings > Usage tab")
	}
	usageView := ansi.Strip(m.View().Content)
	for _, want := range []string{"Settings", "Status", "Config", "Usage", "1 turns", "2.1k", "11.4k", "84% cache hit", "Avg TTFT: 1.5s"} {
		if !strings.Contains(usageView, want) {
			t.Fatalf("/usage panel missing %q:\n%s", want, usageView)
		}
	}
}

func TestContextWatchdog(t *testing.T) {
	m, _ := setupReadyModel(t)
	usage := func(used int) {
		m.Update(acpEventMsg{event: acp.UpdateEvent{Notification: acp.SessionUpdateNotification{
			SessionID: m.sessionID, Update: acp.SessionUpdate{SessionUpdate: "usage_update", Used: used, Size: 1_000_000},
		}}})
	}
	usage(650_000)
	if s := ansi.Strip(m.renderStatusLine()); !strings.Contains(s, "ctx 650.0k 65% /clear") {
		t.Fatalf("warn level without agy compact should suggest /clear: %s", s)
	}
	m.serverCommands = []acp.AvailableCommand{{Name: "compact"}}
	if s := ansi.Strip(m.renderStatusLine()); !strings.Contains(s, "65% /compact") {
		t.Fatalf("warn level should suggest /compact: %s", s)
	}
	before := len(m.transcript.Entries)
	usage(850_000)
	usage(860_000)
	if s := ansi.Strip(m.renderStatusLine()); !strings.Contains(s, "86% /compact or /clear") {
		t.Fatalf("critical level: %s", s)
	}
	if len(m.transcript.Entries) != before+1 || !strings.Contains(lastText(m), "Context is 85% full") {
		t.Fatalf("critical notice should be added exactly once")
	}
}

func TestSessionsResumeAndUpdateFiltering(t *testing.T) {
	fc := newFakeClient()
	fc.sessions = []acp.SessionSummary{
		{SessionID: "aaaa1111-old", Cwd: "/C:/work/zerogravity", Title: "older work", UpdatedAt: "2026-11-30T10:00:00Z"},
		{SessionID: "bbbb2222-new", Cwd: "/c:/WORK/zerogravity/", Title: "newer work", UpdatedAt: "2026-12-01T09:00:00Z"},
		{SessionID: "cccc3333-elsewhere", Cwd: "/C:/other", Title: "other repo", UpdatedAt: "2026-12-01T11:00:00Z"},
	}
	m := NewModel(Config{Client: fc, Cwd: `C:\work\zerogravity`, AppVersion: "0.4.0", SystemPromptAppend: "be brief"})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	_, listCmd := m.Update(m.bootstrapCmd(false)())
	if fc.sessionOpts.SystemPromptAppend != "be brief" {
		t.Fatalf("system prompt append not sent at session start")
	}
	if listCmd == nil {
		t.Fatalf("session list should load in the background after connect")
	}
	m.Update(listCmd())
	if len(m.recentSessions) != 2 || m.recentSessions[0].Title != "newer work" {
		t.Fatalf("workspace sessions = %+v", m.recentSessions)
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "newer work") || !strings.Contains(view, "/resume to continue") {
		t.Fatalf("cockpit should show the last workspace session:\n%s", view)
	}

	m.input.SetValue("/sessions")
	m.Update(key(tea.KeyEnter))
	if m.selector == nil || m.selector.Kind != SelectorSession || len(m.selector.Items) != 2 {
		t.Fatalf("/sessions should list workspace sessions")
	}
	m.Update(key(tea.KeyDown))
	_, cmd := m.Update(key(tea.KeyEnter))
	m.Update(cmd())
	if fc.resumedID != "aaaa1111-old" || m.sessionID != "aaaa1111-old" || fc.closedID != "sess-test-1234" {
		t.Fatalf("resume via picker: resumed=%q current=%q closed=%q", fc.resumedID, m.sessionID, fc.closedID)
	}
	if !strings.Contains(lastText(m), "Resumed session aaaa1111") || m.sessionTitle != "older work" {
		t.Fatalf("resume notice/title missing: %q", lastText(m))
	}

	m.recentSessions = fc.sessions[:2]
	submit(t, m, "/resume bbbb22")
	if m.sessionID != "bbbb2222-new" {
		t.Fatalf("prefix resume -> %q", m.sessionID)
	}

	// Updates addressed to another session in the same agy process are ignored.
	m.transcript.StartAssistant()
	m.streaming = true
	m.Update(acpEventMsg{event: acp.UpdateEvent{Notification: acp.SessionUpdateNotification{
		SessionID: "aaaa1111-old",
		Update:    acp.SessionUpdate{SessionUpdate: "agent_message_chunk", Content: &acp.ContentBlock{Type: "text", Text: "leak"}},
	}}})
	if strings.Contains(ansi.Strip(m.View().Content), "leak") {
		t.Fatalf("update from another session leaked into the transcript")
	}
}

func TestCockpitLayoutAndCatalog(t *testing.T) {
	for name, want := range map[string]string{
		"plan": "plan", "grill-me": "plan", "schedule": "ops", "goal": "agy", "browser": "agy", "code-review": "code",
	} {
		if got := classifySkill(name, ""); got != want {
			t.Errorf("classifySkill(%q) = %s, want %s", name, got, want)
		}
	}

	m, _ := setupReadyModel(t)
	for _, n := range []string{"goal", "compact", "schedule", "browser", "plan", "grill-me", "teamwork", "learn", "boost", "agy-customizations"} {
		m.serverCommands = append(m.serverCommands, acp.AvailableCommand{Name: n})
	}
	m.recentSessions = []acp.SessionSummary{{SessionID: "x", Title: "아주 긴 한글 세션 제목이 카드 폭을 넘어가는 경우", UpdatedAt: "2026-12-01T09:00:00Z"}}
	for _, dark := range []bool{false, true} {
		m.darkBG = dark
		m.applyTheme(Themes[DefaultThemeName].Light)
		if dark {
			m.applyTheme(Themes[DefaultThemeName].Dark)
		}
		for _, w := range []int{36, 60, 80, 100, 140} {
			m.Update(tea.WindowSizeMsg{Width: w, Height: 60})
			content := m.View().Content
			for i, line := range strings.Split(content, "\n") {
				if lw := ansi.StringWidth(line); lw > w {
					t.Fatalf("dark=%v width %d: line %d is %d wide: %q", dark, w, i, lw, ansi.Strip(line))
				}
			}
			view := ansi.Strip(content)
			for _, want := range []string{"ZEROGRAVITY v0.1.0", "Session", "Quick start", "/roles", "Skills & workflows", "harness", "+", "more"} {
				if !strings.Contains(view, want) {
					t.Fatalf("dark=%v width %d: cockpit missing %q:\n%s", dark, w, want, view)
				}
			}
			if w >= 60 && !strings.Contains(view, pixelChar) {
				t.Fatalf("dark=%v width %d: expected block wordmark in cockpit", dark, w)
			}
		}
	}
	if wordmarkFor(60) != wordmarkShort || wordmarkFor(100) != wordmarkFull || wordmarkFor(140) != wordmarkFull {
		t.Fatalf("unexpected responsive wordmark selection: 60=%q 100=%q 140=%q", wordmarkFor(60), wordmarkFor(100), wordmarkFor(140))
	}
}
