package syncer

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/babarot/gh-site/internal/diff"
	"github.com/babarot/gh-site/internal/github"
	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/model"
	"github.com/babarot/gh-site/internal/sched"
	"github.com/babarot/gh-site/internal/store"
)

type fakeGitHub struct {
	viewer   model.Viewer
	reads    atomic.Int32
	limits   atomic.Int32
	gate     chan struct{}
	sched    *sched.Scheduler
	priority chan sched.Priority
}

func (g *fakeGitHub) Viewer(ctx context.Context) (model.Viewer, error) {
	g.reads.Add(1)
	if g.priority != nil {
		g.priority <- sched.PriorityOf(ctx)
	}
	if g.gate != nil {
		<-g.gate
	}
	return g.viewer, nil
}

func (g *fakeGitHub) RateLimit(context.Context) error {
	g.limits.Add(1)
	g.sched.Observe(sched.GraphQL, 5000, 4000, time.Now().Add(time.Hour))
	g.sched.Observe(sched.REST, 5000, 4999, time.Now().Add(time.Hour))
	return nil
}

// memStore is cache.db, with the viewer held in memory so a test sets
// when it was read.
func (g *fakeGitHub) Search(context.Context, string, string) (github.Page, error) {
	return github.Page{}, errors.New("no search here")
}

func (g *fakeGitHub) PRStatuses(context.Context, []string) ([]model.PRStatus, error) {
	return nil, errors.New("no pull requests here")
}

func (g *fakeGitHub) Counts(context.Context, []string) ([]int, error) {
	return nil, errors.New("no counts here")
}

func (g *fakeGitHub) Cards(context.Context, []string, int) ([]github.Card, int, error) {
	return nil, 0, errors.New("no cards here")
}

func (g *fakeGitHub) Repos(context.Context, string) (github.RepoPage, error) {
	return github.RepoPage{}, errors.New("no repositories here")
}

func (g *fakeGitHub) Contributed(context.Context) ([]string, error) { return nil, nil }

func (g *fakeGitHub) SearchRepos(context.Context, string) ([]model.Repo, error) { return nil, nil }

func (g *fakeGitHub) Issue(context.Context, string, int) (model.Issue, error) {
	return model.Issue{}, errors.New("no issues here")
}

func (g *fakeGitHub) OlderEvents(context.Context, string, int, string) (model.Timeline, error) {
	return model.Timeline{}, errors.New("no issues here")
}

func (g *fakeGitHub) File(context.Context, string) (github.File, error) {
	return github.File{}, errors.New("no files here")
}

func (g *fakeGitHub) Write(context.Context, string, int, model.Write) (model.Issue, error) {
	return model.Issue{}, errors.New("no writes here")
}

func (g *fakeGitHub) Options(context.Context, string, string, string) ([]model.Option, error) {
	return nil, errors.New("no options here")
}

func (g *fakeGitHub) FindIssues(context.Context, string, string) ([]model.Ref, error) {
	return nil, nil
}

func (g *fakeGitHub) Source(context.Context, string) (string, error) { return "", nil }

func (g *fakeGitHub) Markdown(context.Context, string, string) (string, error) { return "", nil }

func (g *fakeGitHub) Pull(context.Context, string, int) (model.Pull, error) {
	return model.Pull{}, errors.New("not in the fake")
}

func (g *fakeGitHub) WritePull(context.Context, string, int, model.Write) (model.Pull, error) {
	return model.Pull{}, errors.New("not in the fake")
}

func (g *fakeGitHub) Head(context.Context, string, int) (string, error) {
	return "", errors.New("not in the fake")
}

func (g *fakeGitHub) Threads(context.Context, string, int) (model.ReviewThreads, error) {
	return model.ReviewThreads{}, errors.New("not in the fake")
}

func (g *fakeGitHub) Commits(context.Context, string, int) (model.Commits, error) {
	return model.Commits{}, errors.New("not in the fake")
}

func (g *fakeGitHub) Viewed(context.Context, string, int) ([]string, error) {
	return nil, errors.New("not in the fake")
}

func (g *fakeGitHub) SetViewed(context.Context, string, string, bool) error {
	return errors.New("not in the fake")
}

func (g *fakeGitHub) Diff(context.Context, string, string, string) ([]diff.File, error) {
	return nil, errors.New("not in the fake")
}

type memStore struct {
	*store.Store
	mu sync.Mutex
	v  model.Viewer
	at time.Time
	ok bool
}

func (m *memStore) Viewer() (model.Viewer, time.Time, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.v, m.at, m.ok, nil
}

func (m *memStore) PutViewer(v model.Viewer, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.v, m.at, m.ok = v, at, true
	return nil
}

type pub chan string

func (p pub) Publish(kind, _ string) { p <- kind }

var octocat = model.Viewer{Login: "octocat", Name: "The Octocat"}

func TestViewerIsReadOnceWhenMissing(t *testing.T) {
	g := &fakeGitHub{viewer: octocat, gate: make(chan struct{})}
	s := New(context.Background(), g, memStoreAt(t), make(pub, 1), sched.New(sched.Options{}), logging.Discard())
	var wg sync.WaitGroup
	got := make([]model.Viewer, 3)
	for i := range got {
		wg.Go(func() {
			v, err := s.Viewer(context.Background())
			if err != nil {
				t.Error(err)
			}
			got[i] = v
		})
	}
	for g.reads.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	close(g.gate)
	wg.Wait()
	if g.reads.Load() != 1 {
		t.Errorf("read GitHub %d times for three pages", g.reads.Load())
	}
	for _, v := range got {
		if !v.Equal(octocat) {
			t.Errorf("viewer %+v", v)
		}
	}
}

func TestViewerFromTheCache(t *testing.T) {
	g := &fakeGitHub{viewer: octocat}
	st := &memStore{Store: openStore(t), v: octocat, at: time.Now(), ok: true}
	s := New(context.Background(), g, st, make(pub, 1), sched.New(sched.Options{}), logging.Discard())
	if v, err := s.Viewer(context.Background()); err != nil || !v.Equal(octocat) {
		t.Fatalf("%+v, %v", v, err)
	}
	if g.reads.Load() != 0 {
		t.Error("read GitHub for a viewer the cache holds")
	}
}

func TestOldViewerIsReadAgainInTheBackground(t *testing.T) {
	renamed := model.Viewer{Login: "octocat", Name: "Mona"}
	g := &fakeGitHub{viewer: renamed, priority: make(chan sched.Priority, 1)}
	st := &memStore{Store: openStore(t), v: octocat, at: time.Now().Add(-ViewerTTL), ok: true}
	p := make(pub, 1)
	s := New(context.Background(), g, st, p, sched.New(sched.Options{}), logging.Discard())
	v, err := s.Viewer(sched.WithPriority(context.Background(), sched.Visible))
	if err != nil || !v.Equal(octocat) {
		t.Fatalf("the old viewer was not returned at once: %+v, %v", v, err)
	}
	if prio := <-g.priority; prio != sched.Background {
		t.Errorf("read again at %v priority", prio)
	}
	select {
	case kind := <-p:
		if kind != ChangedViewer {
			t.Errorf("published %q", kind)
		}
	case <-time.After(time.Second):
		t.Fatal("the pages were not told the viewer changed")
	}
	if v, _, _, _ := st.Viewer(); !v.Equal(renamed) {
		t.Errorf("kept %+v", v)
	}
}

func TestRateLimitIsReadOnlyWhileUnknown(t *testing.T) {
	sc := sched.New(sched.Options{})
	g := &fakeGitHub{sched: sc}
	s := New(context.Background(), g, memStoreAt(t), make(pub, 1), sc, logging.Discard())
	for range 2 {
		st, err := s.RateLimit(context.Background())
		if err != nil || st.GraphQL.Remaining != 4000 {
			t.Fatalf("%+v, %v", st, err)
		}
	}
	if g.limits.Load() != 1 {
		t.Errorf("read the limits %d times", g.limits.Load())
	}
}
