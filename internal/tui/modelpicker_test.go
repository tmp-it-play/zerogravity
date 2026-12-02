package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func key(code rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: code} }

func openPicker(t *testing.T) (*Model, *fakeClient) {
	t.Helper()
	m, fc := setupReadyModel(t)
	m.input.SetValue("/model")
	m.Update(key(tea.KeyEnter))
	if m.modelPicker == nil {
		t.Fatalf("/model should open the picker")
	}
	return m, fc
}

func TestModelChoicesUseBaseModelsAndPerModelEfforts(t *testing.T) {
	m, _ := setupReadyModel(t)
	models := buildModelChoices(m.configOptions, m.availableModels)
	got := map[string]string{}
	var names []string
	for _, mc := range models {
		var e []string
		for _, x := range mc.Efforts {
			e = append(e, x.Value)
		}
		got[mc.ID] = strings.Join(e, ",")
		names = append(names, mc.Name)
	}
	want := map[string]string{
		"gemini-4-neon":                "low,medium,high,xhigh",
		"gemini-4-carbon":              "low,medium,high",
		"gemini-pro-orchestrator-neon": "",
		"gemini-pro-orchestrator":      "",
		"claude-opus-5-5":              "low,medium,high",
	}
	if len(models) != len(want) {
		t.Fatalf("expected %d base models, got %v", len(want), names)
	}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("%s efforts = %q, want %q", id, got[id], w)
		}
	}

	// Fallback without the "model" config option derives bases from availableModels.
	fallback := buildModelChoices(nil, m.availableModels)
	if len(fallback) != len(want) || fallback[0].Name != "Gemini 4 Neon" || len(fallback[0].Efforts) != 4 {
		t.Fatalf("fallback choices wrong: %+v", fallback)
	}
}

func TestModelPickerNavigationAndEffortCorrection(t *testing.T) {
	m, fc := openPicker(t)
	p := m.modelPicker
	if p.SelectedModelID() != "gemini-4-neon-high" {
		t.Fatalf("picker should start on the active model, got %s", p.SelectedModelID())
	}

	m.Update(key(tea.KeyRight))
	if p.Effort() != "xhigh" {
		t.Fatalf("Right should raise effort to xhigh, got %s", p.Effort())
	}
	m.Update(key(tea.KeyRight))
	if p.Effort() != "low" {
		t.Fatalf("Right should wrap to low, got %s", p.Effort())
	}
	m.Update(key(tea.KeyLeft))
	if p.Effort() != "xhigh" {
		t.Fatalf("Left should wrap back to xhigh, got %s", p.Effort())
	}

	// Carbon has no xhigh: effort is corrected to the nearest supported level.
	m.Update(key(tea.KeyDown))
	if p.SelectedModelID() != "gemini-4-carbon-high" {
		t.Fatalf("expected corrected gemini-4-carbon-high, got %s", p.SelectedModelID())
	}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "Effort: [ low | medium | *high* ]") || strings.Contains(view, "(gemini-4-carbon)") {
		t.Fatalf("effort bar/clean names missing:\n%s", view)
	}

	// Orchestrator has no effort; Left/Right are no-ops and the base ID is applied.
	m.Update(key(tea.KeyDown))
	m.Update(key(tea.KeyRight))
	if p.Effort() != "" || p.SelectedModelID() != "gemini-pro-orchestrator-neon" {
		t.Fatalf("orchestrator should have no effort, got %q / %s", p.Effort(), p.SelectedModelID())
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "Effort: n/a") {
		t.Fatalf("expected n/a effort for orchestrator")
	}

	// Moving back up restores the remembered xhigh on Neon.
	m.Update(key(tea.KeyUp))
	m.Update(key(tea.KeyUp))
	if p.SelectedModelID() != "gemini-4-neon-xhigh" {
		t.Fatalf("expected remembered xhigh on neon, got %s", p.SelectedModelID())
	}

	// k/j and h/l aliases, then Enter applies via set_model.
	m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	m.Update(tea.KeyPressMsg{Code: 'h', Text: "h"})
	_, cmd := m.Update(key(tea.KeyEnter))
	if m.modelPicker != nil || cmd == nil {
		t.Fatalf("Enter should close the picker and apply")
	}
	m.Update(cmd())
	if fc.lastModel != "gemini-4-carbon-medium" || m.currentModelID != "gemini-4-carbon-medium" {
		t.Fatalf("applied %q / current %q, want gemini-4-carbon-medium", fc.lastModel, m.currentModelID)
	}
	if m.findConfigOption("model").CurrentValue != "gemini-4-carbon" || m.currentEffort() != "medium" {
		t.Fatalf("config options not synced after set_model")
	}
	// Model label already includes "(Medium)", so status line should not duplicate "effort medium".
	statusLine := ansi.Strip(m.renderStatusLine())
	if !strings.Contains(statusLine, "Gemini 4 Carbon (Medium)") || strings.Contains(statusLine, "effort ") {
		t.Fatalf("status line should show effort inside model label without duplication: %s", statusLine)
	}
}

func TestModelArgAcceptsBaseAndFullIDs(t *testing.T) {
	m, fc := setupReadyModel(t)
	run := func(input string) {
		t.Helper()
		m.input.SetValue(input)
		_, cmd := m.Update(key(tea.KeyEnter))
		if cmd == nil {
			t.Fatalf("%s produced no command", input)
		}
		m.Update(cmd())
	}
	run("/model gemini-4-carbon-low")
	if fc.lastModel != "gemini-4-carbon-low" {
		t.Fatalf("full id: got %q", fc.lastModel)
	}
	run("/model claude-opus-5-5")
	if fc.lastModel != "claude-opus-5-5-low" {
		t.Fatalf("base id should keep current effort low, got %q", fc.lastModel)
	}
	run("/model gemini-pro-orchestrator")
	if fc.lastModel != "gemini-pro-orchestrator" {
		t.Fatalf("effortless base id: got %q", fc.lastModel)
	}
	if strings.Contains(ansi.Strip(m.renderStatusLine()), "effort") {
		t.Fatalf("status line should hide effort for effortless models")
	}
}

func TestEffortCommand(t *testing.T) {
	m, fc := setupReadyModel(t)

	m.input.SetValue("/effort")
	m.Update(key(tea.KeyEnter))
	if m.selector == nil || m.selector.Kind != SelectorThink || len(m.selector.Items) != 4 {
		t.Fatalf("/effort should open a 4-level picker for neon")
	}
	m.selector = nil

	m.input.SetValue("/effort LOW")
	_, cmd := m.Update(key(tea.KeyEnter))
	m.Update(cmd())
	if fc.lastConfigID != "thought_level" || fc.lastConfigV != "low" {
		t.Fatalf("expected thought_level=low, got %s=%s", fc.lastConfigID, fc.lastConfigV)
	}
	if m.findConfigOption("model") == nil || m.currentModelID != "gemini-4-neon-low" {
		t.Fatalf("partial config response must not drop options; model=%q", m.currentModelID)
	}

	m.input.SetValue("/think medium")
	_, cmd = m.Update(key(tea.KeyEnter))
	m.Update(cmd())
	if fc.lastConfigV != "medium" {
		t.Fatalf("/think alias should still work")
	}

	m.currentModelID = "claude-opus-5-5-high"
	m.input.SetValue("/effort xhigh")
	if _, cmd = m.Update(key(tea.KeyEnter)); cmd != nil {
		t.Fatalf("unsupported effort must not be sent")
	}
	if !strings.Contains(ansi.Strip(m.View().Content), `Effort "xhigh" is not available`) {
		t.Fatalf("expected unsupported effort error")
	}

	if len(MatchSlashCommands("/ef", nil)) != 1 || !strings.Contains(RenderHelpText(0), "/effort") {
		t.Fatalf("/effort should be in the palette and help")
	}
}
