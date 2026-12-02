package tui

import (
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/tmp-it-play/zerogravity/internal/acp"
	"github.com/tmp-it-play/zerogravity/internal/config"
)

func typeText(m *Model, s string) {
	for _, r := range s {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func TestThemeSwitchPersistsAndHasNoHeaderBackground(t *testing.T) {
	m, _ := setupReadyModel(t)
	m.cfg.ConfigPath = filepath.Join(t.TempDir(), "zgy", "config.toml")

	m.input.SetValue("/theme violet")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.styles.Theme.Name != "violet" {
		t.Fatalf("theme = %q, want violet", m.styles.Theme.Name)
	}
	if got := config.Get(m.cfg.ConfigPath, "theme"); got != "violet" {
		t.Fatalf("saved theme = %q, want violet", got)
	}

	// Legacy alias resolves cleanly to orbital.
	m.input.SetValue("/theme paper")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.styles.Theme.Name != DefaultThemeName {
		t.Fatalf("alias paper = %q, want %s", m.styles.Theme.Name, DefaultThemeName)
	}

	m.input.SetValue("/theme nope")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.styles.Theme.Name != DefaultThemeName || !strings.Contains(ansi.Strip(m.View().Content), "Unknown theme") {
		t.Fatalf("unknown theme should be rejected")
	}

	for _, name := range ThemeNames {
		for _, variant := range []Theme{Themes[name].Light, Themes[name].Dark} {
			m.applyTheme(variant)
			// 48; is the SGR background prefix; only diff bands may paint backgrounds.
			if strings.Contains(m.renderHeader()+m.renderStatusLine(), "48;") {
				t.Fatalf("theme %s (dark=%v) paints a background in header/status", name, variant.Dark)
			}
			if !strings.Contains(diffRow(diffLine{'+', "x"}, 20, m.styles), "48;") {
				t.Fatalf("theme %s (dark=%v) diff band lost its background", name, variant.Dark)
			}
		}
	}
}

func TestSlashPaletteFiltersAndRuns(t *testing.T) {
	m, _ := setupReadyModel(t)
	m.serverCommands = []acp.AvailableCommand{{Name: "review", Description: "Review changes"}}

	typeText(m, "/")
	all := m.paletteMatches()
	if len(all) != len(BuiltinCommands)+1 || all[len(all)-1].Name != "/review" {
		t.Fatalf("palette should list builtins + server commands, got %+v", all)
	}
	typeText(m, "th")
	matches := m.paletteMatches()
	if len(matches) != 1 || !strings.Contains(ansi.Strip(m.View().Content), "/theme") {
		t.Fatalf("expected only /theme (/think is a hidden alias), got %+v", matches)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.selector == nil || m.selector.Kind != SelectorTheme {
		t.Fatalf("Enter on /theme should open the theme picker")
	}

	m.selector = nil
	typeText(m, "/mo")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if len(m.paletteMatches()) != 0 {
		t.Fatalf("Esc should dismiss the palette")
	}
}

func TestShellCommandRunsLocally(t *testing.T) {
	m, fc := setupReadyModel(t)
	m.cfg.Cwd = t.TempDir()
	m.input.SetValue("!echo zgy-shell-ok")
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil || m.shellActive != 1 {
		t.Fatalf("expected shell command to start")
	}
	m.Update(cmd())
	if m.shellActive != 0 || fc.promptText != "" {
		t.Fatalf("shell must not reach the agent")
	}
	last := m.transcript.Entries[len(m.transcript.Entries)-1]
	if last.Role != RoleShell || !strings.Contains(last.Output, "zgy-shell-ok") || last.ExitCode != 0 {
		t.Fatalf("unexpected shell entry: %+v", last)
	}
}

func TestDoubleEscRewindsLastTurn(t *testing.T) {
	m, _ := setupReadyModel(t)
	m.transcript.AddUser("first prompt")
	m.transcript.StartAssistant()
	m.transcript.AppendAssistantText("reply")
	m.transcript.FinishAssistant("end_turn", 0)
	m.turns = 1

	m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.selector == nil || m.selector.Kind != SelectorRewind {
		t.Fatalf("Esc Esc should open the rewind confirmation")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.input.Value() != "first prompt" || m.transcript.HasUserTurn() || m.turns != 0 {
		t.Fatalf("rewind failed: input=%q turns=%d", m.input.Value(), m.turns)
	}
}

func TestDiffBandRendersChangedLines(t *testing.T) {
	m, _ := setupReadyModel(t)
	m.transcript.StartAssistant()
	m.streaming = true
	m.Update(acpEventMsg{event: acp.UpdateEvent{Notification: acp.SessionUpdateNotification{
		Update: acp.SessionUpdate{
			SessionUpdate: "tool_call_update",
			ToolCallID:    "tc-d",
			Name:          "edit",
			Status:        "completed",
			ToolContent: []acp.ContentBlock{{
				Type: "diff", Path: "main.go",
				OldText: "package main\nold line\nfunc main() {}\n",
				NewText: "package main\nnew line\nfunc main() {}\n",
			}},
		},
	}}})
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"main.go +1 -1", "- old line", "+ new line", "  package main"} {
		if !strings.Contains(view, want) {
			t.Fatalf("diff view missing %q:\n%s", want, view)
		}
	}
	if !strings.Contains(view, "tools 1/1") {
		t.Fatalf("activity strip should summarize tool progress:\n%s", view)
	}
}

func TestLineDiffAndCollapse(t *testing.T) {
	got := lineDiff("a\nb\nc", "a\nx\nc\nd")
	var ops strings.Builder
	for _, l := range got {
		ops.WriteByte(l.Op)
	}
	if ops.String() != " -+ +" {
		t.Fatalf("ops = %q", ops.String())
	}

	var newText strings.Builder
	for i := 0; i < 40; i++ {
		newText.WriteString("line\n")
	}
	d := acp.ContentBlock{Type: "diff", Path: "big.txt", NewText: newText.String()}
	collapsed := ansi.Strip(renderDiffBand(d, 60, false, DefaultStyles()))
	if !strings.Contains(collapsed, "28 more lines") {
		t.Fatalf("expected collapsed band, got:\n%s", collapsed)
	}
	if strings.Contains(ansi.Strip(renderDiffBand(d, 60, true, DefaultStyles())), "more lines") {
		t.Fatalf("expanded band should show everything")
	}
}

func TestRenderMarkdown(t *testing.T) {
	md := "## Title\n- item **bold**\n1. first\n```go\nfmt.Println(1)\n```\nuse `go test` now"
	out := ansi.Strip(renderMarkdown(md, 60, DefaultStyles()))
	for _, want := range []string{"Title", "- item bold", "1. first", "┌ go", "│ fmt.Println(1)", "use go test now"} {
		if !strings.Contains(out, want) {
			t.Fatalf("markdown missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "##") || strings.Contains(out, "```") {
		t.Fatalf("markdown markers should be consumed:\n%s", out)
	}
}

func TestViewLinesFitWidthWithCJK(t *testing.T) {
	m, _ := setupReadyModel(t)
	m.sessionTitle = "한글 세션 제목이 아주 길게 들어가는 경우를 테스트합니다"
	m.usageUsed, m.usageSize, m.turns = 12345, 1000000, 3
	m.stats.Add(&acp.PromptUsage{InputTokens: 1000, CachedReadTokens: 4000}, 0, 0)
	m.transcript.AddUser("한글 입력 테스트")
	m.transcript.StartAssistant()
	m.transcript.AppendAssistantText("## 결과\n- 항목 **굵게** 그리고 `코드`\n```\n아주 긴 코드 줄 " + strings.Repeat("가", 80) + "\n```")
	m.transcript.FinishAssistant("end_turn", 10)
	for _, w := range []int{40, 80, 120} {
		m.Update(tea.WindowSizeMsg{Width: w, Height: 30})
		view := m.View().Content
		for i, line := range strings.Split(view, "\n") {
			if lw := ansi.StringWidth(line); lw > w {
				t.Fatalf("width %d: line %d is %d wide: %q", w, i, lw, ansi.Strip(line))
			}
		}
		if h := strings.Count(view, "\n") + 1; h > 30 {
			t.Fatalf("width %d: view is %d rows, want <= 30", w, h)
		}
	}
}

// cursorCellAfter returns the screen column just after the last occurrence of needle on row y.
func cursorCellAfter(t *testing.T, content string, y int, needle string) int {
	t.Helper()
	rows := strings.Split(content, "\n")
	if y < 0 || y >= len(rows) {
		t.Fatalf("cursor row %d outside view (%d rows)", y, len(rows))
	}
	row := ansi.Strip(rows[y])
	idx := strings.LastIndex(row, needle)
	if idx < 0 {
		t.Fatalf("row %d %q does not contain %q", y, row, needle)
	}
	return ansi.StringWidth(row[:idx+len(needle)])
}

func TestRealCursorTracksHangulByDisplayWidth(t *testing.T) {
	m, _ := setupReadyModel(t)
	if m.input.VirtualCursor() {
		t.Fatalf("virtual cursor must be off so the terminal cursor hosts IME preedit")
	}
	typeText(m, "가a한글")

	v := m.View()
	if v.Cursor == nil {
		t.Fatalf("focused input should expose a real cursor")
	}
	if want := cursorCellAfter(t, v.Content, v.Cursor.Y, "가a한글"); v.Cursor.X != want {
		t.Fatalf("cursor X = %d, want %d (2 cells per Hangul syllable)", v.Cursor.X, want)
	}

	m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	v = m.View()
	if want := cursorCellAfter(t, v.Content, v.Cursor.Y, "가a한"); v.Cursor.X != want {
		t.Fatalf("after Left, cursor X = %d, want %d", v.Cursor.X, want)
	}

	// Multiline input: cursor moves to the second row inside the box.
	m.setInput("첫 줄\n둘째")
	v = m.View()
	if want := cursorCellAfter(t, v.Content, v.Cursor.Y, "둘째"); v.Cursor.X != want {
		t.Fatalf("multiline cursor X = %d, want %d", v.Cursor.X, want)
	}

	// Palette open above the input shifts the cursor row but keeps it on the input text.
	m.setInput("/th")
	m.paletteHidden = false
	v = m.View()
	if v.Cursor == nil {
		t.Fatalf("palette should keep the input cursor visible")
	}
	cursorCellAfter(t, v.Content, v.Cursor.Y, "> /th")

	m.input.SetValue("/model")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.modelPicker == nil || m.View().Cursor != nil {
		t.Fatalf("cursor must be hidden while a modal owns the keyboard")
	}
}

func TestViewDeclaresAltScreenAndMouse(t *testing.T) {
	m, _ := setupReadyModel(t)
	v := m.View()
	if !v.AltScreen || v.MouseMode != tea.MouseModeCellMotion {
		t.Fatalf("view must request alt screen and cell-motion mouse, got %+v", v)
	}
}
