package acp

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const maxStderrLines = 64

// ProcessConfig configures how the agy acp subprocess is spawned.
type ProcessConfig struct {
	Command string
	Args    []string
	Dir     string
	Env     []string
}

type stderrRing struct {
	mu    sync.Mutex
	lines []string
}

func (r *stderrRing) add(line string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.lines) >= maxStderrLines {
		r.lines = r.lines[1:]
	}
	r.lines = append(r.lines, line)
}

func (r *stderrRing) dump() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.lines, "\n")
}

// ProcessTransport wraps an OS subprocess communicating over stdio.
type ProcessTransport struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	stderr *stderrRing

	waitOnce sync.Once
	waitErr  error
	doneCh   chan struct{}
}

// StartProcess launches the ACP server process (defaulting to `agy acp`).
func StartProcess(cfg ProcessConfig) (*ProcessTransport, error) {
	command := cfg.Command
	if command == "" {
		command = "agy"
	}
	args := cfg.Args
	if len(args) == 0 {
		args = []string{"acp"}
	}

	cmd := exec.Command(command, args...)
	if cfg.Dir != "" {
		cmd.Dir = cfg.Dir
	}
	if len(cfg.Env) > 0 {
		cmd.Env = cfg.Env
	}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("create stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("create stdout pipe: %w", err)
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, fmt.Errorf("create stderr pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s %s: %w", command, strings.Join(args, " "), err)
	}

	pt := &ProcessTransport{
		cmd:    cmd,
		stdin:  stdin,
		stdout: stdout,
		stderr: &stderrRing{},
		doneCh: make(chan struct{}),
	}

	go func() {
		sc := bufio.NewScanner(stderrPipe)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			pt.stderr.add(sc.Text())
		}
	}()

	go func() {
		pt.waitOnce.Do(func() {
			pt.waitErr = cmd.Wait()
			close(pt.doneCh)
		})
	}()

	return pt, nil
}

func (p *ProcessTransport) Reader() io.Reader {
	return p.stdout
}

func (p *ProcessTransport) Writer() io.WriteCloser {
	return p.stdin
}

func (p *ProcessTransport) StderrTail() string {
	if p == nil || p.stderr == nil {
		return ""
	}
	return p.stderr.dump()
}

// Close closes stdin, waits briefly for graceful termination, and kills the
// subprocess if it does not exit in time.
func (p *ProcessTransport) Close(ctx context.Context) error {
	if p == nil {
		return nil
	}
	if p.stdin != nil {
		_ = p.stdin.Close()
	}

	timeout := 1500 * time.Millisecond
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-p.doneCh:
		return nil
	case <-ctx.Done():
	case <-timer.C:
	}

	if p.cmd != nil && p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}

	select {
	case <-p.doneCh:
	case <-time.After(2 * time.Second):
	}
	return nil
}
