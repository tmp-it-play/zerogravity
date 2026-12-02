package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tmp-it-play/zerogravity/internal/acp"
	"github.com/tmp-it-play/zerogravity/internal/config"
	"github.com/tmp-it-play/zerogravity/internal/router"
	"github.com/tmp-it-play/zerogravity/internal/tui"
)

const appVersion = "0.4.1"

func main() {
	var (
		agyBin      string
		cwdFlag     string
		skipPerms   bool
		sandboxMode bool
		showVersion bool
	)

	flag.StringVar(&agyBin, "agy", "agy", "Path to the agy executable")
	flag.StringVar(&cwdFlag, "cwd", "", "Working directory for the ACP session (defaults to current directory)")
	flag.BoolVar(&skipPerms, "dangerously-skip-permissions", false, "Pass --dangerously-skip-permissions to agy acp")
	flag.BoolVar(&sandboxMode, "sandbox", false, "Pass --sandbox to agy acp")
	flag.BoolVar(&showVersion, "version", false, "Print version and exit")
	themeFlag := flag.String("theme", "", "Color theme: orbital, violet, teal, mono (overrides saved /theme choice)")
	flag.Parse()

	if showVersion {
		fmt.Printf("zgy %s\n", appVersion)
		return
	}

	cwd := cwdFlag
	if cwd == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			fmt.Fprintf(os.Stderr, "zgy: failed to determine working directory: %v\n", err)
			os.Exit(1)
		}
	} else {
		abs, err := filepath.Abs(cwd)
		if err != nil {
			fmt.Fprintf(os.Stderr, "zgy: invalid --cwd %q: %v\n", cwd, err)
			os.Exit(1)
		}
		cwd = abs
	}

	acpArgs := []string{"acp"}
	if skipPerms {
		acpArgs = append(acpArgs, "--dangerously-skip-permissions")
	}
	if sandboxMode {
		acpArgs = append(acpArgs, "--sandbox")
	}

	client, err := acp.Start(acp.ProcessConfig{
		Command: agyBin,
		Args:    acpArgs,
		Dir:     cwd,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "zgy: failed to start %s acp: %v\n", agyBin, err)
		os.Exit(1)
	}
	defer func() {
		_ = client.Close()
	}()

	// Global settings, then <cwd>/.zgy/config.toml overrides for this workspace.
	cfgPath, _ := config.Path()
	settings := config.LoadLayered(cfgPath, config.ProjectPath(cwd))
	theme := *themeFlag
	if theme == "" {
		theme = settings["theme"]
	}

	model := tui.NewModel(tui.Config{
		Client:       client,
		Cwd:          cwd,
		GitBranch:    detectGitBranch(cwd),
		AppVersion:   appVersion,
		ClientName:   "zerogravity",
		Theme:        theme,
		Background:   settings["background"],
		ConfigPath:   cfgPath,
		Roles:        router.FromConfig(settings),
		ShowThinking: settings["show_thinking"] == "true",
		ShowDiffs:    settings["show_diffs"] == "true",

		SystemPromptAppend: settings["system_prompt_append"],
	})

	// Alt screen, mouse mode and the cursor are declared per frame in Model.View.
	prog := tea.NewProgram(model)

	if _, err := prog.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "zgy: runtime error: %v\n", err)
		os.Exit(1)
	}
}

func detectGitBranch(dir string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()

	cmd := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--abbrev-ref", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
