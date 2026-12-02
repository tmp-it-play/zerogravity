package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGetSetRoundTripKeepsOtherKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "zgy", "config.toml")
	if got := Get(path, "theme"); got != "" {
		t.Fatalf("missing file should read empty, got %q", got)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# zgy\nother = \"x\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Set(path, "theme", "paper"); err != nil {
		t.Fatal(err)
	}
	if err := Set(path, "theme", "ink"); err != nil {
		t.Fatal(err)
	}
	if got := Get(path, "theme"); got != "ink" {
		t.Fatalf("theme = %q, want ink", got)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), `other = "x"`) || strings.Count(string(data), "theme") != 1 {
		t.Fatalf("unexpected file content:\n%s", data)
	}
}

func TestLoadLayeredProjectOverridesGlobal(t *testing.T) {
	dir := t.TempDir()
	global := filepath.Join(dir, "global.toml")
	project := ProjectPath(filepath.Join(dir, "ws"))
	if err := Set(global, "theme", "ink"); err != nil {
		t.Fatal(err)
	}
	if err := Set(global, "role.scout.effort", "low"); err != nil {
		t.Fatal(err)
	}
	if err := Set(project, "role.scout.effort", "medium"); err != nil {
		t.Fatal(err)
	}
	kv := LoadLayered(global, project, filepath.Join(dir, "missing.toml"))
	if kv["theme"] != "ink" || kv["role.scout.effort"] != "medium" {
		t.Fatalf("layered = %v", kv)
	}
}
