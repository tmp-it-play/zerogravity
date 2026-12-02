package acp

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestNormalizeACPCwd(t *testing.T) {
	native := `C:\Users\a0108\OneDrive\문서\GitHub\zerogravity`
	fromAgy := "/C:/Users/a0108/OneDrive/%EB%AC%B8%EC%84%9C/GitHub/zerogravity/"
	if NormalizeACPCwd(native) != NormalizeACPCwd(fromAgy) {
		t.Fatalf("paths should match: %q vs %q", NormalizeACPCwd(native), NormalizeACPCwd(fromAgy))
	}
	if got := NormalizeACPCwd(fromAgy); got != "c:/users/a0108/onedrive/문서/github/zerogravity" {
		t.Fatalf("unexpected normalized path %q", got)
	}
	if NormalizeACPCwd("/home/u/proj") != "/home/u/proj" || NormalizeACPCwd("/") != "/" {
		t.Fatalf("posix paths must keep their leading slash")
	}
}

func TestListResumeAndSystemPromptAppend(t *testing.T) {
	client, srvR, srvW, cleanup := newMockPipePair(t)
	defer cleanup()

	type seen struct {
		method string
		params json.RawMessage
	}
	got := make(chan seen, 4)
	go func() {
		for i := 0; i < 4; i++ {
			req := readJSONLine(t, srvR)
			got <- seen{req.Method, req.Params}
			var result any
			switch req.Method {
			case "session/list":
				result = map[string]any{"sessions": []map[string]any{
					{"sessionId": "s-1", "cwd": "/C:/w/%EB%AC%B8%EC%84%9C", "title": "first", "updatedAt": "2026-12-01T13:57:27Z"},
				}}
			case "session/resume":
				result = map[string]any{"models": map[string]any{"currentModelId": "gemini-4-neon-high"}}
			default:
				result = map[string]any{"sessionId": "s-new"}
			}
			writeJSONLine(t, srvW, map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(req.ID), "result": result})
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	sessions, err := client.ListSessions(ctx, `C:\w\문서`)
	if err != nil || len(sessions) != 1 || sessions[0].Title != "first" {
		t.Fatalf("ListSessions = %+v, %v", sessions, err)
	}
	if NormalizeACPCwd(sessions[0].Cwd) != NormalizeACPCwd(`C:\w\문서`) {
		t.Fatalf("listed cwd should normalize to the workspace")
	}
	if p := (<-got); p.method != "session/list" || string(p.params) != `{"cwd":"C:\\w\\문서"}` {
		t.Fatalf("unexpected list request %s %s", p.method, p.params)
	}

	res, err := client.ResumeSession(ctx, "s-1", `C:\w`)
	if err != nil || res.SessionID != "s-1" || res.Models.CurrentModelID != "gemini-4-neon-high" {
		t.Fatalf("ResumeSession = %+v, %v", res, err)
	}
	if p := (<-got); p.method != "session/resume" || string(p.params) != `{"sessionId":"s-1","cwd":"C:\\w","mcpServers":[]}` {
		t.Fatalf("unexpected resume request %s %s", p.method, p.params)
	}

	if _, err := client.NewSessionWithOptions(ctx, NewSessionOptions{Cwd: "/w", SystemPromptAppend: "be brief"}); err != nil {
		t.Fatal(err)
	}
	if p := (<-got); string(p.params) != `{"cwd":"/w","mcpServers":[],"_meta":{"antigravity":{"systemPrompt":{"append":"be brief"}}}}` {
		t.Fatalf("unexpected session/new params %s", p.params)
	}

	if _, err := client.NewSession(ctx, "/w"); err != nil {
		t.Fatal(err)
	}
	if p := (<-got); string(p.params) != `{"cwd":"/w","mcpServers":[]}` {
		t.Fatalf("plain session/new must not send _meta: %s", p.params)
	}
}
