// Package syncer decides what to read from GitHub and when: it answers from
// what cache.db holds at once, and reads GitHub again only when what it
// holds is missing or old, telling the pages when something changed.
package syncer

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/babarot/gh-site/internal/diff"
	"github.com/babarot/gh-site/internal/github"
	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/model"
	"github.com/babarot/gh-site/internal/sched"
	"github.com/babarot/gh-site/internal/store"
)

// GitHub is what the Syncer reads GitHub with.
type GitHub interface {
	Viewer(ctx context.Context) (model.Viewer, error)
	RateLimit(ctx context.Context) error
	Search(ctx context.Context, q, after string) (github.Page, error)
	PRStatuses(ctx context.Context, ids []string) ([]model.PRStatus, error)
	Counts(ctx context.Context, queries []string) ([]int, error)
	Cards(ctx context.Context, repos []string, n int) ([]github.Card, int, error)
	Repos(ctx context.Context, after string) (github.RepoPage, error)
	Contributed(ctx context.Context) ([]string, error)
	SearchRepos(ctx context.Context, q string) ([]model.Repo, error)
	Issue(ctx context.Context, repo string, number int) (model.Issue, error)
	OlderEvents(ctx context.Context, repo string, number int, before string) (model.Timeline, error)
	File(ctx context.Context, url string) (github.File, error)
	Write(ctx context.Context, repo string, number int, w model.Write) (model.Issue, error)
	Options(ctx context.Context, repo, kind, q string) ([]model.Option, error)
	FindIssues(ctx context.Context, repo, q string) ([]model.Ref, error)
	Source(ctx context.Context, id string) (string, error)
	Markdown(ctx context.Context, repo, text string) (string, error)
	Pull(ctx context.Context, repo string, number int) (model.Pull, error)
	WritePull(ctx context.Context, repo string, number int, w model.Write) (model.Pull, error)
	Head(ctx context.Context, repo string, number int) (string, error)
	Threads(ctx context.Context, repo string, number int) (model.ReviewThreads, error)
	Commits(ctx context.Context, repo string, number int) (model.Commits, error)
	Viewed(ctx context.Context, repo string, number int) ([]string, error)
	SetViewed(ctx context.Context, id, path string, viewed bool) error
	Diff(ctx context.Context, repo, base, head string) ([]diff.File, error)
}

// Store is where the Syncer keeps what it read.
type Store interface {
	Viewer() (model.Viewer, time.Time, bool, error)
	PutViewer(v model.Viewer, at time.Time) error
	ListPages(list string) ([]store.ListPage, error)
	ListMembers(list string) ([]store.Member, error)
	PutListPage(list string, p store.ListPage, start int, items []model.Item) ([]string, error)
	Statuses(ids []string) (map[string]store.Status, error)
	PutStatuses(sts []model.PRStatus, at time.Time) error
	Cards(repos []string) (map[string]store.Card, error)
	PutCard(c store.Card) (bool, error)
	RepoSync() (store.RepoSync, bool, error)
	PutRepos(r store.RepoSync, repos []model.Repo) error
	Repos() ([]model.Repo, error)
	ItemRepos() ([]string, error)
	Contributed() ([]string, time.Time, bool, error)
	PutContributed(repos []string, at time.Time) error
	Issue(key string) (model.Issue, time.Time, bool, error)
	PutIssue(is model.Issue, at time.Time) (bool, error)
	PutItem(it model.Item) ([]string, error)
	Pull(key string) (model.Pull, time.Time, bool, error)
	PutPull(p model.Pull, at time.Time) error
	Threads(key string) (model.ReviewThreads, time.Time, bool, error)
	PutThreads(key string, t model.ReviewThreads, at time.Time) error
	Diff(key, base, head string) (model.Diff, bool, error)
	DiffPatch(key, base, head string, i int) ([]byte, bool, error)
	PutDiff(key string, d model.Diff, patches [][]byte, at time.Time) error
}

// Publisher tells the open pages that something changed: its kind, and
// which one of the kind, when there are many.
type Publisher interface {
	Publish(kind, key string)
}

// Kinds of change the pages are told of.
const (
	ChangedViewer = "viewer"
	// ChangedList comes with the list's query as its key.
	ChangedList = "list"
	// ChangedHome is the cards of the home page.
	ChangedHome = "home"
	// ChangedRepos is the repository list, as a page of it is read.
	ChangedRepos = "repos"
	// ChangedIssue comes with the issue's owner/name#number as its key.
	ChangedIssue = "issue"
	// ChangedThreads comes with the pull request's owner/name#number.
	ChangedThreads = "threads"
)

// ViewerTTL is how long the viewer read is used before it is read again in
// the background: who gh is logged in as seldom changes.
const ViewerTTL = time.Hour

// Syncer reads GitHub for the pages.
type Syncer struct {
	gh    GitHub
	store Store
	pub   Publisher
	sched *sched.Scheduler
	log   *slog.Logger
	now   func() time.Time
	// base is the server's context: what is read in the background ends
	// with it, not with the request that asked.
	base context.Context

	// SearchOnly are the owners whose repositories are not kept but
	// searched on GitHub. Set before the Syncer is used.
	SearchOnly []string

	mu     sync.Mutex
	flight map[string]*call
	// reposFailed is when reading the repository list last failed.
	reposFailed time.Time
	// written is when each issue was last written, by key: a read begun
	// before is older than what the write answered, and is not kept.
	written map[string]time.Time
	// options are the pickers' options read, by repository, kind and q.
	options map[string]heldOptions
	// counts are how many items matched each query, when read.
	counts map[string]heldCount
	// commits are pull requests' commits read lately, by IssueKey
	commits map[string]heldCommits
}

type call struct {
	done chan struct{}
	err  error
}

// New returns a Syncer. Reads in the background end when base does.
func New(base context.Context, gh GitHub, store Store, pub Publisher, s *sched.Scheduler, log *slog.Logger) *Syncer {
	return &Syncer{gh: gh, store: store, pub: pub, sched: s, log: log, now: time.Now, base: base, flight: map[string]*call{},
		written: map[string]time.Time{}, options: map[string]heldOptions{}, counts: map[string]heldCount{}, commits: map[string]heldCommits{}}
}

// once runs f for key, unless it runs already: then it waits for that run
// and returns its error. So a page opened twice reads GitHub once.
func (s *Syncer) once(ctx context.Context, key string, f func() error) error {
	s.mu.Lock()
	if c, ok := s.flight[key]; ok {
		s.mu.Unlock()
		select {
		case <-c.done:
			return c.err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	c := &call{done: make(chan struct{})}
	s.flight[key] = c
	s.mu.Unlock()
	c.err = f()
	s.mu.Lock()
	delete(s.flight, key)
	s.mu.Unlock()
	close(c.done)
	return c.err
}

// running says whether a read of key runs.
func (s *Syncer) running(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.flight[key]
	return ok
}

// background runs f with the server's context, at background priority,
// unless the same key runs already. what names it in the log: never the
// key, which may hold what the user typed.
func (s *Syncer) background(key, what string, f func(ctx context.Context) error) {
	go func() {
		ctx := sched.WithPriority(s.base, sched.Background)
		if err := s.once(ctx, key, func() error { return f(ctx) }); err != nil && s.base.Err() == nil {
			s.log.Debug("background read failed", "what", what, logging.KeyErr, err.Error())
		}
	}()
}

// Viewer is the user gh is logged in as. What cache.db holds is returned at
// once; when it is older than ViewerTTL it is read again in the background,
// and the pages are told if it changed. With nothing held, it is read now,
// with ctx's priority.
func (s *Syncer) Viewer(ctx context.Context) (model.Viewer, error) {
	v, at, ok, err := s.store.Viewer()
	if err != nil {
		s.log.Warn("read the viewer from the cache", logging.KeyErr, err.Error())
		ok = false
	}
	if ok {
		if s.now().Sub(at) >= ViewerTTL {
			s.background("viewer", "viewer", func(ctx context.Context) error {
				_, err := s.readViewer(ctx, v)
				return err
			})
		}
		return v, nil
	}
	var got model.Viewer
	err = s.once(ctx, "viewer", func() error {
		var err error
		got, err = s.readViewer(ctx, model.Viewer{})
		return err
	})
	if err != nil {
		return model.Viewer{}, err
	}
	if got.IsZero() {
		// Another request read it; take what it kept
		got, _, _, err = s.store.Viewer()
	}
	return got, err
}

// readViewer reads the viewer from GitHub, keeps it, and tells the pages
// when it differs from was.
func (s *Syncer) readViewer(ctx context.Context, was model.Viewer) (model.Viewer, error) {
	v, err := s.gh.Viewer(ctx)
	if err != nil {
		return model.Viewer{}, err
	}
	if err := s.store.PutViewer(v, s.now()); err != nil {
		return model.Viewer{}, err
	}
	if !was.IsZero() && !v.Equal(was) {
		s.pub.Publish(ChangedViewer, "")
	}
	return v, nil
}

// RateLimit is what the Scheduler knows of GitHub's limits. Before any
// response has told it, both APIs' limits are read from GitHub, which
// spends no points.
func (s *Syncer) RateLimit(ctx context.Context) (sched.Status, error) {
	if st := s.sched.Status(); st.GraphQL.Known && st.REST.Known {
		return st, nil
	}
	if err := s.once(ctx, "ratelimit", func() error { return s.gh.RateLimit(ctx) }); err != nil {
		return s.sched.Status(), err
	}
	return s.sched.Status(), nil
}
