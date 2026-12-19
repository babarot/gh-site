package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/babarot/gh-site/internal/github"
	"github.com/babarot/gh-site/internal/model"
	"github.com/babarot/gh-site/internal/sched"
	"github.com/babarot/gh-site/internal/store"
	"github.com/babarot/gh-site/internal/syncer"
)

type fakeBackend struct {
	prio chan sched.Priority
	err  error
	// lists keeps the queries List was asked for
	lists *[]string
	// writes keeps the writes asked for
	writes *[]model.Write
}

func (b fakeBackend) List(ctx context.Context, q string, limit, page int) (syncer.List, error) {
	if b.lists != nil {
		*b.lists = append(*b.lists, fmt.Sprintf("%s|%d|%d|%v", q, limit, page, sched.PriorityOf(ctx)))
	}
	it := model.Item{ID: "PR_1", Repo: "octo-org/tool", Number: 7, PR: true, State: model.StateOpen, Title: "Add a timeout",
		Labels: []model.Label{{Name: "bug", Color: "d73a4a"}}, UpdatedAt: time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC)}
	return syncer.List{Rows: []syncer.Row{{Item: it, Page: 1}}, Total: 1, FetchedAt: time.Date(2030, 1, 3, 0, 0, 0, 0, time.UTC)}, b.err
}

func (b fakeBackend) Home(_ context.Context, favs []string, n int) (syncer.Home, error) {
	var h syncer.Home
	for _, f := range favs {
		c := store.Card{Repo: f, Found: f != "octo-org/gone", Issues: 4, PRs: 2, FetchedAt: time.Date(2030, 1, 3, 0, 0, 0, 0, time.UTC)}
		for i := range n {
			c.Items = append(c.Items, model.Item{ID: fmt.Sprintf("%s#%d", f, i), Repo: f, Number: i + 1})
		}
		h.Cards = append(h.Cards, c)
	}
	return h, b.err
}

func (b fakeBackend) Repos() (syncer.Repos, error) {
	return syncer.Repos{Repos: []model.Repo{
		{Name: "octo-org/tool", Description: "A tool", Private: true, PushedAt: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)},
		{Name: "octocat/hello"}, {Name: "octo-org/web"},
	}, Reading: true, Done: 100, Total: 250}, nil
}

func (b fakeBackend) Active(int) ([]string, error) {
	return []string{"octo-org/tool", "octo-org/web", "octocat/hello"}, nil
}

func (b fakeBackend) FindRepos(_ context.Context, q string, _ int) ([]model.Repo, error) {
	return []model.Repo{{Name: "octo-org/" + q}}, b.err
}

func (b fakeBackend) Issue(_ context.Context, repo string, n int) (syncer.IssueView, error) {
	if n == 404 {
		return syncer.IssueView{}, fmt.Errorf("issue: %w", github.ErrNotFound)
	}
	at := time.Date(2030, 1, 5, 0, 0, 0, 0, time.UTC)
	is := model.Issue{Item: model.Item{ID: "I_1", Repo: repo, Number: n, Title: "Crash", State: "OPEN", UpdatedAt: at, CreatedAt: at},
		BodyHTML:  `<p>See <a href="https://github.com/octo-org/tool/issues/3">#3</a></p><script>alert(1)</script><img src="https://github.com/user-attachments/assets/5f3e">`,
		Parent:    &model.Ref{Repo: repo, Number: 3, Title: "Stability", State: "OPEN"},
		SubIssues: []model.Ref{{Repo: repo, Number: 13, Title: "Log it", State: "CLOSED"}}, SubTotal: 2, SubDone: 1,
		Projects: []model.ProjectItem{{Project: "Roadmap", Number: 1, Fields: []model.FieldValue{{Field: "Status", Value: "Todo", Color: "GRAY"}}}},
		Timeline: model.Timeline{Total: 70, Before: "Y3Vyc29y", Events: []model.Event{
			{ID: "IC_1", Kind: "IssueComment", Actor: "hubot", At: at, BodyHTML: `<p onclick="x()">Same</p>`},
			{ID: "LE_1", Kind: "LabeledEvent", Actor: "octocat", At: at, Label: &model.Label{Name: "bug", Color: "d73a4a"}},
		}}}
	if n == 14 {
		is = model.Issue{Item: model.Item{ID: "PR_1", Repo: repo, Number: n, PR: true}}
	}
	return syncer.IssueView{Issue: is, FetchedAt: at, Refreshing: true}, b.err
}

func (b fakeBackend) OlderEvents(context.Context, string, int, string) (model.Timeline, error) {
	return model.Timeline{Total: 70, Events: []model.Event{{ID: "IC_0", Kind: "IssueComment", Actor: "octocat", BodyHTML: "<b>first</b>"}}}, b.err
}

func (b fakeBackend) Write(ctx context.Context, repo string, n int, w model.Write) (syncer.IssueView, error) {
	if b.writes != nil {
		*b.writes = append(*b.writes, w)
	}
	switch w.Op {
	case model.OpAddProject:
		return syncer.IssueView{}, fmt.Errorf("write: %w", github.ErrNoProjectScope)
	case model.OpCreate:
		n = 99
	}
	v, err := b.Issue(ctx, repo, n)
	v.Issue.Title, v.Refreshing = w.Title, false
	v.Issue.Reactions = []model.Reaction{{Content: "HEART", Count: 1, Mine: true}}
	return v, err
}

func (b fakeBackend) Options(_ context.Context, _, kind, q string) ([]model.Option, error) {
	return []model.Option{{ID: "LA_1", Name: kind + q, Color: "d73a4a"}}, b.err
}

func (b fakeBackend) FindIssues(_ context.Context, repo, _ string) ([]model.Ref, error) {
	return []model.Ref{{ID: "I_3", Repo: repo, Number: 3, Title: "Stability", State: "OPEN"}}, b.err
}

func (b fakeBackend) Source(context.Context, string) (string, error) { return "It **crashes**.", b.err }

func (b fakeBackend) Markdown(_ context.Context, _, text string) (string, error) {
	return "<p>" + text + `</p><img src="https://github.com/user-attachments/assets/5f3e" onerror="x()">`, b.err
}

func (b fakeBackend) File(_ context.Context, u string) (github.File, error) {
	switch u {
	case "https://github.com/user-attachments/assets/5f3e":
		return github.File{Body: []byte("\x89PNG"), Type: "image/png"}, nil
	case "https://github.com/user-attachments/assets/gone":
		return github.File{}, &github.HTTPError{Status: 404}
	}
	return github.File{}, github.ErrNotAllowed
}

func (b fakeBackend) Statuses(_ context.Context, ids []string) (map[string]model.PRStatus, error) {
	out := map[string]model.PRStatus{}
	for _, id := range ids {
		out[id] = model.PRStatus{ID: id, Checks: "FAILURE"}
	}
	return out, b.err
}

func (b fakeBackend) Counts(_ context.Context, queries []string) (map[string]int, error) {
	out := map[string]int{}
	for _, q := range queries {
		out[q] = len(q)
	}
	return out, b.err
}

func (b fakeBackend) Viewer(ctx context.Context) (model.Viewer, error) {
	if b.prio != nil {
		b.prio <- sched.PriorityOf(ctx)
	}
	return model.Viewer{Login: "octocat", Name: "The Octocat", AvatarURL: "https://avatars.githubusercontent.com/u/1"}, b.err
}

func (b fakeBackend) RateLimit(context.Context) (sched.Status, error) {
	return sched.Status{GraphQL: sched.APIStatus{Known: true, Limit: 5000, Remaining: 4321, Reset: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)},
		Spent: 12, Budget: 1000}, nil
}

func TestViewerAndRateLimit(t *testing.T) {
	s := newServer(nil)
	prio := make(chan sched.Priority, 1)
	s.Backend = fakeBackend{prio: prio}
	w := s.do(t, req{target: "/api/viewer", cookie: testToken})
	var v Viewer
	if err := json.NewDecoder(w.Body).Decode(&v); err != nil || w.Code != 200 || v.Login != "octocat" {
		t.Fatalf("viewer %d %+v %v", w.Code, v, err)
	}
	if p := <-prio; p != sched.Visible {
		t.Errorf("a page's read went at %v priority", p)
	}
	// what a page reads ahead goes in the background
	s.do(t, req{target: "/api/viewer?ahead=1", cookie: testToken})
	if p := <-prio; p != sched.Background {
		t.Errorf("a read ahead went at %v priority", p)
	}
	// the avatar's URL on GitHub is not handed to the page
	if strings.Contains(s.do(t, req{target: "/api/viewer", cookie: testToken}).Body.String(), "avatars") {
		t.Error("the viewer carries GitHub's avatar URL")
	}
	<-prio
	w = s.do(t, req{target: "/api/ratelimit", cookie: testToken})
	var rl RateLimit
	if err := json.NewDecoder(w.Body).Decode(&rl); err != nil || !rl.GraphQL.Known || rl.GraphQL.Remaining != 4321 ||
		rl.GraphQL.ResetAt != "2030-01-01T00:00:00Z" || rl.REST.Known || rl.Spent != 12 {
		t.Errorf("ratelimit %+v %v", rl, err)
	}
	s.Backend = fakeBackend{err: errors.New("gh is not logged in")}
	if w := s.do(t, req{target: "/api/viewer", cookie: testToken}); w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "not logged in") {
		t.Errorf("viewer failing: %d %s", w.Code, w.Body.String())
	}
}

// openStream connects to the server's events, and returns a function that
// reads the next event.
func openStream(t *testing.T, s *Server, addr string) (func() Event, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/api/events", nil)
	r.AddCookie(&http.Cookie{Name: s.CookieName(), Value: testToken})
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	if ct := res.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("Content-Type %q", ct)
	}
	sc := bufio.NewScanner(res.Body)
	next := func() Event {
		t.Helper()
		for sc.Scan() {
			if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				var e Event
				if err := json.Unmarshal([]byte(data), &e); err != nil {
					t.Fatal(err)
				}
				return e
			}
		}
		t.Fatal("the stream ended")
		return Event{}
	}
	return next, func() {
		cancel()
		res.Body.Close()
	}
}

func TestEvents(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := newServer(nil)
	s.Port = portOf(t, l)
	s.Started = time.Now()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, l) }()
	stop := func() error {
		cancel()
		return <-done
	}
	stopped := false
	defer func() {
		if !stopped {
			_ = stop()
		}
	}()

	if _, idle := s.Idle(); !idle {
		t.Error("idle is false with no page open")
	}
	next, closeStream := openStream(t, s, l.Addr().String())
	if e := next(); e.Type != "connected" {
		t.Fatalf("first event %+v", e)
	}
	if _, idle := s.Idle(); idle {
		t.Error("idle is true with a page open")
	}
	s.Publish("viewer", "")
	if e := next(); e.Type != "viewer" {
		t.Errorf("event %+v", e)
	}
	s.Publish("list", "is:open user:octocat")
	if e := next(); e.Type != "list" || e.List != "is:open user:octocat" {
		t.Errorf("event %+v", e)
	}
	// limits sent at once come as one event, the last
	for _, n := range []int{3, 2, 1} {
		s.PublishRateLimit(sched.Status{GraphQL: sched.APIStatus{Known: true, Limit: 5000, Remaining: n}})
	}
	if e := next(); e.Type != "ratelimit" || e.RateLimit == nil || e.RateLimit.GraphQL.Remaining != 1 {
		t.Errorf("event %+v", e)
	}
	s.Publish("viewer", "")
	if e := next(); e.Type != "viewer" {
		t.Errorf("after the limits, event %+v", e)
	}
	closeStream()
	for deadline := time.Now().Add(time.Second); ; time.Sleep(10 * time.Millisecond) {
		if since, idle := s.Idle(); idle {
			if time.Since(since) > time.Second {
				t.Errorf("idle since %v, want when the page closed", since)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("still not idle after the page closed")
		}
	}
	// Serve ends an open stream when it stops
	next2, close2 := openStream(t, s, l.Addr().String())
	defer close2()
	next2()
	stopped = true
	if err := stop(); err != nil {
		t.Errorf("Serve: %v", err)
	}
}

func (b fakeBackend) WritePull(ctx context.Context, repo string, n int, w model.Write) (syncer.PullView, error) {
	if b.writes != nil {
		*b.writes = append(*b.writes, w)
	}
	if w.Head != "" && w.Head != strings.Repeat("a", 40) {
		return syncer.PullView{}, fmt.Errorf("at a: %w", syncer.ErrHeadMoved)
	}
	return b.Pull(ctx, repo, n)
}

func (b fakeBackend) Pull(_ context.Context, repo string, n int) (syncer.PullView, error) {
	if b.err != nil {
		return syncer.PullView{}, b.err
	}
	p := model.Pull{Item: model.Item{ID: "PR_1", Repo: repo, Number: n, PR: true, State: model.StateOpen, Title: "Add a timeout"},
		BodyHTML: `<p>Waits <script>x</script>no more.</p>`, BaseRef: "main", HeadRef: "timeout", HeadOID: strings.Repeat("a", 40),
		Checks:    model.Checks{State: "FAILURE", Total: 1, Runs: []model.Check{{Name: "test", Conclusion: "FAILURE", Required: true}}},
		Reviewers: []model.Reviewer{{Login: "hubot", State: "APPROVED"}},
		Timeline:  model.Timeline{Events: []model.Event{{ID: "R_1", Kind: "PullRequestReview", Actor: "hubot", State: "APPROVED", Threads: 1}}}}
	return syncer.PullView{Pull: p, FetchedAt: time.Date(2030, 1, 3, 0, 0, 0, 0, time.UTC)}, nil
}

func (b fakeBackend) Viewed(context.Context, string, int) ([]string, error) {
	return []string{"main.go"}, nil
}

func (b fakeBackend) SetViewed(_ context.Context, _, path string, _ bool) error {
	if path == "refused.go" {
		return errors.New("refused")
	}
	return nil
}

func (b fakeBackend) Commits(_ context.Context, _ string, _ int, head string) (model.Commits, error) {
	return model.Commits{Commits: []model.Commit{{OID: head, Headline: "Add a timeout", Author: "octocat", Checks: "SUCCESS"}}, Total: 3}, nil
}

func (b fakeBackend) Threads(context.Context, string, int) (syncer.ThreadsView, error) {
	t := model.Thread{ID: "T_1", Path: "main.go", Side: "RIGHT", Line: 3, Review: "R_1", Total: 1,
		Comments: []model.Event{{ID: "C_1", Kind: "PullRequestReviewComment", Actor: "hubot", BodyHTML: "<p>Why?</p>"}}}
	return syncer.ThreadsView{Threads: []model.Thread{t}, Total: 1}, nil
}

func (b fakeBackend) Diff(_ context.Context, _ string, n int, head string) (model.Diff, error) {
	if n == 9 {
		return model.Diff{}, fmt.Errorf("diff: %w", github.ErrDiffTooLarge)
	}
	return model.Diff{Head: head, Base: "main", Files: []model.DiffFile{{Path: "main.go", Status: "modified", Additions: 1, Lines: 2}}}, nil
}

func (b fakeBackend) DiffFile(_ context.Context, _ string, _ int, _, _ string, i int) (model.DiffFile, error) {
	if i != 0 {
		return model.DiffFile{}, syncer.ErrNoSuchFile
	}
	return model.DiffFile{Path: "main.go", Status: "modified", Additions: 1, Lines: 2,
		Hunks: []model.Hunk{{OldStart: 1, OldLines: 1, NewStart: 1, NewLines: 2, Lines: []model.DiffLine{{Kind: ' ', Old: 1, New: 1, Text: "package main"}, {Kind: '+', New: 2, Text: "// hi"}}}}}, nil
}
