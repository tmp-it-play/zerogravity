package acp

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestLiveAgyACP exercises the real `agy acp` binary when ZGY_LIVE_ACP=1 is set.
func TestLiveAgyACP(t *testing.T) {
	if os.Getenv("ZGY_LIVE_ACP") != "1" {
		t.Skip("set ZGY_LIVE_ACP=1 to run live agy acp integration test")
	}

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}

	client, err := Start(ProcessConfig{Dir: cwd})
	if err != nil {
		t.Fatalf("Start agy acp: %v", err)
	}
	defer func() {
		if err := client.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	initRes, err := client.Initialize(ctx, "zerogravity-test", "0.1.0")
	if err != nil {
		t.Fatalf("Initialize: %v", err)
	}
	t.Logf("Connected to %s %s (protocol v%d)", initRes.AgentInfo.Name, initRes.AgentInfo.Version, initRes.ProtocolVersion)

	sessRes, err := client.NewSession(ctx, cwd)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	if sessRes.SessionID == "" {
		t.Fatalf("empty sessionId")
	}
	t.Logf("Session=%s Model=%s Mode=%s", sessRes.SessionID, sessRes.Models.CurrentModelID, sessRes.Modes.CurrentModeID)

	if err := client.SetMode(ctx, sessRes.SessionID, "plan"); err != nil {
		t.Fatalf("SetMode(plan): %v", err)
	}
	if err := client.SetMode(ctx, sessRes.SessionID, "default"); err != nil {
		t.Fatalf("SetMode(default): %v", err)
	}

	var mu sync.Mutex
	var streamed strings.Builder
	stopEv := make(chan struct{})
	defer close(stopEv)

	go func() {
		for {
			select {
			case <-stopEv:
				return
			case ev := <-client.Events():
				if ue, ok := ev.(UpdateEvent); ok {
					if ue.Notification.Update.SessionUpdate == "agent_message_chunk" && ue.Notification.Update.Content != nil {
						mu.Lock()
						streamed.WriteString(ue.Notification.Update.Content.Text)
						mu.Unlock()
					}
				}
			}
		}
	}()

	res, err := client.Prompt(ctx, sessRes.SessionID, "Reply with exactly: ZGY_LIVE_OK")
	if err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	if res.StopReason != "end_turn" {
		t.Fatalf("expected stopReason end_turn, got %q", res.StopReason)
	}
	if err := client.CloseSession(ctx, sessRes.SessionID); err != nil {
		t.Logf("CloseSession notice: %v", err)
	}

	time.Sleep(150 * time.Millisecond)
	mu.Lock()
	got := streamed.String()
	mu.Unlock()
	if !strings.Contains(got, "ZGY_LIVE_OK") {
		t.Fatalf("expected streamed output to contain ZGY_LIVE_OK, got %q", got)
	}
	t.Logf("Streamed response: %q (tokens=%d)", got, res.Usage.TotalTokens)
}
