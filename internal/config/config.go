// Package config persists zgy user preferences in <UserConfigDir>/zgy/config.toml.
package config

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Path returns the config file location (e.g. %AppData%\zgy\config.toml on Windows).
func Path() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "zgy", "config.toml"), nil
}

// shortcut: only flat `key = "value"` lines are understood; switch to a TOML library once nested settings exist.

// ProjectPath is the per-workspace override file, <cwd>/.zgy/config.toml.
func ProjectPath(cwd string) string {
	return filepath.Join(cwd, ".zgy", "config.toml")
}

// Load reads every `key = value` line. A missing file yields an empty map.
func Load(path string) map[string]string {
	out := map[string]string{}
	data, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		if uq, err := strconv.Unquote(v); err == nil {
			v = uq
		}
		out[strings.TrimSpace(k)] = v
	}
	return out
}

// LoadLayered merges files in order; later files override earlier ones.
func LoadLayered(paths ...string) map[string]string {
	out := map[string]string{}
	for _, p := range paths {
		for k, v := range Load(p) {
			out[k] = v
		}
	}
	return out
}

// Get reads a top-level string key. Missing files or keys return "".
func Get(path, key string) string {
	return Load(path)[key]
}

// Set writes a top-level string key, keeping every other line intact.
func Set(path, key, value string) error {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	entry := key + " = " + strconv.Quote(value)
	var lines []string
	if len(data) > 0 {
		lines = strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	}
	replaced := false
	for i, line := range lines {
		if k, _, ok := strings.Cut(line, "="); ok && strings.TrimSpace(k) == key {
			lines[i] = entry
			replaced = true
		}
	}
	if !replaced {
		lines = append(lines, entry)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}
