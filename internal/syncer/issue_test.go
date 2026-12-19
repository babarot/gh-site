package syncer

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/model"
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
