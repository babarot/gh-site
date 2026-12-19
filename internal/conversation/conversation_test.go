package conversation

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/babarot/gh-site/internal/agent"
	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/mcpserver"
	"github.com/babarot/gh-site/internal/state"
	"github.com/babarot/gh-site/internal/workspace"
)

// fake is a CLI that answers from a script, and keeps what it was asked.
type fake struct {
	mu    sync.Mutex
	reqs  []agent.Request
	known map[string]bool
	// block, when set, holds a turn until it is closed or the turn is
	// stopped.
	block chan struct{}
	// events, when set, are what a turn says after its session.
	events []agent.Event
}

func (f *fake) ID() string   { return "claude" }
func (f *fake) Name() string { return "Claude Code" }
func (f *fake) Close() error { return nil }

func (f *fake) Levels() []string { return agent.Levels }

func (f *fake) Turn(ctx context.Context, req agent.Request, emit func(agent.Event)) (string, error) {
	f.mu.Lock()
	f.reqs = append(f.reqs, req)
	if req.Session != "" && !f.known[req.Session] {
		f.mu.Unlock()
		return "", agent.ErrNoSession
	}
	s := req.Session
	if s == "" {
		s = "s-" + string(rune('0'+len(f.reqs)))
		f.known[s] = true
	}
	block, events := f.block, f.events
	f.mu.Unlock()
	emit(agent.Event{Kind: agent.Session, Session: s})
	if events != nil {
		for _, e := range events {
			emit(e)
		}
		return s, nil
	}
	emit(agent.Event{Kind: agent.Text, Text: "Looking"})
	emit(agent.Event{Kind: agent.Text, Text: " it up."})
	emit(agent.Event{Kind: agent.ToolUse, Tool: agent.Tool{ID: "t1", Name: "get_item", Input: json.RawMessage(`{"repo":"octo-org/tool","number":2}`)}})
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return s, ctx.Err()
		}
	}
	emit(agent.Event{Kind: agent.ToolResult, Tool: agent.Tool{ID: "t1", Result: `{"title":"Add a timeout"}`}})
	emit(agent.Event{Kind: agent.Text, Text: "**#2** is green."})
	return s, nil
}

type tokens struct {
	mu     sync.Mutex
	open   []string
	closed []string
}

func (t *tokens) Open(c string) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.open = append(t.open, c)
	return "tok-" + c, nil
}

func (t *tokens) Close(c string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.closed = append(t.closed, c)
}

type pub struct{}

func (pub) Publish(string, string) {}

func newTest(t *testing.T) (*Manager, *fake, *tokens, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := state.Open(filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	home := filepath.Join(dir, "home")
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude", "CLAUDE.md"), []byte("Answer in Japanese."), 0o600); err != nil {
		t.Fatal(err)
	}
	f, tk := &fake{known: map[string]bool{}}, &tokens{}
	m := New(Options{Agents: []agent.Agent{f}, Store: st, Tokens: tk, Pub: pub{}, Log: logging.Discard(),
		Work: &workspace.Workspace{Dir: filepath.Join(dir, "workspaces"), Home: home, Clones: []string{filepath.Join(dir, "src")}, Host: "github.com", Log: logging.Discard()},
		MCP:  agent.Command{Path: "/bin/gh-site", Args: []string{"mcp", "--port", "7744"}}, Dir: filepath.Join(dir, "conversations")})
	t.Cleanup(m.Close)
	return m, f, tk, dir
}

func wait(t *testing.T, m *Manager, id string) Conversation {
	t.Helper()
	m.Wait()
	c, err := m.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestATurn(t *testing.T) {
	m, f, tk, dir := newTest(t)
	c, err := m.Start("claude", "octo-org/tool", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Send(c.ID, "Is #2 safe to merge?", []string{"octo-org/tool#2"}, "The user is looking at octo-org/tool#2.\n\n"); err != nil {
		t.Fatal(err)
	}
	got := wait(t, m, c.ID)
	if got.Title != "Is #2 safe to merge?" || got.Session != "s-1" || len(got.Turns) != 1 {
		t.Fatalf("%+v", got)
	}
	turn := got.Turns[0]
	if turn.State != Done || len(turn.Parts) != 3 || turn.Parts[0].Text != "Looking it up." || turn.Parts[1].Tool != "get_item" || !turn.Parts[1].Done ||
		!strings.Contains(turn.Parts[2].HTML, "<strong>#2</strong>") || !slices.Equal(turn.Context, []string{"octo-org/tool#2"}) {
		t.Errorf("turn %+v", turn)
	}
	req := f.reqs[0]
	if req.Prompt != "The user is looking at octo-org/tool#2.\n\nIs #2 safe to merge?" || !slices.Equal(req.Tools, Tools) {
		t.Errorf("asked %+v", req)
	}
	if want := filepath.Join(dir, "workspaces", "claude", "octo-org", "tool"); req.Dir != want {
		t.Errorf("dir %s", req.Dir)
	}
	if !strings.Contains(req.Instructions, "# The user's own instructions, from ~/.claude/CLAUDE.md\n\nAnswer in Japanese.") || !strings.Contains(req.Instructions, "repo:octo-org/tool") {
		t.Errorf("instructions %s", req.Instructions)
	}
	// the CLI gets the token file's path, never the token
	tf := req.MCP.Args[len(req.MCP.Args)-1]
	if !slices.Equal(req.MCP.Args[:3], []string{"mcp", "--port", "7744"}) || req.MCP.Args[3] != "--token-file" || strings.Contains(strings.Join(req.MCP.Args, " "), "tok-") {
		t.Errorf("mcp %v", req.MCP.Args)
	}
	if st, err := os.Stat(tf); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("token file %v %v", st, err)
	}
	if b, _ := os.ReadFile(tf); string(b) != "tok-"+c.ID+"\n" {
		t.Errorf("token %q", b)
	}

	// the next turn goes on in the session, with the same token
	if _, err := m.Send(c.ID, "And #3?", nil, ""); err != nil {
		t.Fatal(err)
	}
	got = wait(t, m, c.ID)
	if len(got.Turns) != 2 || f.reqs[1].Session != "s-1" || len(tk.open) != 1 || got.Title != "Is #2 safe to merge?" {
		t.Errorf("second turn: %+v, asked %+v, tokens %v", got.Turns, f.reqs[1], tk.open)
	}

	if err := m.Delete(c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Get(c.ID); !errors.Is(err, ErrNotFound) || !slices.Equal(tk.closed, []string{c.ID}) {
		t.Errorf("deleted: %v, closed %v", err, tk.closed)
	}
	if _, err := os.Stat(tf); !os.IsNotExist(err) {
		t.Errorf("the token file is left: %v", err)
	}
}

// When the CLI has lost the session, the turn starts a new one and says so.
func TestALostSession(t *testing.T) {
	m, f, _, _ := newTest(t)
	c, _ := m.Start("claude", "", "")
	if _, err := m.Send(c.ID, "Hi", nil, ""); err != nil {
		t.Fatal(err)
	}
	wait(t, m, c.ID)
	f.mu.Lock()
	f.known = map[string]bool{}
	f.mu.Unlock()
	if _, err := m.Send(c.ID, "Again", nil, ""); err != nil {
		t.Fatal(err)
	}
	got := wait(t, m, c.ID)
	turn := got.Turns[1]
	if turn.State != Done || len(turn.Notes) != 1 || !strings.Contains(turn.Notes[0], "starts a new one") || got.Session != "s-3" {
		t.Errorf("%+v %+v", got.Conversation, turn)
	}
}

// A page watching a turn gets it as it is, then its changes; a second
// prompt is refused while the first runs; a stopped turn says so.
func TestWatchAndStop(t *testing.T) {
	m, f, _, _ := newTest(t)
	f.block = make(chan struct{})
	c, _ := m.Start("claude", "", "")
	if _, err := m.Send(c.ID, "Hi", nil, ""); err != nil {
		t.Fatal(err)
	}
	var snap Turn
	var ch <-chan Delta
	var stop func()
	for range 100 {
		var ok bool
		if snap, ch, stop, ok = m.Watch(c.ID); ok && len(snap.Parts) == 2 {
			break
		}
		stop()
		time.Sleep(10 * time.Millisecond)
	}
	defer stop()
	if snap.State != Running || snap.Parts[1].Tool != "get_item" {
		t.Fatalf("snapshot %+v", snap)
	}
	if _, err := m.Send(c.ID, "Hurry", nil, ""); !errors.Is(err, ErrBusy) {
		t.Errorf("a second prompt: %v", err)
	}
	if g, _ := m.Get(c.ID); len(g.Turns) != 1 || g.Turns[0].State != Running {
		t.Errorf("while running: %+v", g.Turns)
	}
	m.Stop(c.ID)
	var last Delta
	for d := range ch {
		last = d
	}
	if last.Type != "turn" || last.Turn.State != Stopped {
		t.Errorf("last %+v", last)
	}
	if g := wait(t, m, c.ID); g.Turns[0].State != Stopped {
		t.Errorf("kept %+v", g.Turns[0])
	}

}

// A conversation deleted while it answers stays deleted: the turn ending
// keeps nothing of it.
func TestDeleteWhileAnswering(t *testing.T) {
	m, f, _, _ := newTest(t)
	f.block = make(chan struct{})
	c, _ := m.Start("claude", "", "")
	if _, err := m.Send(c.ID, "Hi", nil, ""); err != nil {
		t.Fatal(err)
	}
	for range 100 {
		if _, _, stop, ok := m.Watch(c.ID); ok {
			stop()
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := m.Delete(c.ID); err != nil {
		t.Fatal(err)
	}
	m.Wait()
	if _, err := m.Get(c.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("it came back: %v", err)
	}
	if cs, _ := m.List(10); len(cs) != 0 {
		t.Errorf("listed %+v", cs)
	}
	if _, err := m.Send(c.ID, "Again", nil, ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("a prompt to it: %v", err)
	}
}

// What the user did with a proposal is kept with the part that made it.
func TestDecide(t *testing.T) {
	m, f, _, _ := newTest(t)
	f.events = []agent.Event{
		{Kind: agent.ToolUse, Tool: agent.Tool{ID: "t1", Name: "propose_actions", Input: json.RawMessage(`{}`)}},
		{Kind: agent.ToolResult, Tool: agent.Tool{ID: "t1", Result: `{"id":"p-1"}`}},
		{Kind: agent.ToolUse, Tool: agent.Tool{ID: "t2", Name: "get_item", Input: json.RawMessage(`{}`)}},
		{Kind: agent.ToolResult, Tool: agent.Tool{ID: "t2", Result: `{}`}},
	}
	c, _ := m.Start("claude", "", "")
	if _, err := m.Send(c.ID, "Merge what is ready", nil, ""); err != nil {
		t.Fatal(err)
	}
	m.Wait()
	if err := m.Decide(c.ID, "t1", "mk1-2"); err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"t2", "t9"} {
		if err := m.Decide(c.ID, tool, ""); !errors.Is(err, ErrNoProposal) {
			t.Errorf("%s: %v", tool, err)
		}
	}
	got, _ := m.Get(c.ID)
	if p := got.Turns[0].Parts[0]; p.Job != "mk1-2" || p.Dismissed {
		t.Errorf("%+v", p)
	}
	if err := m.Decide(c.ID, "t1", ""); err != nil {
		t.Fatal(err)
	}
	got, _ = m.Get(c.ID)
	if p := got.Turns[0].Parts[0]; !p.Dismissed {
		t.Errorf("not dismissed: %+v", p)
	}
}

func TestInstructions(t *testing.T) {
	got := Instructions("octo-org/tool", agent.Restricted, workspace.Found{Repo: []workspace.Part{{Name: "CLAUDE.md", Text: "Use make test.\n"}}})
	if !strings.HasPrefix(got, guides[agent.Restricted]) || !strings.Contains(got, "# Instructions from the repository octo-org/tool, from its CLAUDE.md") || !strings.HasSuffix(got, "Use make test.") {
		t.Errorf("%s", got)
	}
	if got := Instructions("", agent.Restricted, workspace.Found{}); got != guides[agent.Restricted] {
		t.Errorf("about everything: %s", got)
	}
}

// The tools a conversation may call are gh-site's, but for the one that
// answers a CLI's question whether a tool may be used.
func TestToolsAreGhSites(t *testing.T) {
	defs, err := mcpserver.Definitions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, d := range defs {
		if d.Name != "approve_tool_use" {
			names = append(names, d.Name)
		}
	}
	slices.Sort(names)
	want := slices.Sorted(slices.Values(Tools))
	if !slices.Equal(names, want) {
		t.Errorf("gh-site's %v, a conversation's %v", names, want)
	}
}

// makeClone makes a clone of repo under dir's src, as ghq would.
func makeClone(t *testing.T, dir, repo string) string {
	t.Helper()
	c := filepath.Join(dir, "src", "github.com", repo)
	if err := os.MkdirAll(filepath.Join(c, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := "[remote \"origin\"]\n\turl = https://github.com/" + repo + ".git\n"
	if err := os.WriteFile(filepath.Join(c, ".git", "config"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := filepath.EvalSymlinks(c)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// A level past restricted is only for a repository the user trusts with
// it, and has a clone of; it is asked again at each turn.
func TestLevels(t *testing.T) {
	m, f, _, dir := newTest(t)
	for _, c := range []struct{ repo, level string }{{"", agent.Read}, {"octo-org/tool", agent.Read}, {"octo-org/tool", "root"}} {
		if _, err := m.Start("claude", c.repo, c.level); !errors.Is(err, ErrLevel) {
			t.Errorf("%+v: %v", c, err)
		}
	}
	if err := m.Trust("octo-org/tool", agent.Read); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Start("claude", "octo-org/tool", agent.Read); !errors.Is(err, ErrLevel) {
		t.Errorf("with no clone: %v", err)
	}
	dirOf := makeClone(t, dir, "octo-org/tool")
	if _, err := m.Start("claude", "octo-org/tool", agent.Terminal); !errors.Is(err, ErrLevel) {
		t.Errorf("wider than trusted: %v", err)
	}
	if lv, cl, _ := m.Levels("octo-org/tool"); lv != agent.Read || !cl {
		t.Errorf("levels %q %v", lv, cl)
	}
	c, err := m.Start("claude", "octo-org/tool", agent.Read)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Send(c.ID, "Hi", nil, ""); err != nil {
		t.Fatal(err)
	}
	m.Wait()
	f.mu.Lock()
	req := f.reqs[len(f.reqs)-1]
	f.mu.Unlock()
	if req.Level != agent.Read || req.Dir != dirOf {
		t.Errorf("ran %q in %s", req.Level, req.Dir)
	}
	if req.Temp != filepath.Join(dir, "conversations", c.ID, "tmp") {
		t.Errorf("temp %s", req.Temp)
	}
	// trust taken back: the conversation no longer runs
	if err := m.Trust("octo-org/tool", agent.Restricted); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Send(c.ID, "Again", nil, ""); err != nil {
		t.Fatal(err)
	}
	got := wait(t, m, c.ID)
	if last := got.Turns[len(got.Turns)-1]; last.State != Failed || !strings.Contains(last.Error, "not trusted") {
		t.Errorf("%+v", last)
	}
}

// At terminal, a tool use the CLI asks about waits for the user's answer
// on the page; none in time is a no.
func TestApprove(t *testing.T) {
	m, f, _, dir := newTest(t)
	makeClone(t, dir, "octo-org/tool")
	_ = m.Trust("octo-org/tool", agent.Terminal)
	c, err := m.Start("claude", "octo-org/tool", agent.Terminal)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := m.Start("claude", "octo-org/tool", agent.Restricted)
	f.block = make(chan struct{})
	if _, err := m.Send(c.ID, "Run the tests", nil, ""); err != nil {
		t.Fatal(err)
	}
	for range 200 {
		if _, _, stop, ok := m.Watch(c.ID); ok {
			stop()
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if ok, _, _ := m.Approve(context.Background(), r.ID, "Bash", nil); ok {
		t.Error("a restricted conversation approved a tool")
	}
	type result struct {
		ok  bool
		why string
	}
	res := make(chan result, 1)
	go func() {
		ok, why, _ := m.Approve(context.Background(), c.ID, "Bash", map[string]any{"command": "make test"})
		res <- result{ok, why}
	}()
	var key string
	for range 200 {
		got, _ := m.Get(c.ID)
		for _, p := range got.Turns[len(got.Turns)-1].Parts {
			if p.Kind == "approval" && p.Approval == Asking {
				key = p.ToolID
				if string(p.Input) != `{"command":"make test"}` || p.Tool != "Bash" {
					t.Errorf("shown %+v", p)
				}
			}
		}
		if key != "" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := m.Answer(r.ID, key, true); !errors.Is(err, ErrNoAsk) {
		t.Errorf("answered from another conversation: %v", err)
	}
	if err := m.Answer(c.ID, key, true); err != nil {
		t.Fatal(err)
	}
	if got := <-res; !got.ok {
		t.Errorf("not allowed: %+v", got)
	}
	if err := m.Answer(c.ID, key, false); !errors.Is(err, ErrNoAsk) {
		t.Errorf("answered twice: %v", err)
	}
	m.o.Ask = 20 * time.Millisecond
	if ok, why, _ := m.Approve(context.Background(), c.ID, "Write", map[string]any{"file_path": "/tmp/x"}); ok || !strings.Contains(why, "did not answer") {
		t.Errorf("no answer: %v %q", ok, why)
	}
	close(f.block)
	got := wait(t, m, c.ID)
	var states []string
	for _, p := range got.Turns[0].Parts {
		if p.Kind == "approval" {
			states = append(states, p.Approval)
		}
	}
	if strings.Join(states, ",") != "allowed,timedOut" {
		t.Errorf("approvals %q", states)
	}
}
