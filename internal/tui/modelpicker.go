package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/tmp-it-play/zerogravity/internal/acp"
)

type effortChoice struct {
	Value string
	Name  string
}

// modelChoice is a base model (e.g. "gemini-4-carbon") plus the efforts the agent
// exposes for it as "<base>-<effort>" entries in availableModels.
type modelChoice struct {
	ID      string
	Name    string
	Efforts []effortChoice
}

var defaultEffortLevels = []effortChoice{
	{"low", "Low"}, {"medium", "Medium"}, {"high", "High"}, {"xhigh", "Extra"},
}

// effortLevels returns the agent's thought_level options in order, or the known defaults.
func effortLevels(cfg []acp.ConfigOption) []effortChoice {
	for _, o := range cfg {
		if (o.ID == "thought_level" || o.Category == "thought_level") && len(o.Options) > 0 {
			out := make([]effortChoice, 0, len(o.Options))
			for _, v := range o.Options {
				out = append(out, effortChoice{v.Value, v.Name})
			}
			return out
		}
	}
	return defaultEffortLevels
}

// splitModelID separates a trailing effort level from a model ID. IDs whose suffix is
// not a known level (e.g. "gemini-pro-orchestrator-neon") are returned whole.
func splitModelID(id string, levels []effortChoice) (base, effort string) {
	for _, l := range levels {
		if b, ok := strings.CutSuffix(id, "-"+l.Value); ok && b != "" {
			return b, l.Value
		}
	}
	return id, ""
}

// buildModelChoices lists base models from the "model" config option, falling back to
// deriving bases from availableModels when the agent does not report that option.
func buildModelChoices(cfg []acp.ConfigOption, available []acp.ModelInfo) []modelChoice {
	levels := effortLevels(cfg)
	exists := make(map[string]bool, len(available))
	for _, a := range available {
		exists[a.ModelID] = true
	}

	var bases []modelChoice
	for _, o := range cfg {
		if (o.ID == "model" || o.Category == "model") && len(o.Options) > 0 {
			for _, v := range o.Options {
				bases = append(bases, modelChoice{ID: v.Value, Name: nonEmpty(v.Name, v.Value)})
			}
			break
		}
	}
	if len(bases) == 0 {
		seen := map[string]bool{}
		for _, a := range available {
			base, effort := splitModelID(a.ModelID, levels)
			if seen[base] {
				continue
			}
			seen[base] = true
			name := a.Name
			if effort != "" {
				if i := strings.LastIndex(name, " ("); i > 0 {
					name = name[:i]
				}
			}
			bases = append(bases, modelChoice{ID: base, Name: nonEmpty(name, base)})
		}
	}

	for i := range bases {
		for _, l := range levels {
			if exists[bases[i].ID+"-"+l.Value] {
				bases[i].Efforts = append(bases[i].Efforts, l)
			}
		}
	}
	return bases
}

// effectiveEffort returns want when the model supports it, otherwise the supported
// effort closest to it in the global level order (lower wins ties), or "" for none.
func (c modelChoice) effectiveEffort(want string, levels []effortChoice) string {
	if len(c.Efforts) == 0 {
		return ""
	}
	rank := func(v string) int {
		for i, l := range levels {
			if l.Value == v {
				return i
			}
		}
		return -1
	}
	target := rank(want)
	if target < 0 {
		target = rank("high")
	}
	best, bestDist := c.Efforts[0].Value, 1<<30
	for _, e := range c.Efforts {
		d := rank(e.Value) - target
		if d < 0 {
			d = -d
		}
		if d < bestDist {
			best, bestDist = e.Value, d
		}
	}
	return best
}

// modelIDFor builds the ID to pass to session/set_model for a base and effort.
func (c modelChoice) modelIDFor(effort string) string {
	if effort == "" {
		return c.ID
	}
	return c.ID + "-" + effort
}

// ModelPicker selects a base model with Up/Down and its effort with Left/Right.
type ModelPicker struct {
	Models     []modelChoice
	Levels     []effortChoice
	Cursor     int
	ActiveBase string
	// wantEffort is the user's chosen effort; it survives moving across models that
	// lack it so moving back restores it.
	wantEffort string
}

func NewModelPicker(models []modelChoice, levels []effortChoice, currentID, currentEffort string) *ModelPicker {
	base, effort := splitModelID(currentID, levels)
	if effort == "" {
		effort = currentEffort
	}
	p := &ModelPicker{Models: models, Levels: levels, ActiveBase: base, wantEffort: effort}
	for i, mc := range models {
		if mc.ID == base || mc.ID == currentID {
			p.Cursor = i
			p.ActiveBase = mc.ID
			break
		}
	}
	return p
}

func (p *ModelPicker) selected() modelChoice { return p.Models[p.Cursor] }

// Effort is the effort that would be applied for the highlighted model.
func (p *ModelPicker) Effort() string { return p.selected().effectiveEffort(p.wantEffort, p.Levels) }

// SelectedModelID is the ID Enter would apply.
func (p *ModelPicker) SelectedModelID() string { return p.selected().modelIDFor(p.Effort()) }

type ModelPickerDecision struct {
	Closed  bool
	ModelID string
}

func (p *ModelPicker) HandleKey(msg tea.KeyPressMsg) ModelPickerDecision {
	if len(p.Models) == 0 {
		return ModelPickerDecision{Closed: true}
	}
	switch msg.String() {
	case "esc":
		return ModelPickerDecision{Closed: true}
	case "up", "k":
		p.Cursor = (p.Cursor - 1 + len(p.Models)) % len(p.Models)
	case "down", "j":
		p.Cursor = (p.Cursor + 1) % len(p.Models)
	case "left", "h", "-":
		p.stepEffort(-1)
	case "right", "l", "+", "=":
		p.stepEffort(1)
	case "enter":
		return ModelPickerDecision{Closed: true, ModelID: p.SelectedModelID()}
	}
	return ModelPickerDecision{}
}

func (p *ModelPicker) stepEffort(delta int) {
	efforts := p.selected().Efforts
	if len(efforts) == 0 {
		return
	}
	cur := p.Effort()
	idx := 0
	for i, e := range efforts {
		if e.Value == cur {
			idx = i
		}
	}
	p.wantEffort = efforts[(idx+delta+len(efforts))%len(efforts)].Value
}

func (p *ModelPicker) View(width int, s Styles) string {
	width = max(30, width)
	lines := []string{s.ModalTitle.Render("Select Model")}
	nameW := 0
	for _, mc := range p.Models {
		nameW = max(nameW, ansi.StringWidth(mc.Name))
	}
	nameW = min(nameW, width-24)
	for i, mc := range p.Models {
		cursor, style := "  ", s.ModalItem
		if i == p.Cursor {
			cursor, style = "> ", s.ModalSelected
		}
		mark := "  "
		if mc.ID == p.ActiveBase {
			mark = "* "
		}
		name := truncateSingleLine(mc.Name, nameW)
		line := style.Render(cursor + mark + name)
		if len(mc.Efforts) == 0 {
			line += strings.Repeat(" ", nameW-ansi.StringWidth(name)) + s.Label.Render("  no effort levels")
		}
		lines = append(lines, line)
	}

	lines = append(lines, "", effortBar(p.selected().Efforts, p.Effort(), s),
		s.Label.Render(truncateSingleLine("Up/Dn model | Left/Right effort | Enter apply | Esc cancel", width-4)))
	return s.ModalBox.Width(width).Render(strings.Join(lines, "\n"))
}
