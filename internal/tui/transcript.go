package tui

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/tmp-it-play/zerogravity/internal/acp"
)

type EntryRole string

const (
	RoleUser      EntryRole = "user"
	RoleAssistant EntryRole = "assistant"
	RoleSystem    EntryRole = "system"
	RoleError     EntryRole = "error"
	RoleShell     EntryRole = "shell"
)

type ToolCallRecord struct {
	ID      string
	Name    string
	Title   string
	Kind    string
	Status  string
	Input   string
	Output  string
	Diffs   []acp.ContentBlock
	IsError bool
}

type TranscriptEntry struct {
	Role       EntryRole
	Text       string
	Thinking   string
	ToolCalls  []*ToolCallRecord
	StopReason string
	Tokens     int
	Streaming  bool
	// Turn telemetry for assistant entries.
	Elapsed time.Duration
	TTFT    time.Duration
	Usage   *acp.PromptUsage
	// RoleShell: Text is the command line, Output its combined output.
	Output   string
	ExitCode int
}

// Transcript stores all conversation turns and renders them cleanly to fit a given width.
type Transcript struct {
	Entries      []*TranscriptEntry
	ShowThinking bool
	ShowDiffs    bool
}

func NewTranscript() *Transcript {
	return &Transcript{
		Entries:      make([]*TranscriptEntry, 0, 32),
		ShowThinking: false,
	}
}

func (t *Transcript) Clear() {
	t.Entries = t.Entries[:0]
}

func (t *Transcript) AddUser(text string) {
	t.Entries = append(t.Entries, &TranscriptEntry{
		Role: RoleUser,
		Text: text,
	})
}

func (t *Transcript) AddShell(command string) *TranscriptEntry {
	e := &TranscriptEntry{Role: RoleShell, Text: command, Streaming: true}
	t.Entries = append(t.Entries, e)
	return e
}

func (t *Transcript) HasUserTurn() bool {
	for _, e := range t.Entries {
		if e.Role == RoleUser {
			return true
		}
	}
	return false
}

// RewindLastTurn drops the last user prompt and everything after it, returning the prompt text.
func (t *Transcript) RewindLastTurn() (string, bool) {
	for i := len(t.Entries) - 1; i >= 0; i-- {
		if t.Entries[i].Role == RoleUser {
			text := t.Entries[i].Text
			t.Entries = t.Entries[:i]
			return text, true
		}
	}
	return "", false
}

func (t *Transcript) AddSystem(text string) {
	t.Entries = append(t.Entries, &TranscriptEntry{
		Role: RoleSystem,
		Text: text,
	})
}

func (t *Transcript) AddError(text string) {
	t.Entries = append(t.Entries, &TranscriptEntry{
		Role: RoleError,
		Text: text,
	})
}

func (t *Transcript) StartAssistant() *TranscriptEntry {
	e := &TranscriptEntry{
		Role:      RoleAssistant,
		Streaming: true,
	}
	t.Entries = append(t.Entries, e)
	return e
}

func (t *Transcript) ActiveAssistant() *TranscriptEntry {
	if len(t.Entries) > 0 {
		last := t.Entries[len(t.Entries)-1]
		if last.Role == RoleAssistant && last.Streaming {
			return last
		}
	}
	return t.StartAssistant()
}

func (t *Transcript) AppendThought(text string) {
	if text == "" {
		return
	}
	e := t.ActiveAssistant()
	e.Thinking += text
}

func (t *Transcript) AppendAssistantText(text string) {
	if text == "" {
		return
	}
	e := t.ActiveAssistant()
	e.Text += text
}

func (t *Transcript) UpsertToolCall(u acp.SessionUpdate) {
	e := t.ActiveAssistant()
	var rec *ToolCallRecord
	for _, existing := range e.ToolCalls {
		if existing.ID == u.ToolCallID && u.ToolCallID != "" {
			rec = existing
			break
		}
	}
	if rec == nil {
		rec = &ToolCallRecord{
			ID: u.ToolCallID,
		}
		e.ToolCalls = append(e.ToolCalls, rec)
	}
	if u.Name != "" {
		rec.Name = u.Name
	}
	if u.Title != "" {
		rec.Title = u.Title
	}
	if u.Kind != "" {
		rec.Kind = u.Kind
	}
	if u.Status != "" {
		rec.Status = u.Status
	}
	if len(u.RawInput) > 0 {
		if summary := summarizeJSONInput(u.RawInput); summary != "" {
			rec.Input = summary
		}
	}
	var diffs []acp.ContentBlock
	for _, c := range u.ToolContent {
		if c.Type == "diff" {
			diffs = append(diffs, c)
		}
	}
	if len(diffs) > 0 {
		rec.Diffs = diffs
	}
	if out := extractToolOutput(u); out != "" {
		rec.Output = out
	}
	if u.Status == "failed" || u.Status == "error" || hasNonZeroExitCode(u.RawOutput) {
		rec.IsError = true
	}
}

func (t *Transcript) FinishAssistant(stopReason string, tokens int) {
	if len(t.Entries) == 0 {
		return
	}
	last := t.Entries[len(t.Entries)-1]
	if last.Role == RoleAssistant {
		last.Streaming = false
		last.StopReason = stopReason
		last.Tokens = tokens
	}
}

// SetTurnMetrics attaches latency and usage to the last assistant entry.
func (t *Transcript) SetTurnMetrics(elapsed, ttft time.Duration, usage *acp.PromptUsage) {
	if n := len(t.Entries); n > 0 && t.Entries[n-1].Role == RoleAssistant {
		e := t.Entries[n-1]
		e.Elapsed, e.TTFT, e.Usage = elapsed, ttft, usage
	}
}

func (t *Transcript) ToggleThinking() bool {
	t.ShowThinking = !t.ShowThinking
	return t.ShowThinking
}

func (t *Transcript) ToggleDiffs() bool {
	t.ShowDiffs = !t.ShowDiffs
	return t.ShowDiffs
}

func (t *Transcript) HasThinking() bool {
	for _, e := range t.Entries {
		if e.Thinking != "" {
			return true
		}
	}
	return false
}

// Render builds the full scrollable transcript string wrapped cleanly for width.
func (t *Transcript) Render(width int, styles Styles, welcome string) string {
	if width < 20 {
		width = 20
	}
	if len(t.Entries) == 0 {
		return welcome
	}

	var blocks []string
	contentWidth := width - 2
	if contentWidth < 16 {
		contentWidth = 16
	}

	for _, entry := range t.Entries {
		switch entry.Role {
		case RoleUser:
			wrapped := wrapText(strings.TrimRight(entry.Text, "\n"), contentWidth-4)
			body := styles.UserMarker.Render("> ") + wrapped
			blocks = append(blocks, styles.UserBlock.Width(contentWidth).Render(body))

		case RoleAssistant:
			blocks = append(blocks, renderAssistantEntry(entry, contentWidth, t.ShowThinking, t.ShowDiffs, styles))

		case RoleShell:
			blocks = append(blocks, renderShellEntry(entry, contentWidth, t.ShowDiffs, styles))

		case RoleSystem:
			wrapped := wrapText(entry.Text, contentWidth-3)
			blocks = append(blocks, styles.SystemNotice.Width(contentWidth).Render(wrapped))

		case RoleError:
			wrapped := wrapText("Error: "+entry.Text, contentWidth-3)
			blocks = append(blocks, styles.ErrorNotice.Width(contentWidth).Render(wrapped))
		}
	}

	return strings.Join(blocks, "\n\n")
}

func renderShellEntry(e *TranscriptEntry, width int, expanded bool, styles Styles) string {
	lines := []string{styles.UserMarker.Render("! ") + styles.ToolName.Render(truncateSingleLine(e.Text, max(16, width-12)))}
	if e.Streaming {
		lines = append(lines, styles.ToolMeta.Render("  running..."))
	} else {
		if e.Output != "" {
			limit := 20
			if expanded {
				limit = 2000
			}
			lines = append(lines, styles.ToolOutput.Render(truncateMultiline(e.Output, limit, max(16, width-6))))
		}
		if e.ExitCode != 0 {
			lines = append(lines, styles.ToolErr.Render(fmt.Sprintf("  exit %d", e.ExitCode)))
		}
	}
	return styles.ToolBox.Width(width - 2).Render(strings.Join(lines, "\n"))
}

func renderAssistantEntry(entry *TranscriptEntry, width int, showThinking, showDiffs bool, styles Styles) string {
	var parts []string

	if strings.TrimSpace(entry.Thinking) != "" {
		trimmedThink := strings.TrimSpace(entry.Thinking)
		lineCount := strings.Count(trimmedThink, "\n") + 1
		charCount := len([]rune(trimmedThink))
		if showThinking {
			header := styles.ThinkHeader.Render(fmt.Sprintf("v Thinking (%d lines, Ctrl+T to collapse)", lineCount))
			body := styles.ThinkBody.Width(width - 2).Render(wrapText(trimmedThink, width-5))
			parts = append(parts, header+"\n"+body)
		} else {
			preview := firstLinePreview(trimmedThink, max(16, width-42))
			header := styles.ThinkHeader.Render(fmt.Sprintf("> Thinking (%d lines, %d chars, Ctrl+T) %s", lineCount, charCount, preview))
			parts = append(parts, header)
		}
	}

	for _, tc := range entry.ToolCalls {
		parts = append(parts, renderToolCall(tc, width, showDiffs, styles))
	}

	text := strings.TrimRight(entry.Text, "\n")
	if text != "" || entry.Streaming {
		displayText := text
		if entry.Streaming {
			if displayText == "" && len(entry.ToolCalls) == 0 && entry.Thinking == "" {
				displayText = "..."
			} else if displayText != "" {
				displayText += "_"
			}
		}
		if displayText != "" {
			wrapped := renderMarkdown(displayText, width-3, styles)
			prefix := styles.AssistantMark.Render("* ")
			parts = append(parts, indentAfterFirstLine(prefix, wrapped))
		}
	}

	if !entry.Streaming && (entry.StopReason != "" || entry.Tokens > 0) {
		parts = append(parts, "  "+styles.TurnFooter.Render(turnFooter(entry)))
	}

	return strings.Join(parts, "\n")
}

func renderToolCall(tc *ToolCallRecord, width int, showDiffs bool, styles Styles) string {
	var badge string
	switch {
	case tc.IsError:
		badge = styles.ToolErr.Render("[ERR]")
	case tc.Status == "completed":
		badge = styles.ToolOK.Render("[OK ]")
	case tc.Status == "pending":
		badge = styles.ToolPending.Render("[...]")
	default:
		badge = styles.ToolRun.Render("[RUN]")
	}

	label := tc.Name
	if label == "" {
		label = "tool"
	}
	title := tc.Title
	if title != "" && title != label {
		title = ": " + truncateSingleLine(title, max(16, width-len(label)-16))
	} else {
		title = ""
	}
	kindMeta := ""
	if tc.Kind != "" {
		kindMeta = " " + styles.ToolMeta.Render("("+tc.Kind+")")
	}

	lines := []string{
		fmt.Sprintf("%s %s%s%s", badge, styles.ToolName.Render(label), title, kindMeta),
	}

	if tc.Input != "" && !strings.Contains(tc.Title, tc.Input) {
		lines = append(lines, styles.ToolMeta.Render("  in : "+truncateSingleLine(tc.Input, max(16, width-10))))
	}

	if tc.Output != "" {
		preview := truncateMultiline(tc.Output, 4, max(16, width-6))
		lines = append(lines, styles.ToolOutput.Render(preview))
	}

	box := styles.ToolBox.Width(width - 2).Render(strings.Join(lines, "\n"))
	for _, d := range tc.Diffs {
		box += "\n" + renderDiffBand(d, width, showDiffs, styles)
	}
	return box
}

func indentAfterFirstLine(prefix, text string) string {
	lines := strings.Split(text, "\n")
	if len(lines) == 0 {
		return prefix
	}
	pad := strings.Repeat(" ", lipgloss.Width(prefix))
	var b strings.Builder
	b.WriteString(prefix)
	b.WriteString(lines[0])
	for i := 1; i < len(lines); i++ {
		b.WriteByte('\n')
		b.WriteString(pad)
		b.WriteString(lines[i])
	}
	return b.String()
}

func wrapText(s string, width int) string {
	if width <= 4 {
		return s
	}
	// ansi.Wordwrap respects grapheme/CJK display width and preserves explicit newlines.
	return ansi.Wordwrap(s, width, "")
}

func firstLinePreview(s string, maxWidth int) string {
	line := s
	if idx := strings.IndexByte(line, '\n'); idx >= 0 {
		line = line[:idx]
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return ""
	}
	return "- " + truncateSingleLine(line, maxWidth)
}

func truncateSingleLine(s string, maxWidth int) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.TrimSpace(s)
	if maxWidth < 4 {
		maxWidth = 4
	}
	if lipgloss.Width(s) <= maxWidth {
		return s
	}
	return ansi.Truncate(s, maxWidth-3, "...")
}

func truncateMultiline(s string, maxLines, maxWidth int) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	rawLines := strings.Split(s, "\n")
	limit := len(rawLines)
	more := 0
	if limit > maxLines {
		more = limit - maxLines
		limit = maxLines
	}
	out := make([]string, 0, limit+1)
	for i := 0; i < limit; i++ {
		out = append(out, "  "+truncateSingleLine(rawLines[i], maxWidth))
	}
	if more > 0 {
		out = append(out, fmt.Sprintf("  ... (+%d lines)", more))
	}
	return strings.Join(out, "\n")
}

func summarizeJSONInput(raw json.RawMessage) string {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return ""
	}
	for _, key := range []string{"CommandLine", "command", "Path", "path", "file_path", "query", "url"} {
		if v, ok := m[key]; ok {
			if str, ok := v.(string); ok && strings.TrimSpace(str) != "" {
				return str
			}
		}
	}
	return ""
}

func extractToolOutput(u acp.SessionUpdate) string {
	for _, c := range u.ToolContent {
		if c.Type == "diff" {
			continue
		}
		if c.Content != nil && c.Content.Text != "" {
			return cleanCommandOutput(c.Content.Text)
		}
		if c.Text != "" {
			return cleanCommandOutput(c.Text)
		}
	}
	if len(u.RawOutput) > 0 {
		var m map[string]any
		if json.Unmarshal(u.RawOutput, &m) == nil {
			if out, ok := m["output"].(string); ok && strings.TrimSpace(out) != "" {
				return cleanCommandOutput(out)
			}
		}
	}
	return ""
}

func cleanCommandOutput(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	// Strip verbose agy run_command timestamp headers when present so the TUI stays concise.
	if idx := strings.Index(s, "Command output:\n"); idx >= 0 {
		body := strings.TrimSpace(s[idx+len("Command output:\n"):])
		if body != "" {
			return body
		}
	}
	return strings.TrimSpace(s)
}

func hasNonZeroExitCode(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return false
	}
	if code, ok := m["exit_code"].(float64); ok && int(code) != 0 {
		return true
	}
	return false
}

func formatTokenCount(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}
