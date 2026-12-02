package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type SelectorKind string

const (
	SelectorMode    SelectorKind = "mode"
	SelectorThink   SelectorKind = "think"
	SelectorTheme   SelectorKind = "theme"
	SelectorRewind  SelectorKind = "rewind"
	SelectorSession SelectorKind = "session"
)

type SelectorItem struct {
	ID          string
	Name        string
	Description string
	Active      bool
}

type SelectorModal struct {
	Kind   SelectorKind
	Title  string
	Items  []SelectorItem
	Cursor int
	Offset int
}

const maxVisibleSelectorItems = 8

func NewSelectorModal(kind SelectorKind, title string, items []SelectorItem) *SelectorModal {
	cursor := 0
	for i, it := range items {
		if it.Active {
			cursor = i
			break
		}
	}
	m := &SelectorModal{
		Kind:   kind,
		Title:  title,
		Items:  items,
		Cursor: cursor,
	}
	m.ensureVisible()
	return m
}

type SelectorDecision struct {
	Closed   bool
	Selected *SelectorItem
}

func (s *SelectorModal) HandleKey(msg tea.KeyMsg) SelectorDecision {
	switch msg.String() {
	case "esc":
		return SelectorDecision{Closed: true}
	case "up", "k":
		if len(s.Items) > 0 {
			s.Cursor--
			if s.Cursor < 0 {
				s.Cursor = len(s.Items) - 1
			}
			s.ensureVisible()
		}
	case "down", "j":
		if len(s.Items) > 0 {
			s.Cursor = (s.Cursor + 1) % len(s.Items)
			s.ensureVisible()
		}
	case "enter":
		if len(s.Items) > 0 && s.Cursor >= 0 && s.Cursor < len(s.Items) {
			chosen := s.Items[s.Cursor]
			return SelectorDecision{Closed: true, Selected: &chosen}
		}
		return SelectorDecision{Closed: true}
	}
	return SelectorDecision{}
}

func (s *SelectorModal) ensureVisible() {
	if s.Cursor < s.Offset {
		s.Offset = s.Cursor
	}
	if s.Cursor >= s.Offset+maxVisibleSelectorItems {
		s.Offset = s.Cursor - maxVisibleSelectorItems + 1
	}
	if s.Offset < 0 {
		s.Offset = 0
	}
}

func (s *SelectorModal) View(width int, styles Styles) string {
	if width < 30 {
		width = 30
	}
	var lines []string
	lines = append(lines, styles.ModalTitle.Render(s.Title))

	end := s.Offset + maxVisibleSelectorItems
	if end > len(s.Items) {
		end = len(s.Items)
	}

	innerW := max(20, width-4)
	labelColW := 0
	for i := s.Offset; i < end; i++ {
		lbl := selectorItemLabel(s.Items[i])
		if w := lipgloss.Width(lbl); w > labelColW {
			labelColW = w
		}
	}
	maxLabelCol := min(28, max(12, innerW/3))
	if labelColW > maxLabelCol {
		labelColW = maxLabelCol
	}

	for i := s.Offset; i < end; i++ {
		it := s.Items[i]
		cursor := "  "
		style := styles.ModalItem
		if i == s.Cursor {
			cursor = "> "
			style = styles.ModalSelected
		}
		activeMark := "  "
		if it.Active {
			activeMark = "* "
		}
		label := selectorItemLabel(it)
		if it.Description == "" {
			lines = append(lines, style.Render(cursor+activeMark+truncateSingleLine(label, innerW-4)))
			continue
		}
		left := padRight(truncateSingleLine(label, labelColW), labelColW)
		descRoom := innerW - 4 - labelColW - 2
		line := style.Render(cursor + activeMark + left)
		if descRoom >= 8 {
			line += "  " + styles.ToolMeta.Render(truncateSingleLine(it.Description, descRoom))
		}
		lines = append(lines, line)
	}

	if len(s.Items) > maxVisibleSelectorItems {
		lines = append(lines, styles.ToolMeta.Render(fmt.Sprintf("  %d/%d", s.Cursor+1, len(s.Items))))
	}

	return styles.ModalBox.Width(width).Render(strings.Join(lines, "\n"))
}

func selectorItemLabel(it SelectorItem) string {
	if it.Name != "" {
		return it.Name
	}
	return it.ID
}
