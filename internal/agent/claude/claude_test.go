package claude

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/babarot/gh-site/internal/agent"
)

// script writes a stand-in for claude that answers with out, after
// writing its arguments, stdin, environment and working directory to
// files next to it.
func script(t *testing.T, out string, code int) (string, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "out.jsonl"), []byte(out), 0o600); err != nil {
		t.Fatal(err)
	}
	sh := "#!/bin/sh\nd=$(dirname \"$0\")\nprintf '%s\\n' \"$@\" > \"$d/args\"\ncat > \"$d/stdin\"\nenv > \"$d/env\"\npwd > \"$d/pwd\"\ncat \"$d/out.jsonl\"\nexit " + string(rune('0'+code)) + "\n"
	p := filepath.Join(dir, "claude")
	if err := os.WriteFile(p, []byte(sh), 0o700); err != nil {
		t.Fatal(err)
	}
	return p, dir
}

const stream = `{"type":"system","subtype":"init","session_id":"s-1","tools":[]}
{"type":"stream_event","session_id":"s-1","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"Look"}}}
{"type":"stream_event","session_id":"s-1","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"ing."}}}
{"type":"assistant","session_id":"s-1","message":{"content":[{"type":"text","text":"Looking."},{"type":"tool_use","id":"t1","name":"mcp__gh-site__get_item","input":{"repo":"octo-org/tool","number":2}}]}}
{"type":"user","session_id":"s-1","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":[{"type":"text","text":"{\"title\":\"Add a timeout\"}"}]}]}}
not json
{"type":"result","subtype":"success","is_error":false,"result":"Looking.","session_id":"s-1"}
`

func TestATurn(t *testing.T) {
	t.Setenv("GH_TOKEN", "secret-token")
	path, dir := script(t, stream, 0)
	work := t.TempDir()
	var got []agent.Event
	s, err := (&Agent{Path: path}).Turn(context.Background(), agent.Request{
		Dir: work, Temp: "/state/c-1/tmp", Instructions: "Be brief.", Prompt: "-Is #2 safe?", Session: "s-0",
		MCP: agent.Command{Path: "/bin/gh-site", Args: []string{"mcp", "--token-file", "/x/token"}}, Tools: []string{"viewer", "get_item"},
	}, func(e agent.Event) { got = append(got, e) })
	if err != nil || s != "s-1" {
		t.Fatalf("%q %v", s, err)
	}
	kinds := []agent.Kind{}
	for _, e := range got {
		kinds = append(kinds, e.Kind)
	}
	if !slices.Equal(kinds, []agent.Kind{agent.Session, agent.Text, agent.Text, agent.ToolUse, agent.ToolResult}) ||
		got[3].Tool.Name != "get_item" || got[4].Tool.Result != `{"title":"Add a timeout"}` {
		t.Errorf("events %+v", got)
	}
	read := func(name string) string { b, _ := os.ReadFile(filepath.Join(dir, name)); return string(b) }
	args := strings.Split(strings.TrimSpace(read("args")), "\n")
	for _, want := range []string{"--setting-sources=", "--tools=", "--strict-mcp-config", "dontAsk", "mcp__gh-site__viewer,mcp__gh-site__get_item", "--disable-slash-commands", "Be brief.", "s-0"} {
		if !slices.Contains(args, want) {
			t.Errorf("no %q in %q", want, args)
		}
	}
	// the prompt goes on stdin, so one starting with - is no flag
	if read("stdin") != "-Is #2 safe?" || slices.Contains(args, "-Is #2 safe?") {
		t.Errorf("stdin %q", read("stdin"))
	}
	if !strings.Contains(read("env"), "CLAUDE_CODE_TMPDIR=/state/c-1/tmp\n") {
		t.Error("claude was not given its own temporary directory")
	}
	if strings.Contains(read("env"), "secret-token") {
		t.Error("claude was given the token")
	}
	if got, _ := filepath.EvalSymlinks(strings.TrimSpace(read("pwd"))); got != mustEval(t, work) {
		t.Errorf("ran in %s", got)
	}
}

func mustEval(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestASessionGone(t *testing.T) {
	path, _ := script(t, `{"type":"result","subtype":"error_during_execution","is_error":true,"errors":["No conversation found"],"startup_failure_reason":"resume_target_not_found"}`+"\n", 1)
	_, err := (&Agent{Path: path}).Turn(context.Background(), agent.Request{Dir: t.TempDir(), Session: "gone", Prompt: "hi"}, func(agent.Event) {})
	if !errors.Is(err, agent.ErrNoSession) {
		t.Errorf("%v", err)
	}
}

func TestAFailure(t *testing.T) {
	path, _ := script(t, `{"type":"result","subtype":"error_max_turns","is_error":true,"result":"too many turns"}`+"\n", 1)
	_, err := (&Agent{Path: path}).Turn(context.Background(), agent.Request{Dir: t.TempDir(), Prompt: "hi"}, func(agent.Event) {})
	if err == nil || !strings.Contains(err.Error(), "too many turns") {
		t.Errorf("%v", err)
	}
	path, _ = script(t, "", 2)
	if _, err := (&Agent{Path: path}).Turn(context.Background(), agent.Request{Dir: t.TempDir(), Prompt: "hi"}, func(agent.Event) {}); err == nil || !strings.Contains(err.Error(), "no answer") {
		t.Errorf("with no output: %v", err)
	}
}

func TestLevels(t *testing.T) {
	req := agent.Request{Dir: "/src/github.com/octo-org/tool", MCP: agent.Command{Path: "/bin/gh-site"}, Tools: []string{"viewer"}}
	has := func(args []string, want ...string) bool {
		for _, w := range want {
			if !slices.Contains(args, w) {
				return false
			}
		}
		return true
	}
	req.Level = agent.Read
	args, err := Args(req)
	if err != nil || !has(args, "--restricted", "--setting-sources=", "--tools=Read,Grep,Glob", "--strict-mcp-config", "dontAsk",
		"mcp__gh-site__viewer,Read(//src/github.com/octo-org/tool/**)") {
		t.Errorf("read: %q %v", args, err)
	}
	req.Level = agent.Terminal
	args, _ = Args(req)
	if !has(args, "manual", "--permission-prompt-tool", "mcp__gh-site__approve_tool_use", "mcp__gh-site__viewer") ||
		has(args, "--setting-sources=") || has(args, "--strict-mcp-config") || has(args, "dontAsk") || has(args, "--tools=") {
		t.Errorf("terminal: %q", args)
	}
	req.Level, req.Dir = agent.Read, "relative"
	if _, err := Args(req); err == nil {
		t.Error("read with no clone")
	}
	req.Level = "root"
	if _, err := Args(req); err == nil {
		t.Error("no such level")
	}
}
