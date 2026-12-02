package tui

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

const (
	shellTimeout   = 2 * time.Minute
	shellMaxOutput = 64 * 1024
)

type shellDoneMsg struct {
	entry    *TranscriptEntry
	output   string
	exitCode int
}

func shellCommand(ctx context.Context, line string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		// Force UTF-8 so Korean output from native commands is not mangled by the OEM code page.
		return exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
			"[Console]::OutputEncoding=[Text.Encoding]::UTF8; "+line)
	}
	return exec.CommandContext(ctx, "sh", "-c", line)
}

// runShellCmd executes a user-typed `!command` in cwd without involving the agent.
func runShellCmd(entry *TranscriptEntry, cwd, line string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), shellTimeout)
		defer cancel()
		cmd := shellCommand(ctx, line)
		cmd.Dir = cwd
		out, err := cmd.CombinedOutput()
		text := strings.TrimSpace(strings.ReplaceAll(string(out), "\r\n", "\n"))
		if len(text) > shellMaxOutput {
			text = "...(truncated)\n" + text[len(text)-shellMaxOutput:]
		}
		code := 0
		var exitErr *exec.ExitError
		switch {
		case errors.As(err, &exitErr):
			code = exitErr.ExitCode()
		case err != nil:
			code = -1
			text = strings.TrimSpace(text + "\n" + err.Error())
		}
		if ctx.Err() == context.DeadlineExceeded {
			text = strings.TrimSpace(text + "\n(timed out after " + shellTimeout.String() + ")")
		}
		return shellDoneMsg{entry: entry, output: text, exitCode: code}
	}
}
