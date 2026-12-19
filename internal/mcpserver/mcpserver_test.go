package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/babarot/gh-site/internal/bulk"
	"github.com/babarot/gh-site/internal/github"
	"github.com/babarot/gh-site/internal/inbox"
	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/model"
	"github.com/babarot/gh-site/internal/sched"
	"github.com/babarot/gh-site/internal/store"
	"github.com/babarot/gh-site/internal/syncer"
)

const head = "0123456789abcdef0123456789abcdef01234567"

// fakeBackend is a made-up GitHub of octo-org/tool: #1 an issue, #2 a pull
// request.
type fakeBackend struct{}

var at = time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC)

func (fakeBackend) Viewer(context.Context) (model.Viewer, error) {
	return model.Viewer{Login: "octocat", Orgs: []string{"octo-org"}}, nil
}

func (fakeBackend) List(_ context.Context, q string, limit, _ int) (syncer.List, error) {
	return syncer.List{Total: 2, FetchedAt: at, Rows: []syncer.Row{
		{Item: model.Item{Repo: "octo-org/tool", Number: 1, Title: "Crash on start", Labels: []model.Label{{Name: "bug"}}}},
		{Item: model.Item{Repo: "octo-org/tool", Number: 2, PR: true, Title: "Add a timeout"}},
	}}, nil
}

func (fakeBackend) Issue(_ context.Context, repo string, n int) (syncer.IssueView, error) {
	if repo != "octo-org/tool" || n > 2 {
		return syncer.IssueView{}, errors.New("not found")
	}
	is := model.Issue{Item: model.Item{ID: "I_" + string(rune('0'+n)), Repo: repo, Number: n, PR: n == 2, Title: "Crash on start", State: "OPEN"},
		BodyHTML: "<p>It <b>crashes</b>.</p><p>Every time.</p>",
		Timeline: model.Timeline{Total: 1, Events: []model.Event{{Kind: "IssueComment", Actor: "hubot", At: at, BodyHTML: "<p>Same here</p>"}}}}
	return syncer.IssueView{Issue: is, FetchedAt: at}, nil
}

func (fakeBackend) Pull(_ context.Context, repo string, n int) (syncer.PullView, error) {
	p := model.Pull{Item: model.Item{ID: "PR_2", Repo: repo, Number: n, PR: true, Title: "Add a timeout", State: "OPEN"}, HeadOID: head,
		Checks: model.Checks{State: "FAILURE", Total: 2, Runs: []model.Check{{Name: "test", Status: "COMPLETED", Conclusion: "FAILURE"}, {Name: "lint", Status: "IN_PROGRESS"}}}}
	return syncer.PullView{Pull: p, FetchedAt: at}, nil
}

func (fakeBackend) Diff(context.Context, string, int, string) (model.Diff, error) {
	return model.Diff{Head: head, Base: "b", Files: []model.DiffFile{{Path: "main.go", Status: "modified", Additions: 1, Deletions: 1}}}, nil
}

func (fakeBackend) DiffFile(context.Context, string, int, string, string, int) (model.DiffFile, error) {
	return model.DiffFile{Path: "main.go", Hunks: []model.Hunk{{OldStart: 1, OldLines: 1, NewStart: 1, NewLines: 1,
		Lines: []model.DiffLine{{Kind: '-', Text: "old"}, {Kind: '+', Text: "new"}}}}}, nil
}

func (fakeBackend) Repos() (syncer.Repos, error) {
	return syncer.Repos{Repos: []model.Repo{{Name: "octocat/hello"}, {Name: "octo-org/tool"}, {Name: "octo-org/web"}}}, nil
}

type fakeLocal struct{}

func (fakeLocal) Favorites() ([]string, error)         { return []string{"octo-org/web"}, nil }
func (fakeLocal) Recent(string, int) ([]string, error) { return []string{"octo-org/tool"}, nil }

type fakeInbox struct{}

func (fakeInbox) Get() (inbox.View, error) {
	return inbox.View{FetchedAt: at, Inbox: model.Inbox{Notifications: []model.Notification{
		{ID: "1", Repo: "octo-org/tool", Kind: "Issue", Number: 1, Title: "Crash on start", Unread: true, Reason: "mention", UpdatedAt: at},
		{ID: "2", Repo: "octo-org/tool", Kind: "PullRequest", Number: 2, Title: "Add a timeout", Reason: "author", UpdatedAt: at},
	}}}, nil
}

type pub struct {
	mu   sync.Mutex
	seen []string
}

func (p *pub) Publish(kind, key string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.seen = append(p.seen, kind+" "+key)
}

type approver struct{ asked []string }

func (a *approver) Approve(_ context.Context, conv string, use ToolUse) (bool, string, error) {
	a.asked = append(a.asked, conv+" "+use.Tool)
	return use.Tool == "Read", "", nil
}

// connect is a client of the server at u sending token.
func connect(t *testing.T, u, token string) *mcp.ClientSession {
	t.Helper()
	tr := &mcp.StreamableClientTransport{Endpoint: u, DisableStandaloneSSE: true, MaxRetries: -1,
		HTTPClient: &http.Client{Transport: bearer{token: token, next: http.DefaultTransport}}}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(context.Background(), tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// call calls a tool and decodes what it answered into out.
func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any, out any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	if out != nil && !res.IsError {
		b, _ := json.Marshal(res.StructuredContent)
		if err := json.Unmarshal(b, out); err != nil {
			t.Fatal(err)
		}
	}
	return res
}

func errText(res *mcp.CallToolResult) string {
	if !res.IsError || len(res.Content) == 0 {
		return ""
	}
	tc, _ := res.Content[0].(*mcp.TextContent)
	return tc.Text
}

func newTest(t *testing.T) (*Server, *httptest.Server, *pub) {
	t.Helper()
	p := &pub{}
	s := New(fakeBackend{}, fakeLocal{}, fakeInbox{}, p, logging.Discard(), "outside-token", "1.2.3")
	s.now = func() time.Time { return at.Add(90 * time.Second) }
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return s, srv, p
}

func TestATokenIsNeeded(t *testing.T) {
	s, srv, _ := newTest(t)
	conv, _ := s.Open("c1")
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"x","version":"1"}}}`
	post := func(token, origin string) int {
		req, _ := http.NewRequest(http.MethodPost, srv.URL, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, res.Body)
		res.Body.Close()
		return res.StatusCode
	}
	for _, tc := range []struct {
		token, origin string
		want          int
	}{
		{"", "", http.StatusUnauthorized},
		{"nope", "", http.StatusUnauthorized},
		{"outside-token", "https://evil.example", http.StatusForbidden},
		{"outside-token", "", http.StatusOK},
		{conv, "", http.StatusOK},
	} {
		if got := post(tc.token, tc.origin); got != tc.want {
			t.Errorf("token %q, origin %q: %d, want %d", tc.token, tc.origin, got, tc.want)
		}
	}
	s.Close("c1")
	if got := post(conv, ""); got != http.StatusUnauthorized {
		t.Errorf("a closed conversation's token: %d", got)
	}
}

func TestReadTools(t *testing.T) {
	_, srv, _ := newTest(t)
	cs := connect(t, srv.URL, "outside-token")
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range tools.Tools {
		names = append(names, tl.Name)
	}
	want := []string{"approve_tool_use", "get_diff", "get_item", "list_inbox", "list_repos", "propose_actions", "search_items", "viewer"}
	slices.Sort(names)
	if !slices.Equal(names, want) {
		t.Errorf("tools %v", names)
	}

	var found searchOut
	call(t, cs, "search_items", map[string]any{"query": "repo:octo-org/tool is:open"}, &found)
	if found.Total != 2 || len(found.Items) != 2 || found.Items[0].Labels[0] != "bug" || !found.Items[1].PR || found.Age != "1m30s" {
		t.Errorf("search %+v", found)
	}
	var issue getOut
	call(t, cs, "get_item", map[string]any{"repo": "octo-org/tool", "number": 1}, &issue)
	if issue.Body != "It crashes.\n\nEvery time." || issue.Events[0].Text != "Same here" || issue.HeadRefOid != "" || issue.URL != "https://github.com/octo-org/tool/issues/1" {
		t.Errorf("issue %+v", issue)
	}
	var pull getOut
	call(t, cs, "get_item", map[string]any{"repo": "octo-org/tool", "number": 2}, &pull)
	if pull.HeadRefOid != head || pull.Checks == nil || !slices.Equal(pull.Checks.Failing, []string{"test"}) || !slices.Equal(pull.Checks.Running, []string{"lint"}) {
		t.Errorf("pull %+v", pull)
	}
	var d diffOut
	call(t, cs, "get_diff", map[string]any{"repo": "octo-org/tool", "number": 2, "path": "main.go"}, &d)
	if len(d.Files) != 1 || d.Patch != "@@ -1,1 +1,1 @@ \n-old\n+new\n" {
		t.Errorf("diff %+v %q", d, d.Patch)
	}
	var repos reposOut
	call(t, cs, "list_repos", map[string]any{"query": "octo-org"}, &repos)
	if len(repos.Repos) != 2 || repos.Repos[0].Name != "octo-org/web" || !repos.Repos[0].Favorite || !repos.Repos[1].Recent {
		t.Errorf("repos %+v", repos)
	}
	var in inboxOut
	call(t, cs, "list_inbox", nil, &in)
	if len(in.Notifications) != 1 || in.Notifications[0].Number != 1 {
		t.Errorf("inbox %+v", in)
	}
	var v viewerOut
	call(t, cs, "viewer", nil, &v)
	if v.Login != "octocat" {
		t.Errorf("viewer %+v", v)
	}
	if res := call(t, cs, "get_item", map[string]any{"repo": "../x", "number": 1}, nil); !res.IsError {
		t.Error("a bad repository was read")
	}
}

func TestProposalsGoToTheirConversation(t *testing.T) {
	s, srv, p := newTest(t)
	conv, _ := s.Open("c1")
	inside, outside := connect(t, srv.URL, conv), connect(t, srv.URL, "outside-token")

	var out ProposeResult
	call(t, inside, "propose_actions", map[string]any{"op": "approveMerge", "summary": "green and small",
		"items": []map[string]any{{"repo": "octo-org/tool", "number": 2, "head_ref_oid": head}}}, &out)
	call(t, outside, "propose_actions", map[string]any{"op": "addLabel", "label": "triage",
		"items": []map[string]any{{"repo": "octo-org/tool", "number": 1}}}, nil)
	got := s.Proposals("c1")
	if len(got) != 1 || got[0].ID != out.ID || got[0].Items[0].Head != head || got[0].Items[0].ID != "I_2" || !got[0].Items[0].PR {
		t.Errorf("the conversation's: %+v", got)
	}
	if ext := s.Proposals(""); len(ext) != 1 || ext[0].Op != "addLabel" || ext[0].Label != "triage" {
		t.Errorf("the outside AI's: %+v", ext)
	}
	if !slices.Equal(p.seen, []string{"proposals c1", "proposals "}) {
		t.Errorf("published %q", p.seen)
	}
	for _, bad := range []map[string]any{
		{"op": "merge", "items": []map[string]any{{"repo": "octo-org/tool", "number": 2}}},
		{"op": "merge", "items": []map[string]any{{"repo": "octo-org/tool", "number": 1, "head_ref_oid": head}}},
		{"op": "delete", "items": []map[string]any{{"repo": "octo-org/tool", "number": 1}}},
		{"op": "comment", "items": []map[string]any{{"repo": "octo-org/tool", "number": 1}}},
	} {
		if res := call(t, inside, "propose_actions", bad, nil); !res.IsError {
			t.Errorf("%v was proposed", bad)
		}
	}
	if !s.Dismiss(out.ID) || len(s.Proposals("c1")) != 0 || s.Dismiss(out.ID) {
		t.Error("the proposal was not dismissed once")
	}
}

// answered is what approve_tool_use answered: one text block of JSON, and
// nothing else, which is all Claude Code takes.
func answered(t *testing.T, cs *mcp.ClientSession, args map[string]any, out *map[string]any) {
	t.Helper()
	res := call(t, cs, "approve_tool_use", args, nil)
	if res.IsError || len(res.Content) != 1 || res.StructuredContent != nil {
		t.Fatalf("answered %+v", res)
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("not text: %+v", res.Content[0])
	}
	*out = nil
	if err := json.Unmarshal([]byte(tc.Text), out); err != nil {
		t.Fatal(err)
	}
}

func TestApproveToolUseOnlyForAConversation(t *testing.T) {
	s, srv, _ := newTest(t)
	conv, _ := s.Open("c1")
	inside, outside := connect(t, srv.URL, conv), connect(t, srv.URL, "outside-token")
	if res := call(t, outside, "approve_tool_use", map[string]any{"tool_name": "Read"}, nil); !strings.Contains(errText(res), "only a CLI gh-site started") {
		t.Errorf("the outside AI was answered: %+v", res)
	}
	var d map[string]any
	answered(t, inside, map[string]any{"tool_name": "Read", "input": map[string]any{"file_path": "x"}}, &d)
	if d["behavior"] != "deny" {
		t.Errorf("with no one to ask: %v", d)
	}
	a := &approver{}
	s.SetApprover(a)
	answered(t, inside, map[string]any{"tool_name": "Read", "input": map[string]any{"file_path": "x"}}, &d)
	if in, ok := d["updatedInput"].(map[string]any); d["behavior"] != "allow" || !ok || in["file_path"] != "x" {
		t.Errorf("allowed: %v", d)
	}
	answered(t, inside, map[string]any{"tool_name": "Bash"}, &d)
	if d["behavior"] != "deny" || !slices.Equal(a.asked, []string{"c1 Read", "c1 Bash"}) {
		t.Errorf("denied: %v, asked %v", d, a.asked)
	}
}

func TestProposalOpsAreBulkOps(t *testing.T) {
	for _, op := range proposalOps {
		if !slices.Contains(bulk.Ops, op) {
			t.Errorf("%s is not a bulk op", op)
		}
	}
	for _, op := range pinnedOps {
		if !slices.Contains(bulk.PullOps, op) {
			t.Errorf("%s is not pinned in bulk", op)
		}
	}
}

// toServer sends what the client addresses to GitHub to the test server.
type toServer struct{ url *url.URL }

func (t toServer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Host = r.URL.Host
	r.URL.Scheme, r.URL.Host = t.url.Scheme, t.url.Host
	return http.DefaultTransport.RoundTrip(r)
}

// A tool reads GitHub through the real client, so it waits for its turn
// from the scheduler, as for what a page shows: not counted against the
// background's budget.
func TestToolsReadThroughTheScheduler(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		asked = append(asked, string(b))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":{"viewer":{"login":"octocat","name":"The Octocat","avatarUrl":"https://avatars.githubusercontent.com/u/1","organizations":{"nodes":[{"login":"octo-org"}]}},"rateLimit":{"cost":1,"remaining":4321,"limit":5000,"resetAt":"2030-01-01T00:00:00Z"}}}`)
	}))
	defer gh.Close()
	u, _ := url.Parse(gh.URL)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sc := sched.New(sched.Options{})
	cache, err := store.Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	client, err := github.New(github.Options{Host: "github.com", Sched: sc, Cache: cache, Log: logging.Discard(), Transport: toServer{u},
		ReadToken: func() string { return "test-token" }})
	if err != nil {
		t.Fatal(err)
	}
	sy := syncer.New(ctx, client, cache, &pub{}, sc, logging.Discard())
	s := New(sy, fakeLocal{}, fakeInbox{}, &pub{}, logging.Discard(), "outside-token", "1.2.3")
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	before := sc.Status()
	var v viewerOut
	call(t, connect(t, srv.URL, "outside-token"), "viewer", nil, &v)
	after := sc.Status()
	mu.Lock()
	defer mu.Unlock()
	if v.Login != "octocat" || len(asked) != 1 || !strings.Contains(asked[0], "viewer") {
		t.Fatalf("viewer %+v, GitHub asked %q", v, asked)
	}
	if after.Sent != before.Sent+1 {
		t.Errorf("the scheduler gave %d turns, want 1", after.Sent-before.Sent)
	}
	if after.Spent != 0 {
		t.Errorf("the background spent %d points: the read was not marked as for a page", after.Spent)
	}
}
