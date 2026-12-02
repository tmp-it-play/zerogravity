package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/tmp-it-play/zerogravity/internal/router"
)

// RolePicker shows the role matrix; Up/Down picks a role, Left/Right tunes its effort
// for this apply, Enter switches the session to it.
type RolePicker struct {
	Roles   []router.Role
	Cursor  int
	Active  string
	models  map[string]modelChoice
	efforts map[string]string
}

func NewRolePicker(roles []router.Role, models []modelChoice, active string) *RolePicker {
	p := &RolePicker{Roles: roles, Active: active, models: map[string]modelChoice{}, efforts: map[string]string{}}
	for _, mc := range models {
		p.models[mc.ID] = mc
	}
	for i, r := range roles {
		if r.Name == active {
			p.Cursor = i
		}
	}
	return p
}

// Selected returns the highlighted role with any effort adjustment applied.
func (p *RolePicker) Selected() router.Role {
	r := p.Roles[p.Cursor]
	if e, ok := p.efforts[r.Name]; ok {
		r.Primary.Effort = e
	}
	return r
}

type RolePickerDecision struct {
	Closed bool
	Role   *router.Role
}

func (p *RolePicker) HandleKey(msg tea.KeyPressMsg) RolePickerDecision {
	if len(p.Roles) == 0 {
		return RolePickerDecision{Closed: true}
	}
	switch msg.String() {
	case "esc":
		return RolePickerDecision{Closed: true}
	case "up", "k":
		p.Cursor = (p.Cursor - 1 + len(p.Roles)) % len(p.Roles)
	case "down", "j":
		p.Cursor = (p.Cursor + 1) % len(p.Roles)
	case "left", "h", "-":
		p.stepEffort(-1)
	case "right", "l", "+", "=":
		p.stepEffort(1)
	case "enter":
		r := p.Selected()
		return RolePickerDecision{Closed: true, Role: &r}
	}
	return RolePickerDecision{}
}

func (p *RolePicker) stepEffort(delta int) {
	r := p.Selected()
	efforts := p.models[r.Primary.Model].Efforts
	if len(efforts) == 0 {
		return
	}
	idx := 0
	for i, e := range efforts {
		if e.Value == r.Primary.Effort {
			idx = i
		}
	}
	p.efforts[r.Name] = efforts[(idx+delta+len(efforts))%len(efforts)].Value
}

func (p *RolePicker) View(width int, s Styles) string {
	width = max(30, width)
	inner := width - 4
	lines := []string{s.ModalTitle.Render("Roles")}
	for i := range p.Roles {
		r := p.Roles[i]
		if e, ok := p.efforts[r.Name]; ok {
			r.Primary.Effort = e
		}
		cursor, style := "  ", s.ModalItem
		if i == p.Cursor {
			cursor, style = "> ", s.ModalSelected
		}
		mark := "  "
		if r.Name == p.Active {
			mark = "* "
		}
		model := r.Primary.Model
		if mc, ok := p.models[model]; ok {
			model = mc.Name
		}
		if r.Primary.Effort != "" {
			model += " / " + r.Primary.Effort
		}
		name := style.Render(cursor + mark + padRight(r.Name, 9))
		lines = append(lines, ansi.Truncate(name+s.Text.Render(model)+s.Label.Render("  "+r.Purpose), inner, "..."))
	}

	sel := p.Selected()
	chain := make([]string, 0, len(sel.Fallback))
	for _, f := range sel.Fallback {
		chain = append(chain, f.String())
	}
	if len(chain) > 0 {
		lines = append(lines, "", s.Label.Render(truncateSingleLine("fallback: "+strings.Join(chain, " -> "), inner)))
	} else {
		lines = append(lines, "")
	}
	if sel.Auto {
		lines = append(lines, s.Label.Render(truncateSingleLine("auto: opposite model family of builder", inner)))
	}
	lines = append(lines,
		effortBar(p.models[sel.Primary.Model].Efforts, sel.Primary.Effort, s),
		s.Label.Render(truncateSingleLine("Up/Dn role | Left/Right effort | Enter apply | Esc cancel", inner)))
	return s.ModalBox.Width(width).Render(strings.Join(lines, "\n"))
}

// effortBar renders "Effort: [ low | *medium* | high ]" or "Effort: n/a".
func effortBar(efforts []effortChoice, current string, s Styles) string {
	if len(efforts) == 0 {
		return s.Label.Render("Effort: n/a for this model")
	}
	parts := make([]string, 0, len(efforts))
	for _, e := range efforts {
		if e.Value == current {
			parts = append(parts, s.ModalSelected.Render("*"+e.Value+"*"))
		} else {
			parts = append(parts, s.ModalItem.Render(e.Value))
		}
	}
	return s.Label.Render("Effort: [ ") + strings.Join(parts, s.Label.Render(" | ")) + s.Label.Render(" ]")
}

func padRight(s string, w int) string {
	if pad := w - ansi.StringWidth(s); pad > 0 {
		return s + strings.Repeat(" ", pad)
	}
	return s
}
