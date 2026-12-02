package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"testing"
	"time"
)

func newMockPipePair(t *testing.T) (*Client, *bufio.Reader, io.WriteCloser, func()) {
	t.Helper()
	// client writes -> c2sW -> c2sR (mock server reads)
	// mock server writes -> s2cW -> s2cR (client reads)
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()

	client := NewClientFromStreams(s2cR, c2sW)
	cleanup := func() {
		_ = client.Close()
		_ = s2cW.Close()
		_ = c2sR.Close()
	}
	return client, bufio.NewReader(c2sR), s2cW, cleanup
}

func writeJSONLine(t *testing.T, w io.Writer, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if _, err := w.Write(append(b, '\n')); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func readJSONLine(t *testing.T, r *bufio.Reader) RPCMessage {
	t.Helper()
	line, err := r.ReadBytes('\n')
	if err != nil {
		t.Fatalf("read line: %v", err)
	}
	var msg RPCMessage
	if err := json.Unmarshal(line, &msg); err != nil {
		t.Fatalf("unmarshal line: %v", err)
	}
	return msg
}

func TestInitializeAndNewSession(t *testing.T) {
	client, srvR, srvW, cleanup := newMockPipePair(t)
	defer cleanup()

	go func() {
		req1 := readJSONLine(t, srvR)
		if req1.Method != "initialize" {
			t.Errorf("expected initialize, got %s", req1.Method)
		}
		writeJSONLine(t, srvW, map[string]any{
			"jsonrpc": "2.0",
			"id":      json.RawMessage(req1.ID),
			"result": map[string]any{
				"protocolVersion": 1,
				"agentInfo":       map[string]any{"name": "Antigravity ACP Server", "version": "1.5.21"},
			},
		})

		req2 := readJSONLine(t, srvR)
		if req2.Method != "session/new" {
			t.Errorf("expected session/new, got %s", req2.Method)
		}
		writeJSONLine(t, srvW, map[string]any{
			"jsonrpc": "2.0",
			"id":      json.RawMessage(req2.ID),
			"result": map[string]any{
				"sessionId": "sess-123",
				"models": map[string]any{
					"currentModelId": "gemini-4-neon-high",
					"availableModels": []map[string]any{
						{"modelId": "gemini-4-neon-high", "name": "Gemini 4 Neon (High)"},
					},
				},
				"modes": map[string]any{
					"currentModeId": "default",
					"availableModes": []map[string]any{
						{"id": "default", "name": "Default", "description": "Ask before edits"},
						{"id": "plan", "name": "Plan", "description": "Plan carefully"},
					},
				},
				"configOptions": []map[string]any{
					{
						"id":           "thought_level",
						"name":         "Thinking Level",
						"currentValue": "high",
						"options":      []map[string]any{{"value": "low", "name": "Low"}, {"value": "high", "name": "High"}},
					},
				},
			},
		})
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	initRes, err := client.Initialize(ctx, "zgy", "0.1.0")
	if err != nil {
		t.Fatalf("Initialize failed: %v", err)
	}
	if initRes.AgentInfo.Name != "Antigravity ACP Server" {
		t.Fatalf("unexpected agent name: %q", initRes.AgentInfo.Name)
	}

	sessRes, err := client.NewSession(ctx, "/tmp/work")
	if err != nil {
		t.Fatalf("NewSession failed: %v", err)
	}
	if sessRes.SessionID != "sess-123" {
		t.Fatalf("unexpected sessionId: %q", sessRes.SessionID)
	}
	if sessRes.Models == nil || sessRes.Models.CurrentModelID != "gemini-4-neon-high" {
		t.Fatalf("unexpected models state: %+v", sessRes.Models)
	}
	if sessRes.Modes == nil || sessRes.Modes.CurrentModeID != "default" {
		t.Fatalf("unexpected modes state: %+v", sessRes.Modes)
	}
}

func TestPromptStreamingAndPermissionRequest(t *testing.T) {
	client, srvR, srvW, cleanup := newMockPipePair(t)
	defer cleanup()

	permRespCh := make(chan RPCMessage, 1)

	go func() {
		req := readJSONLine(t, srvR)
		if req.Method != "session/prompt" {
			t.Errorf("expected session/prompt, got %s", req.Method)
		}

		// 1. Thought chunk
		writeJSONLine(t, srvW, map[string]any{
			"jsonrpc": "2.0",
			"method":  "session/update",
			"params": map[string]any{
				"sessionId": "sess-1",
				"update": map[string]any{
					"sessionUpdate": "agent_thought_chunk",
					"content":       map[string]any{"type": "text", "text": "thinking..."},
				},
			},
		})

		// 2. Tool call started
		writeJSONLine(t, srvW, map[string]any{
			"jsonrpc": "2.0",
			"method":  "session/update",
			"params": map[string]any{
				"sessionId": "sess-1",
				"update": map[string]any{
					"sessionUpdate": "tool_call",
					"toolCallId":    "tc-1",
					"name":          "run_command",
					"status":        "in_progress",
					"kind":          "execute",
					"title":         "echo hi",
				},
			},
		})

		// 3. Permission request (string ID to verify exact ID preservation)
		writeJSONLine(t, srvW, map[string]any{
			"jsonrpc": "2.0",
			"id":      "perm-req-42",
			"method":  "session/request_permission",
			"params": map[string]any{
				"sessionId": "sess-1",
				"toolCall": map[string]any{
					"toolCallId": "tc-1",
					"title":      "echo hi",
					"kind":       "execute",
				},
				"options": []map[string]any{
					{"optionId": "allow_once", "name": "Allow once", "kind": "allow_once"},
					{"optionId": "reject_once", "name": "Reject", "kind": "reject_once"},
				},
			},
		})

		// Wait for client's permission response
		permResp := readJSONLine(t, srvR)
		permRespCh <- permResp

		// 4. Tool call update with array content
		writeJSONLine(t, srvW, map[string]any{
			"jsonrpc": "2.0",
			"method":  "session/update",
			"params": map[string]any{
				"sessionId": "sess-1",
				"update": map[string]any{
					"sessionUpdate": "tool_call_update",
					"toolCallId":    "tc-1",
					"name":          "run_command",
					"status":        "completed",
					"kind":          "execute",
					"title":         "echo hi",
					"content": []map[string]any{
						{"type": "content", "content": map[string]any{"type": "text", "text": "hi\n"}},
					},
				},
			},
		})

		// 5. Message chunk
		writeJSONLine(t, srvW, map[string]any{
			"jsonrpc": "2.0",
			"method":  "session/update",
			"params": map[string]any{
				"sessionId": "sess-1",
				"update": map[string]any{
					"sessionUpdate": "agent_message_chunk",
					"content":       map[string]any{"type": "text", "text": "Done: hi"},
				},
			},
		})

		// 6. Prompt response
		writeJSONLine(t, srvW, map[string]any{
			"jsonrpc": "2.0",
			"id":      json.RawMessage(req.ID),
			"result": map[string]any{
				"stopReason": "end_turn",
				"usage":      map[string]any{"inputTokens": 100, "outputTokens": 20, "totalTokens": 120},
			},
		})
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	promptDone := make(chan *PromptResult, 1)
	go func() {
		res, err := client.Prompt(ctx, "sess-1", "say hi")
		if err != nil {
			t.Errorf("Prompt failed: %v", err)
			return
		}
		promptDone <- res
	}()

	var gotThought, gotToolStart, gotToolDone, gotMessage bool
	for !(gotThought && gotToolStart && gotToolDone && gotMessage) {
		select {
		case ev := <-client.Events():
			switch e := ev.(type) {
			case UpdateEvent:
				u := e.Notification.Update
				switch u.SessionUpdate {
				case "agent_thought_chunk":
					if u.Content != nil && u.Content.Text == "thinking..." {
						gotThought = true
					}
				case "tool_call":
					if u.ToolCallID == "tc-1" {
						gotToolStart = true
					}
				case "tool_call_update":
					if u.ToolCallID == "tc-1" && u.Status == "completed" && len(u.ToolContent) == 1 {
						gotToolDone = true
					}
				case "agent_message_chunk":
					if u.Content != nil && u.Content.Text == "Done: hi" {
						gotMessage = true
					}
				}
			case *PermissionEvent:
				if err := e.RespondSelected("allow_once"); err != nil {
					t.Fatalf("RespondSelected failed: %v", err)
				}
			}
		case <-ctx.Done():
			t.Fatalf("timed out waiting for events")
		}
	}

	permResp := <-permRespCh
	if string(permResp.ID) != `"perm-req-42"` {
		t.Fatalf("expected preserved string id, got %s", string(permResp.ID))
	}
	var parsedPerm RequestPermissionResult
	if err := json.Unmarshal(permResp.Result, &parsedPerm); err != nil {
		t.Fatalf("unmarshal perm result: %v", err)
	}
	if parsedPerm.Outcome.Outcome != "selected" || parsedPerm.Outcome.OptionID != "allow_once" {
		t.Fatalf("unexpected perm outcome: %+v", parsedPerm.Outcome)
	}

	res := <-promptDone
	if res.StopReason != "end_turn" {
		t.Fatalf("expected end_turn, got %q", res.StopReason)
	}
}

func TestCancelNotificationAndUnexpectedEOF(t *testing.T) {
	client, srvR, srvW, cleanup := newMockPipePair(t)
	defer cleanup()

	cancelErrCh := make(chan error, 1)
	go func() {
		cancelErrCh <- client.Cancel("sess-cancel")
	}()
	msg := readJSONLine(t, srvR)
	if err := <-cancelErrCh; err != nil {
		t.Fatalf("Cancel failed: %v", err)
	}
	if msg.Method != "session/cancel" || len(msg.ID) != 0 {
		t.Fatalf("expected notification without id, got method=%s id=%s", msg.Method, string(msg.ID))
	}

	// Simulate unexpected server crash by closing server->client writer while a request is pending.
	errCh := make(chan error, 1)
	go func() {
		_, err := client.Prompt(context.Background(), "sess-cancel", "hello")
		errCh <- err
	}()

	_ = readJSONLine(t, srvR) // drain prompt request
	_ = srvW.Close()

	select {
	case err := <-errCh:
		if err == nil {
			t.Fatalf("expected error on EOF")
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for pending request failure")
	}

	select {
	case ev := <-client.Events():
		if _, ok := ev.(ClosedEvent); !ok {
			t.Fatalf("expected ClosedEvent, got %T", ev)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for ClosedEvent")
	}
}
