package tui

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/tmp-it-play/zerogravity/internal/config"
)

func TestSettingsPanelTabsSearchAndToggles(t *testing.T) {
	m, _ := setupReadyModel(t)
	m.cfg.ConfigPath = filepath.Join(t.TempDir(), "zgy", "config.toml")
	m.planTier = parsePlanTier(json.RawMessage(`{"antigravity":{"tier":{"name":"Google AI Pro"}}}`))

	// /status opens Status tab
	m.input.SetValue("/status")
	m.Update(key(tea.KeyEnter))
	if m.settingsModal == nil || m.settingsModal.Tab != SettingsTabStatus || m.View().Cursor != nil {
		t.Fatalf("/status should open Status tab and hide cursor")
	}
	statusView := ansi.Strip(m.View().Content)
	for _, want := range []string{"Settings", "Status", "Config", "Usage", "Google AI Pro", "sess-test-1234", "C:\\work\\zerogravity"} {
		if !strings.Contains(statusView, want) {
			t.Fatalf("Status tab missing %q:\n%s", want, statusView)
		}
	}

	// Right arrow switches Status -> Config
	m.Update(key(tea.KeyRight))
	if m.settingsModal.Tab != SettingsTabConfig {
		t.Fatalf("Right should switch to Config tab, got %v", m.settingsModal.Tab)
	}

	// Typing filters Config settings and Enter toggles Show thinking blocks
	typeText(m, "thinking")
	cfgView := ansi.Strip(m.View().Content)
	if !strings.Contains(cfgView, "Show thinking blocks") {
		t.Fatalf("Config search should show thinking setting:\n%s", cfgView)
	}
	m.Update(key(tea.KeyEnter))
	if !m.transcript.ShowThinking {
		t.Fatalf("Enter should toggle ShowThinking on")
	}
	if got := config.Get(m.cfg.ConfigPath, "show_thinking"); got != "true" {
		t.Fatalf("expected show_thinking=true saved, got %q", got)
	}

	// Esc clears search first, second Esc closes modal
	m.Update(key(tea.KeyEsc))
	if m.settingsModal == nil || m.settingsModal.Search != "" {
		t.Fatalf("first Esc should clear search query without closing")
	}
	m.Update(key(tea.KeyEsc))
	if m.settingsModal != nil {
		t.Fatalf("second Esc should close Settings modal")
	}

	// /config alias opens Config tab directly, Tab switches to Usage
	m.input.SetValue("/config")
	m.Update(key(tea.KeyEnter))
	if m.settingsModal == nil || m.settingsModal.Tab != SettingsTabConfig {
		t.Fatalf("/config should open Config tab")
	}
	m.Update(key(tea.KeyTab))
	if m.settingsModal.Tab != SettingsTabUsage {
		t.Fatalf("Tab should switch Config -> Usage, got %v", m.settingsModal.Tab)
	}
	usageView := ansi.Strip(m.View().Content)
	for _, want := range []string{"Context window", "Prompt cache efficiency", "Session tokens", "Google AI Pro"} {
		if !strings.Contains(usageView, want) {
			t.Fatalf("Usage tab missing %q:\n%s", want, usageView)
		}
	}
}
