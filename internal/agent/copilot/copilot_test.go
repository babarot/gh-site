package copilot

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/babarot/gh-site/internal/agent"
	"github.com/babarot/gh-site/internal/logging"
)

// The test binary stands in for copilot --acp when FAKE_ACP is set.
func TestMain(m *testing.M) {
	if os.Getenv("FAKE_ACP") == "1" {
		fakeACP()
		return
	}
	os.Exit(m.Run())
}

type msg struct {
	ID     *int            `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
}

// fakeACP answers as Copilot CLI does: one session, s-1; a prompt calls
// gh-site's viewer and then asks to run a shell, and says what it was let
// do.
func fakeACP() {
	in := bufio.NewScanner(os.Stdin)
	out := json.NewEncoder(os.Stdout)
	update := func(sid string, u map[string]any) {
		_ = out.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": sid, "update": u}})
	}
	ask := func(id int, title, kind string) string {
		_ = out.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "method": "session/request_permission", "params": map[string]any{
			"toolCall": map[string]any{"title": title, "kind": kind},
			"options":  []map[string]any{{"optionId": "a1", "kind": "allow_once"}, {"optionId": "a2", "kind": "allow_always"}, {"optionId": "r1", "kind": "reject_once"}},
		}})
		for in.Scan() {
			var m struct {
				ID     int `json:"id"`
				Result struct {
					Outcome struct {
						OptionID string `json:"optionId"`
					} `json:"outcome"`
				} `json:"result"`
			}
			if json.Unmarshal(in.Bytes(), &m) == nil && m.ID == id {
				return m.Result.Outcome.OptionID
			}
		}
		return ""
	}
	env := strings.Contains(strings.Join(os.Environ(), "\n"), "secret-token")
	for in.Scan() {
		var m msg
		if json.Unmarshal(in.Bytes(), &m) != nil || m.ID == nil {
			continue
		}
		reply := func(r any) { _ = out.Encode(map[string]any{"jsonrpc": "2.0", "id": *m.ID, "result": r}) }
		switch m.Method {
		case "initialize":
			reply(map[string]any{"protocolVersion": 1})
		case "session/new":
			var p struct {
				Cwd string `json:"cwd"`
			}
			_ = json.Unmarshal(m.Params, &p)
			b, _ := os.ReadFile(filepath.Join(p.Cwd, "AGENTS.md"))
			if string(b) != "Be brief." {
				reply(nil)
				continue
			}
			reply(map[string]any{"sessionId": "s-1"})
		case "session/load":
			_ = out.Encode(map[string]any{"jsonrpc": "2.0", "id": *m.ID, "error": map[string]any{"code": -32002, "message": "Resource not found"}})
		case "session/prompt":
			if os.Getenv("FAKE_HANG") == "1" {
				// neither answers nor stops when asked
				continue
			}
			update("s-1", map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t1", "title": "gh-site-viewer", "status": "pending", "rawInput": map[string]any{}})
			viewer := ask(900, "viewer", "other")
			update("s-1", map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "t1", "status": "completed",
				"content": []map[string]any{{"type": "content", "content": map[string]any{"type": "text", "text": `{"login":"octocat"}`}}}})
			shell := ask(901, "bash", "execute")
			update("s-1", map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": fmt.Sprintf("viewer:%s shell:%s token:%v", viewer, shell, env)}})
			reply(map[string]any{"stopReason": "end_turn"})
		}
	}
}

func newAgent(t *testing.T) *Agent {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_ACP", "1")
	t.Setenv("GITHUB_TOKEN", "secret-token")
	a := &Agent{Path: exe, Home: filepath.Join(t.TempDir(), "home"), Log: logging.Discard()}
	t.Cleanup(func() { _ = a.Close() })
	return a
}

func TestATurn(t *testing.T) {
	a := newAgent(t)
	req := agent.Request{Dir: t.TempDir(), Instructions: "Be brief.", Prompt: "Who am I?", Tools: []string{"viewer"}}
	var got []agent.Event
	s, err := a.Turn(context.Background(), req, func(e agent.Event) { got = append(got, e) })
	if err != nil || s != "s-1" {
		t.Fatalf("%q %v", s, err)
	}
	kinds := []agent.Kind{}
	for _, e := range got {
		kinds = append(kinds, e.Kind)
	}
	if !slices.Equal(kinds, []agent.Kind{agent.Session, agent.ToolUse, agent.ToolResult, agent.Text}) || got[1].Tool.Name != "viewer" || got[2].Tool.Result != `{"login":"octocat"}` {
		t.Fatalf("events %+v", got)
	}
	// gh-site's tool is let run; a shell, which it does not offer, is not;
	// the process has no token
	if got[3].Text != "viewer:a1 shell:r1 token:false" {
		t.Errorf("said %q", got[3].Text)
	}

	// the session is in the process: the next turn goes on in it
	req.Session = s
	got = nil
	if _, err := a.Turn(context.Background(), req, func(e agent.Event) { got = append(got, e) }); err != nil || len(got) != 4 {
		t.Errorf("again: %v %+v", err, got)
	}
}

func TestASessionGone(t *testing.T) {
	a := newAgent(t)
	_, err := a.Turn(context.Background(), agent.Request{Dir: t.TempDir(), Session: "gone", Prompt: "hi", Tools: []string{"viewer"}}, func(agent.Event) {})
	if !errors.Is(err, agent.ErrNoSession) {
		t.Errorf("%v", err)
	}
}

// A copilot that does not stop when asked is stopped, and the next turn
// starts another.
func TestAHangingCopilot(t *testing.T) {
	a := newAgent(t)
	t.Setenv("FAKE_HANG", "1")
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	req := agent.Request{Dir: t.TempDir(), Instructions: "Be brief.", Prompt: "hi", Tools: []string{"viewer"}}
	start := time.Now()
	if _, err := a.Turn(ctx, req, func(agent.Event) {}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("%v", err)
	}
	if d := time.Since(start); d > 8*time.Second {
		t.Errorf("it took %s", d)
	}
	a.mu.Lock()
	gone := a.p == nil
	a.mu.Unlock()
	if !gone {
		t.Error("the copilot that hung is kept")
	}
	t.Setenv("FAKE_HANG", "0")
	if _, err := a.Turn(context.Background(), req, func(agent.Event) {}); err != nil {
		t.Errorf("the next turn: %v", err)
	}
}

func TestArgs(t *testing.T) {
	got := strings.Join(Args([]string{"viewer", "get_item"}), " ")
	if got != "--acp --disable-builtin-mcps --available-tools=gh-site/viewer,gh-site/get_item --no-ask-user --no-auto-update" {
		t.Errorf("%s", got)
	}
}
