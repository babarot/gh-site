package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/babarot/gh-site/internal/conversation"
	"github.com/babarot/gh-site/internal/state"
)

type fakeConversations struct {
	sent     []string
	decided  []string
	answered []string
	trust    map[string]string
	started  []string
	about    []string
	live     chan conversation.Delta
}

var at = time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)

func (f *fakeConversations) Agents() []conversation.Agent {
	return []conversation.Agent{{ID: "claude", Name: "Claude Code", Levels: []string{"restricted", "read", "terminal"}}}
}

func (f *fakeConversations) Start(agent, repo, level string) (conversation.Conversation, error) {
	f.started = append(f.started, agent+" "+repo+" "+level)
	if level == "terminal" && f.trust[repo] != "terminal" {
		return conversation.Conversation{}, fmt.Errorf("%w: %s is not trusted with terminal", conversation.ErrLevel, repo)
	}
	return conversation.Conversation{Conversation: state.Conversation{ID: "c-1", Agent: agent, Repo: repo, Title: "New conversation", Created: at, Updated: at}}, nil
}

func (f *fakeConversations) List(int) ([]state.Conversation, error) {
	return []state.Conversation{{ID: "c-1", Agent: "claude", Title: "Is #2 safe?", Created: at, Updated: at}}, nil
}

func (f *fakeConversations) Get(id string) (conversation.Conversation, error) {
	if id != "c-1" {
		return conversation.Conversation{}, conversation.ErrNotFound
	}
	c, _ := f.Start("claude", "", "")
	c.Turns = []conversation.Turn{{Prompt: "Is #2 safe?", State: conversation.Done, Started: at, Ended: at,
		Parts: []conversation.Part{{Kind: "tool", Tool: "get_item", Input: json.RawMessage(`{"number":2}`), Done: true},
			{Kind: "tool", ToolID: "t1", Tool: "propose_actions", Done: true, Job: "mk1-2",
				Result: `{"id":"p-1","items":1,"note":"Shown","proposal":{"op":"merge","items":[{"repo":"octo-org/tool","number":5,"id":"PR_5","pr":true,"title":"Bump","head_ref_oid":"0123456789abcdef0123456789abcdef01234567"}]}}`}}}}
	return c, nil
}

func (f *fakeConversations) Decide(id, tool, job string) error {
	if tool != "t1" {
		return conversation.ErrNoProposal
	}
	f.decided = append(f.decided, id+" "+tool+" "+job)
	return nil
}

func (f *fakeConversations) Delete(string) error { return nil }

func (f *fakeConversations) Levels(repo string) (string, bool, error) {
	return f.trust[repo], true, nil
}

func (f *fakeConversations) Trusted() ([]state.Trust, error) {
	out := []state.Trust{}
	for r, l := range f.trust {
		out = append(out, state.Trust{Repo: r, Level: l, Created: at})
	}
	return out, nil
}

func (f *fakeConversations) Trust(repo, level string) error {
	if f.trust == nil {
		f.trust = map[string]string{}
	}
	if level == "" {
		delete(f.trust, repo)
	} else {
		f.trust[repo] = level
	}
	return nil
}

func (f *fakeConversations) Answer(id, key string, allow bool) error {
	if key != "k1" {
		return conversation.ErrNoAsk
	}
	f.answered = append(f.answered, fmt.Sprintf("%s %s %v", id, key, allow))
	return nil
}
func (f *fakeConversations) Stop(string) bool { return true }

func (f *fakeConversations) Send(id, prompt string, about []string, told string) (conversation.Turn, error) {
	if id != "c-1" {
		return conversation.Turn{}, conversation.ErrNotFound
	}
	f.sent = append(f.sent, told+prompt)
	f.about = about
	return conversation.Turn{Prompt: prompt, Context: about, State: conversation.Running, Started: at}, nil
}

func (f *fakeConversations) Watch(string) (conversation.Turn, <-chan conversation.Delta, func(), bool) {
	if f.live == nil {
		return conversation.Turn{}, nil, func() {}, false
	}
	return conversation.Turn{Prompt: "Is #2 safe?", State: conversation.Running, Started: at}, f.live, func() {}, true
}

func TestConversationAPI(t *testing.T) {
	s, _ := newRepoServer()
	f := &fakeConversations{}
	s.Conversations = f
	if w := s.do(t, req{target: "/api/agents", cookie: testToken}); !strings.Contains(w.Body.String(), `"id":"claude"`) {
		t.Errorf("agents %s", w.Body)
	}
	w := s.do(t, req{method: http.MethodPost, target: "/api/conversations", origin: origin, cookie: testToken, body: `{"repo":"octo-org/tool"}`})
	var c Conversation
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &c) != nil || c.ID != "c-1" || c.Agent != "claude" || c.Repo != "octo-org/tool" {
		t.Fatalf("start %d %s", w.Code, w.Body)
	}
	if w := s.do(t, req{method: http.MethodPost, target: "/api/conversations", origin: origin, cookie: testToken, body: `{"repo":"../etc"}`}); w.Code != http.StatusBadRequest {
		t.Errorf("a bad repository: %d", w.Code)
	}
	if w := s.do(t, req{target: "/api/conversations/c-1", cookie: testToken}); !strings.Contains(w.Body.String(), `"input":"{\"number\":2}"`) {
		t.Errorf("get %s", w.Body)
	}
	var got Conversation
	_ = json.Unmarshal(s.do(t, req{target: "/api/conversations/c-1", cookie: testToken}).Body.Bytes(), &got)
	if p := got.Turns[0].Parts[1].Proposal; p == nil || p.ID != "p-1" || p.Op != "merge" || p.Items[0].Head != "0123456789abcdef0123456789abcdef01234567" || got.Turns[0].Parts[1].Job != "mk1-2" {
		t.Errorf("proposal %+v", got.Turns[0].Parts[1])
	}
	if got.Turns[0].Parts[0].Proposal != nil {
		t.Error("get_item made a proposal")
	}
	if w := s.do(t, req{target: "/api/conversations/c-2", cookie: testToken}); w.Code != http.StatusNotFound {
		t.Errorf("none: %d", w.Code)
	}

	w = s.do(t, req{method: http.MethodPost, target: "/api/conversations/c-1/messages", origin: origin, cookie: testToken,
		body: `{"prompt":"Is it safe?","about":{"items":["octo-org/tool#2"],"repo":"octo-org/tool"}}`})
	if w.Code != http.StatusAccepted || len(f.sent) != 1 ||
		f.sent[0] != "The user is looking at the repository octo-org/tool.\nThe user is looking at octo-org/tool#2.\n\nIs it safe?" ||
		strings.Join(f.about, ",") != "octo-org/tool,octo-org/tool#2" {
		t.Errorf("send %d %q %q", w.Code, f.sent, f.about)
	}
	for _, bad := range []string{`{"prompt":" "}`, `{"prompt":"x","about":{"items":["octo-org/tool"]}}`, `{"prompt":"x","about":{"query":"a\nb"}}`} {
		if w := s.do(t, req{method: http.MethodPost, target: "/api/conversations/c-1/messages", origin: origin, cookie: testToken, body: bad}); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, w.Code)
		}
	}
	// no Origin: a page of another site
	if w := s.do(t, req{method: http.MethodPost, target: "/api/conversations/c-1/messages", cookie: testToken, body: `{"prompt":"x"}`}); w.Code != http.StatusForbidden {
		t.Errorf("with no origin: %d", w.Code)
	}

	for _, c := range []struct {
		body string
		want int
	}{{`{"job":"mk1-2"}`, 204}, {`{}`, 204}, {`{"job":"../x"}`, 400}} {
		body, want := c.body, c.want
		if w := s.do(t, req{method: http.MethodPost, target: "/api/conversations/c-1/proposals/t1", origin: origin, cookie: testToken, body: body}); w.Code != want {
			t.Errorf("decide %s: %d", body, w.Code)
		}
	}
	if w := s.do(t, req{method: http.MethodPost, target: "/api/conversations/c-1/proposals/t9", origin: origin, cookie: testToken, body: `{}`}); w.Code != 404 {
		t.Errorf("no proposal: %d", w.Code)
	}
	if strings.Join(f.decided, ",") != "c-1 t1 mk1-2,c-1 t1 " {
		t.Errorf("decided %q", f.decided)
	}
	if w := s.do(t, req{target: "/api/conversations/c-1/stream", cookie: testToken}); strings.TrimSpace(w.Body.String()) != `data: {"type":"idle","index":0}` {
		t.Errorf("idle %q", w.Body)
	}
	f.live = make(chan conversation.Delta, 3)
	f.live <- conversation.Delta{Type: "text", Index: 0, Text: "Yes"}
	f.live <- conversation.Delta{Type: "turn", Turn: &conversation.Turn{State: conversation.Done, Started: at}}
	close(f.live)
	w = s.do(t, req{target: "/api/conversations/c-1/stream", cookie: testToken})
	frames := strings.Split(strings.TrimSpace(w.Body.String()), "\n\n")
	if len(frames) != 3 || !strings.Contains(frames[0], `"state":"running"`) || !strings.Contains(frames[1], `"text":"Yes"`) || !strings.Contains(frames[2], `"state":"done"`) {
		t.Errorf("stream %q", frames)
	}
}

func TestTrustAndApprovals(t *testing.T) {
	s, _ := newRepoServer()
	f := &fakeConversations{}
	s.Conversations = f
	post := func(target, body string) int {
		return s.do(t, req{method: http.MethodPost, target: target, origin: origin, cookie: testToken, body: body}).Code
	}
	if c := post("/api/conversations", `{"repo":"octo-org/tool","level":"terminal"}`); c != http.StatusBadRequest {
		t.Errorf("an untrusted repository at terminal: %d", c)
	}
	if c := post("/api/trusted", `{"repo":"octo-org/tool","level":"terminal"}`); c != http.StatusNoContent {
		t.Fatalf("trust: %d", c)
	}
	if c := post("/api/trusted", `{"repo":"../x","level":"terminal"}`); c != http.StatusBadRequest {
		t.Errorf("a bad repository: %d", c)
	}
	if w := s.do(t, req{target: "/api/trusted/octo-org/tool", cookie: testToken}); !strings.Contains(w.Body.String(), `"trusted":"terminal","clone":true`) {
		t.Errorf("levels %s", w.Body)
	}
	if w := s.do(t, req{target: "/api/trusted", cookie: testToken}); !strings.Contains(w.Body.String(), `"repo":"octo-org/tool","level":"terminal"`) {
		t.Errorf("trusted %s", w.Body)
	}
	w := s.do(t, req{method: http.MethodPost, target: "/api/conversations", origin: origin, cookie: testToken, body: `{"repo":"octo-org/tool","level":"terminal"}`})
	if w.Code != 200 || f.started[len(f.started)-1] != "claude octo-org/tool terminal" {
		t.Errorf("start %d %q", w.Code, f.started)
	}
	if w := s.do(t, req{target: "/api/agents", cookie: testToken}); !strings.Contains(w.Body.String(), `"levels":["restricted","read","terminal"]`) {
		t.Errorf("agents %s", w.Body)
	}

	if c := post("/api/conversations/c-1/approvals/k1", `{"allow":true}`); c != http.StatusNoContent {
		t.Errorf("answer: %d", c)
	}
	if c := post("/api/conversations/c-1/approvals/k2", `{"allow":true}`); c != http.StatusNotFound {
		t.Errorf("none waiting: %d", c)
	}
	// an AI's CLI has only its MCP token: it cannot answer what it asks,
	// with the token as a bearer or with no Origin
	for i := range 2 {
		r := httptest.NewRequest(http.MethodPost, "/api/conversations/c-1/approvals/k1", strings.NewReader(`{"allow":true}`))
		if i == 1 {
			r.Header.Set("Origin", origin)
		}
		r.Host = "localhost:7744"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer mcp-token-of-the-conversation")
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		if w.Code < 400 {
			t.Errorf("answered with a bearer: %d", w.Code)
		}
	}
	if c := s.do(t, req{method: http.MethodPost, target: "/api/conversations/c-1/approvals/k1", cookie: testToken, body: `{"allow":true}`}).Code; c != http.StatusForbidden {
		t.Errorf("answered with no origin: %d", c)
	}
	if strings.Join(f.answered, ",") != "c-1 k1 true" {
		t.Errorf("answered %q", f.answered)
	}
}
