package syncer

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/babarot/gh-site/internal/github"
	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/model"
	"github.com/babarot/gh-site/internal/store"
)

// fakeIssues is a made-up GitHub of issues: number 14 is a pull request.
type fakeIssues struct {
	fakeGitHub
	mu    sync.Mutex
	reads int
	title string
}

const attached = `<img src="https://private-user-images.githubusercontent.com/1/2-5f3e2b1a-7c4d-4e8f-9a0b-1c2d3e4f5a6b.png?jwt=x">`

func (g *fakeIssues) Issue(_ context.Context, repo string, n int) (model.Issue, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.reads++
	if n == 14 {
		return model.Issue{Item: model.Item{ID: "PR_1", Repo: repo, Number: n, PR: true}}, nil
	}
	return model.Issue{Item: model.Item{ID: "I_1", Repo: repo, Number: n, Title: g.title}, BodyHTML: attached,
		Timeline: model.Timeline{Events: []model.Event{{ID: "IC_1", Kind: "IssueComment", BodyHTML: attached}}}}, nil
}

func (g *fakeIssues) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.reads
}

func TestIssueIsReadOnceThenFromTheCache(t *testing.T) {
	g := &fakeIssues{title: "Crash"}
	p := make(pub, 8)
	s, c := newListSyncer(t, nil, p, logging.Discard())
	s.gh = g
	v, err := s.Issue(context.Background(), "octo-org/tool", 12)
	if err != nil || v.Issue.Title != "Crash" || v.Refreshing {
		t.Fatalf("first: %+v %v", v, err)
	}
	// the images are kept at the URL that does not expire
	want := "https://github.com/user-attachments/assets/5f3e2b1a-7c4d-4e8f-9a0b-1c2d3e4f5a6b"
	if !strings.Contains(v.Issue.BodyHTML, want) || !strings.Contains(v.Issue.Timeline.Events[0].BodyHTML, want) {
		t.Errorf("body %s", v.Issue.BodyHTML)
	}
	if v, _ := s.Issue(context.Background(), "octo-org/tool", 12); g.count() != 1 || v.Refreshing {
		t.Errorf("read %d times", g.count())
	}
	// old: shown at once, read again in the background, and the page told
	c.add(DetailTTL)
	g.mu.Lock()
	g.title = "Crash on start"
	g.mu.Unlock()
	v, _ = s.Issue(context.Background(), "octo-org/tool", 12)
	if v.Issue.Title != "Crash" || !v.Refreshing {
		t.Errorf("old: %+v", v)
	}
	select {
	case k := <-p:
		if k != ChangedIssue {
			t.Errorf("told %q", k)
		}
	case <-time.After(time.Second):
		t.Fatal("not told")
	}
	if v, _ := s.Issue(context.Background(), "octo-org/tool", 12); v.Issue.Title != "Crash on start" {
		t.Errorf("after: %+v", v.Issue.Title)
	}
}

func TestPullRequestIsNotKept(t *testing.T) {
	g := &fakeIssues{}
	s, _ := newListSyncer(t, nil, make(pub, 8), logging.Discard())
	s.gh = g
	for range 2 {
		if v, err := s.Issue(context.Background(), "octo-org/tool", 14); err != nil || !v.Issue.PR {
			t.Fatalf("%+v %v", v, err)
		}
	}
	if g.count() != 2 {
		t.Errorf("read %d times", g.count())
	}
}

// fakeWrites answers a write with the issue retitled, and lets a test hold
// a read until it says.
type fakeWrites struct {
	fakeIssues
	hold    chan struct{}
	holding chan struct{}
	opts    int
}

func (g *fakeWrites) Issue(ctx context.Context, repo string, n int) (model.Issue, error) {
	is, err := g.fakeIssues.Issue(ctx, repo, n)
	if g.hold != nil {
		g.holding <- struct{}{}
		<-g.hold
	}
	return is, err
}

func (g *fakeWrites) Write(_ context.Context, repo string, n int, w model.Write) (model.Issue, error) {
	return model.Issue{Item: model.Item{ID: "I_1", Repo: repo, Number: n, Title: w.Title, State: "OPEN", UpdatedAt: time.Unix(1_800_000_100, 0)}, BodyHTML: attached}, nil
}

func (g *fakeWrites) Options(context.Context, string, string, string) ([]model.Option, error) {
	g.opts++
	return []model.Option{{ID: "LA_1", Name: "bug"}}, nil
}

type pubKeys chan [2]string

func (p pubKeys) Publish(kind, key string) { p <- [2]string{kind, key} }

func TestWriteKeepsTheAnswerAndTellsThePages(t *testing.T) {
	g := &fakeWrites{}
	p := make(pubKeys, 8)
	s, _ := newListSyncer(t, nil, p, logging.Discard())
	s.gh = g
	it := model.Item{ID: "I_1", Repo: "octo-org/tool", Number: 12, Title: "Crash", State: "OPEN", UpdatedAt: time.Unix(1_800_000_000, 0)}
	if _, err := s.store.PutListPage("is:open", store.ListPage{FetchedAt: time.Unix(1_800_000_000, 0)}, 0, []model.Item{it}); err != nil {
		t.Fatal(err)
	}
	v, err := s.Write(context.Background(), "octo-org/tool", 12, model.Write{Op: model.OpTitle, ID: "I_1", Title: "Crash on start"})
	if err != nil || v.Issue.Title != "Crash on start" || strings.Contains(v.Issue.BodyHTML, "jwt") {
		t.Fatalf("%+v %v", v.Issue, err)
	}
	if got := []([2]string){<-p, <-p}; got[0] != [2]string{ChangedIssue, "octo-org/tool#12"} || got[1] != [2]string{ChangedList, "is:open"} {
		t.Errorf("told %v", got)
	}
	if held, _ := s.Issue(context.Background(), "octo-org/tool", 12); held.Issue.Title != "Crash on start" || g.count() != 0 {
		t.Errorf("held %+v after %d reads", held.Issue.Item, g.count())
	}
	if ms, _ := s.store.ListMembers("is:open"); ms[0].Item.Title != "Crash on start" {
		t.Errorf("list row %+v", ms[0].Item)
	}
}

func TestReadBegunBeforeAWriteIsNotKept(t *testing.T) {
	g := &fakeWrites{hold: make(chan struct{}), holding: make(chan struct{})}
	g.title = "Crash"
	s, c := newListSyncer(t, nil, make(pubKeys, 8), logging.Discard())
	s.gh = g
	done := make(chan IssueView)
	go func() {
		v, _ := s.Issue(context.Background(), "octo-org/tool", 12)
		done <- v
	}()
	<-g.holding
	c.add(time.Second)
	if _, err := s.Write(context.Background(), "octo-org/tool", 12, model.Write{Op: model.OpTitle, ID: "I_1", Title: "Crash on start"}); err != nil {
		t.Fatal(err)
	}
	close(g.hold)
	if v := <-done; v.Issue.Title != "Crash on start" {
		t.Errorf("the older read won: %q", v.Issue.Title)
	}
}

func TestOptionsAreHeldAWhile(t *testing.T) {
	g := &fakeWrites{}
	s, c := newListSyncer(t, nil, make(pubKeys, 8), logging.Discard())
	s.gh = g
	for range 2 {
		if o, err := s.Options(context.Background(), "octo-org/tool", "labels", ""); err != nil || len(o) != 1 {
			t.Fatal(o, err)
		}
	}
	if _, _ = s.Options(context.Background(), "Octo-Org/tool", "labels", ""); g.opts != 1 {
		t.Errorf("read %d times", g.opts)
	}
	c.add(OptionsTTL)
	if _, _ = s.Options(context.Background(), "octo-org/tool", "labels", ""); g.opts != 2 {
		t.Errorf("not read again: %d", g.opts)
	}
}

type fakePart struct{ fakeWrites }

func (g *fakePart) Write(_ context.Context, repo string, _ int, _ model.Write) (model.Issue, error) {
	is := model.Issue{Item: model.Item{ID: "I_40", Repo: repo, Number: 40, Title: "New"}}
	return is, &github.PartError{Err: errors.New("created, but could not read it after"), Unread: true}
}

func TestWriteMadeButUnreadIsShownNotKept(t *testing.T) {
	g := &fakePart{}
	p := make(pubKeys, 8)
	s, _ := newListSyncer(t, nil, p, logging.Discard())
	s.gh = g
	v, err := s.Write(context.Background(), "octo-org/tool", 0, model.Write{Op: model.OpCreate, Repo: "octo-org/tool", Title: "New"})
	if err != nil || v.Issue.Number != 40 || v.Warning == "" {
		t.Fatalf("%+v %v", v, err)
	}
	if _, _, ok, _ := s.store.Issue("octo-org/tool#40"); ok {
		t.Error("an issue not read was kept")
	}
	if k := <-p; k != [2]string{ChangedIssue, "octo-org/tool#40"} {
		t.Errorf("told %v", k)
	}
}
