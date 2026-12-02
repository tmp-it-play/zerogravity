package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/tmp-it-play/zerogravity/internal/acp"
)

// PermissionPrompt manages the interactive state for a pending ACP permission request.
type PermissionPrompt struct {
	Event  *acp.PermissionEvent
	Cursor int
}

func NewPermissionPrompt(ev *acp.PermissionEvent) *PermissionPrompt {
	return &PermissionPrompt{
		Event:  ev,
		Cursor: 0,
	}
}

type PermissionDecision struct {
	Handled   bool
	Cancelled bool
	OptionID  string
	OptionLbl string
}

// HandleKey processes keyboard input while a permission prompt is active.
func (p *PermissionPrompt) HandleKey(msg tea.KeyMsg) PermissionDecision {
	opts := p.Event.Params.Options
	key := msg.String()

	switch key {
	case "up", "k":
		if len(opts) > 0 {
			p.Cursor--
			if p.Cursor < 0 {
				p.Cursor = len(opts) - 1
			}
		}
		return PermissionDecision{}

	case "down", "j":
		if len(opts) > 0 {
			p.Cursor = (p.Cursor + 1) % len(opts)
		}
		return PermissionDecision{}

	case "enter", "space", " ":
		if len(opts) > 0 && p.Cursor >= 0 && p.Cursor < len(opts) {
			chosen := opts[p.Cursor]
			return PermissionDecision{
				Handled:   true,
				OptionID:  chosen.OptionID,
				OptionLbl: chosen.Name,
			}
		}
		return PermissionDecision{Handled: true, Cancelled: true}

	case "esc":
		return PermissionDecision{Handled: true, Cancelled: true}

	case "y", "Y":
		if opt, ok := findOptionByKind(opts, "allow_once", "allow"); ok {
			return PermissionDecision{Handled: true, OptionID: opt.OptionID, OptionLbl: opt.Name}
		}

	case "a", "A":
		if opt, ok := findOptionByKind(opts, "allow_always", "allow"); ok {
			return PermissionDecision{Handled: true, OptionID: opt.OptionID, OptionLbl: opt.Name}
		}

	case "n", "N":
		if opt, ok := findOptionByKind(opts, "reject_once", "reject"); ok {
			return PermissionDecision{Handled: true, OptionID: opt.OptionID, OptionLbl: opt.Name}
		}
		return PermissionDecision{Handled: true, Cancelled: true}
	}

	// Quick numeric selection 1..9
	if len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
		idx := int(key[0] - '1')
		if idx < len(opts) {
			chosen := opts[idx]
			return PermissionDecision{
				Handled:   true,
				OptionID:  chosen.OptionID,
				OptionLbl: chosen.Name,
			}
		}
	}

	return PermissionDecision{}
}

func findOptionByKind(opts []acp.PermissionOption, exactKind, prefix string) (acp.PermissionOption, bool) {
	for _, o := range opts {
		if o.Kind == exactKind {
			return o, true
		}
	}
	for _, o := range opts {
		if strings.HasPrefix(o.Kind, prefix) {
			return o, true
		}
	}
	return acp.PermissionOption{}, false
}

// View renders the inline permission prompt box.
func (p *PermissionPrompt) View(width int, queuedCount int, styles Styles) string {
	if width < 30 {
		width = 30
	}
	tc := p.Event.Params.ToolCall
	title := "Permission Request"
	if queuedCount > 1 {
		title = fmt.Sprintf("Permission Request (1/%d pending)", queuedCount)
	}

	var lines []string
	lines = append(lines, styles.ModalTitle.Render(title))

	toolHeader := tc.Title
	if toolHeader == "" {
		toolHeader = tc.Name
	}
	if toolHeader == "" {
		toolHeader = tc.ToolCallID
	}
	if tc.Kind != "" {
		toolHeader = fmt.Sprintf("[%s] %s", tc.Kind, toolHeader)
	}
	lines = append(lines, styles.ToolName.Render(truncateSingleLine(toolHeader, width-6)))

	if len(tc.RawInput) > 0 {
		if summary := summarizeJSONInput(tc.RawInput); summary != "" && !strings.Contains(toolHeader, summary) {
			lines = append(lines, styles.ToolMeta.Render("input: "+truncateSingleLine(summary, width-13)))
		}
	}
	if len(tc.Locations) > 0 {
		lines = append(lines, styles.ToolMeta.Render("path : "+truncateSingleLine(tc.Locations[0].Path, width-13)))
	}

	lines = append(lines, "")
	for i, opt := range p.Event.Params.Options {
		cursor := "  "
		style := styles.ModalItem
		if i == p.Cursor {
			cursor = "> "
			style = styles.ModalSelected
		}
		shortcut := fmt.Sprintf("[%d] ", i+1)
		kindHint := ""
		if opt.Kind != "" {
			kindHint = " " + styles.ToolMeta.Render("("+opt.Kind+")")
		}
		lines = append(lines, style.Render(cursor+shortcut+opt.Name)+kindHint)
	}

	return styles.PermBox.Width(width).Render(strings.Join(lines, "\n"))
}
