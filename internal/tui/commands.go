package tui

import (
	"fmt"
	"strings"

	"github.com/tmp-it-play/zerogravity/internal/acp"
)

type SlashCommand struct {
	Name        string
	Usage       string
	Description string
}

var BuiltinCommands = []SlashCommand{
	{Name: "/help", Usage: "/help", Description: "Show available commands and keybindings"},
	{Name: "/clear", Usage: "/clear", Description: "Clear transcript and start a new ACP session"},
	{Name: "/settings", Usage: "/settings", Description: "Open Settings (Status / Config / Usage, alias: /config)"},
	{Name: "/status", Usage: "/status", Description: "Open Settings > Status (session, model, backend info)"},
	{Name: "/usage", Usage: "/usage", Description: "Open Settings > Usage (context, cache, tokens, latency)"},
	{Name: "/roles", Usage: "/roles", Description: "Role matrix: pick a role, tune effort, apply"},
	{Name: "/role", Usage: "/role <name>", Description: "Switch to a role (scout, builder, planner, verifier)"},
	{Name: "/sessions", Usage: "/sessions", Description: "List recent sessions in this workspace"},
	{Name: "/resume", Usage: "/resume [id]", Description: "Resume a session (picker, or ID prefix)"},
	{Name: "/mode", Usage: "/mode [id]", Description: "Switch execution mode or open mode picker"},
	{Name: "/model", Usage: "/model [id]", Description: "Pick a model (Up/Down) and its effort (Left/Right)"},
	{Name: "/effort", Usage: "/effort [level]", Description: "Set effort for the current model (alias: /think)"},
	{Name: "/theme", Usage: "/theme [name]", Description: "Switch color theme (orbital, violet, teal, mono)"},
	{Name: "/quit", Usage: "/quit", Description: "Exit zgy cleanly (alias: /exit)"},
}

// ParseSlashCommand splits a leading "/cmd args..." input. Returns ok=false for normal prompts.
func ParseSlashCommand(input string) (cmd string, args string, ok bool) {
	trimmed := strings.TrimSpace(input)
	if !strings.HasPrefix(trimmed, "/") {
		return "", "", false
	}
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return "", "", false
	}
	cmd = strings.ToLower(fields[0])
	rest := strings.TrimSpace(strings.TrimPrefix(trimmed, fields[0]))
	return cmd, rest, true
}

// IsBuiltinSlashCommand checks whether cmd is handled locally by the TUI.
func IsBuiltinSlashCommand(cmd string) bool {
	if cmd == "/exit" || cmd == "/think" || cmd == "/config" {
		return true
	}
	for _, c := range BuiltinCommands {
		if c.Name == cmd {
			return true
		}
	}
	return false
}

// MatchSlashCommands returns built-in and agent-provided commands whose name starts with
// the typed prefix. It returns nil unless input is a single "/word" token.
func MatchSlashCommands(input string, server []acp.AvailableCommand) []SlashCommand {
	if !strings.HasPrefix(input, "/") || strings.ContainsAny(input, " \n") {
		return nil
	}
	prefix := strings.ToLower(input)
	var out []SlashCommand
	for _, c := range BuiltinCommands {
		if strings.HasPrefix(c.Name, prefix) {
			out = append(out, c)
		}
	}
	for _, sc := range server {
		name := "/" + strings.TrimPrefix(sc.Name, "/")
		if IsBuiltinSlashCommand(name) || !strings.HasPrefix(strings.ToLower(name), prefix) {
			continue
		}
		out = append(out, SlashCommand{Name: name, Usage: name, Description: sc.Description})
	}
	return out
}

func RenderHelpText(extraServerCommands int) string {
	var b strings.Builder
	b.WriteString("Built-in commands:\n")
	for _, c := range BuiltinCommands {
		b.WriteString(fmt.Sprintf("  %-18s %s\n", c.Usage, c.Description))
	}
	b.WriteString(fmt.Sprintf("  %-18s %s\n", "!<command>", "Run a shell command in the workspace (not sent to the agent)"))
	b.WriteString("\nKeybindings:\n")
	b.WriteString("  Enter              Send message or run command\n")
	b.WriteString("  Ctrl+J / Alt+Enter Insert newline in input\n")
	b.WriteString("  /                  Command palette: Up/Down pick, Tab complete, Enter run\n")
	b.WriteString("  Up / Down          Navigate input history (at top/bottom line)\n")
	b.WriteString("  Ctrl+T             Toggle thinking blocks expand/collapse\n")
	b.WriteString("  Ctrl+O             Expand/collapse diffs and long shell output\n")
	b.WriteString("  PgUp / PgDown      Scroll conversation viewport\n")
	b.WriteString("  Esc                Cancel active response or close modal\n")
	b.WriteString("  Esc Esc            Rewind the last turn (asks first)\n")
	b.WriteString("  Ctrl+C             Cancel response, clear input, or exit\n")
	if extraServerCommands > 0 {
		b.WriteString(fmt.Sprintf("\nThe agent also exposes %d slash commands (shown in the / palette).", extraServerCommands))
	}
	return strings.TrimRight(b.String(), "\n")
}
