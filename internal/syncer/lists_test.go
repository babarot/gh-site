package syncer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/babarot/gh-site/internal/github"
	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/model"
	"github.com/babarot/gh-site/internal/sched"
	"github.com/babarot/gh-site/internal/store"
)

func openStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func memStoreAt(t *testing.T) *memStore { return &memStore{Store: openStore(t)} }

// fakeSearch is a made-up GitHub with n matching items, item i updated at
// day[i] (1 when not set). Cursors are offsets, as GitHub's are.
type fakeSearch struct {
	fakeGitHub
	mu       sync.Mutex
	n        int
	day      map[int]int
	searches []string
	statuses [][]string
	counted  [][]string
	prio     []sched.Priority
}

func (g *fakeSearch) item(i int) model.Item {
	d := g.day[i]
	if d == 0 {
		d = 1
	}
	return model.Item{ID: fmt.Sprintf("PR_%d", i), Repo: "octo-org/tool", Number: i, PR: true, State: model.StateOpen,
		Title: fmt.Sprintf("Change %d", i), UpdatedAt: time.Date(2030, 1, d, 0, 0, 0, 0, time.UTC)}
}

func (g *fakeSearch) Search(ctx context.Context, q, after string) (github.Page, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.searches = append(g.searches, after)
	g.prio = append(g.prio, sched.PriorityOf(ctx))
	from := 0
	if after != "" {
		from, _ = strconv.Atoi(strings.TrimPrefix(after, "cursor:"))
	}
	p := github.Page{Total: g.n, Cost: 1}
	for i := from; i < min(g.n, from+github.PageSize); i++ {
		p.Items = append(p.Items, g.item(i))
	}
	if from+github.PageSize < g.n {
		p.Next = fmt.Sprintf("cursor:%d", from+github.PageSize)
	}
	return p, nil
}

func (g *fakeSearch) PRStatuses(_ context.Context, ids []string) ([]model.PRStatus, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.statuses = append(g.statuses, ids)
	var out []model.PRStatus
	for _, id := range ids {
		out = append(out, model.PRStatus{ID: id, Checks: "SUCCESS"})
	}
	return out, nil
}

func (g *fakeSearch) Counts(_ context.Context, queries []string) ([]int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.counted = append(g.counted, queries)
	out := make([]int, len(queries))
	for i, q := range queries {
		out[i] = len(q)
	}
	return out, nil
}

func (g *fakeSearch) reads() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.searches)
}

// logBuf is a log a test reads while the syncer writes it.
type logBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func (g *fakeSearch) priority(i int) sched.Priority {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.prio[i]
}

// clock is a time a test moves.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func newListSyncer(t *testing.T, g *fakeSearch, p Publisher, log *slog.Logger) (*Syncer, *clock) {
	t.Helper()
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	s := New(context.Background(), g, memStoreAt(t), p, sched.New(sched.Options{}), log)
	s.now = c.now
	return s, c
}

func rowIDs(l List) []int {
	var out []int
	for _, r := range l.Rows {
		out = append(out, r.Item.Number)
	}
	return out
}

func TestListReadsTheFirstPageOnceAndThenFromTheCache(t *testing.T) {
	g := &fakeSearch{n: 100}
	var logs logBuf
	s, _ := newListSyncer(t, g, make(pub, 8), slog.New(slog.NewTextHandler(&logs, nil)))
	ctx := sched.WithPriority(context.Background(), sched.Visible)
	l, err := s.List(ctx, "is:open org:octo-org", 100, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Rows) != github.PageSize || l.Total != 100 || !l.More || l.Refreshing || g.priority(0) != sched.Visible {
		t.Fatalf("list: %d rows, total %d, more %v, refreshing %v, priority %v", len(l.Rows), l.Total, l.More, l.Refreshing, g.prio)
	}
	// what was read and what it cost is logged, without the query
	if out := logs.String(); !strings.Contains(out, "list page read") || !strings.Contains(out, "cost=1") || strings.Contains(out, "octo-org") {
		t.Errorf("log: %s", out)
	}
	if _, err := s.List(ctx, "is:open org:octo-org", 100, 1); err != nil {
		t.Fatal(err)
	}
	if r := g.reads(); len(r) != 1 {
		t.Errorf("a list read %v ago was read again: %v", ListTTL, r)
	}
}

func TestOldPageIsReadAgainInTheBackground(t *testing.T) {
	g := &fakeSearch{n: 40}
	p := make(pub, 8)
	var logs logBuf
	s, c := newListSyncer(t, g, p, slog.New(slog.NewTextHandler(&logs, nil)))
	if _, err := s.List(context.Background(), "q", 100, 1); err != nil {
		t.Fatal(err)
	}
	c.add(ListTTL)
	// Nothing changed: the page is read again, but no row is written again
	l, err := s.List(context.Background(), "q", 100, 1)
	if err != nil || !l.Refreshing || len(l.Rows) != github.PageSize {
		t.Fatalf("old list: %+v, %v", l.Refreshing, err)
	}
	waitFor(t, func() bool { return len(g.reads()) == 2 })
	waitFor(t, func() bool { return strings.Count(logs.String(), "list page read") == 2 })
	if !strings.Contains(logs.String(), "changed=0") {
		t.Errorf("an unchanged page wrote rows again: %s", logs.String())
	}
	// the pages are told it was read, so they show when
	if k := <-p; k != ChangedList {
		t.Errorf("told %q", k)
	}
	// read again within ListTTL, it is not read from GitHub
	if l, err := s.List(context.Background(), "q", 100, 1); err != nil || l.Refreshing || len(g.reads()) != 2 {
		t.Errorf("read again at once: refreshing %v, %d reads, %v", l.Refreshing, len(g.reads()), err)
	}
	if p := g.priority(1); p != sched.Background {
		t.Errorf("read again at %v", p)
	}
}

func waitFor(t *testing.T, f func() bool) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); !f(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
	}
}

func TestPagesFollowEachOtherUpToTheLimit(t *testing.T) {
	g := &fakeSearch{n: 200}
	s, c := newListSyncer(t, g, make(pub, 8), logging.Discard())
	ctx := context.Background()
	// page 3 before 2 is read: it is page 2 that is read
	if _, err := s.List(ctx, "q", 70, 1); err != nil {
		t.Fatal(err)
	}
	l, err := s.List(ctx, "q", 70, 3)
	if err != nil || len(l.Rows) != 60 {
		t.Fatalf("%d rows, %v", len(l.Rows), err)
	}
	l, err = s.List(ctx, "q", 70, 3)
	if err != nil || len(l.Rows) != 70 || l.More {
		t.Fatalf("%d rows, more %v, %v", len(l.Rows), l.More, err)
	}
	if r := g.reads(); !slices.Equal(r, []string{"", "cursor:30", "cursor:60"}) {
		t.Errorf("read after %v", r)
	}
	// past the limit nothing is read
	if _, err := s.List(ctx, "q", 70, 4); err != nil || len(g.reads()) != 3 {
		t.Errorf("read past the limit: %v, %v", g.reads(), err)
	}
	// page 1 read again: the later pages are shown as not confirmed
	c.add(ListTTL)
	if _, err := s.List(ctx, "q", 70, 1); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return len(g.reads()) == 4 })
	var l2 List
	waitFor(t, func() bool {
		l2, _ = s.List(ctx, "q", 70, 1)
		return !l2.Rows[0].Stale && l2.Rows[github.PageSize].Stale
	})
	if l2.Rows[69].Page != 3 || !l2.Rows[69].Stale {
		t.Errorf("last row %+v", l2.Rows[69])
	}
}

func TestARowThatMovedUpIsShownOnce(t *testing.T) {
	g := &fakeSearch{n: 60}
	s, c := newListSyncer(t, g, make(pub, 8), logging.Discard())
	ctx := context.Background()
	for _, p := range []int{1, 2} {
		if _, err := s.List(ctx, "q", 100, p); err != nil {
			t.Fatal(err)
		}
	}
	// item 40 is updated and moves to the top; page 1 is read again but
	// page 2 is not
	g.mu.Lock()
	g.day = map[int]int{40: 9}
	g.mu.Unlock()
	c.add(ListTTL)
	s.gh = &movedUp{g, 40}
	if _, err := s.List(ctx, "q", 100, 1); err != nil {
		t.Fatal(err)
	}
	var l List
	waitFor(t, func() bool {
		l, _ = s.List(ctx, "q", 100, 1)
		return l.Rows[0].Item.Number == 40
	})
	n := 0
	for _, r := range l.Rows {
		if r.Item.Number == 40 {
			n++
		}
	}
	// item 29, pushed to page 2, shows when page 2 is read again
	if n != 1 || len(l.Rows) != 59 {
		t.Errorf("item 40 shown %d times in %d rows: %v", n, len(l.Rows), rowIDs(l))
	}
}

// movedUp is fakeSearch with one item moved to the top.
type movedUp struct {
	*fakeSearch
	top int
}

func (m *movedUp) Search(ctx context.Context, q, after string) (github.Page, error) {
	p, err := m.fakeSearch.Search(ctx, q, after)
	if after == "" {
		p.Items = append([]model.Item{m.item(m.top)}, p.Items[:len(p.Items)-1]...)
	}
	return p, err
}

func TestStatusesAreReadWhenMissingOrOld(t *testing.T) {
	g := &fakeSearch{}
	s, c := newListSyncer(t, g, make(pub, 8), logging.Discard())
	ctx := context.Background()
	ids := make([]string, 150)
	for i := range ids {
		ids[i] = fmt.Sprintf("PR_%d", i)
	}
	st, err := s.Statuses(ctx, ids)
	if err != nil || len(st) != 150 || st["PR_3"].Checks != "SUCCESS" {
		t.Fatalf("%d statuses, %v", len(st), err)
	}
	if len(g.statuses) != 2 || len(g.statuses[0]) != github.MaxStatuses {
		t.Errorf("read in %d requests", len(g.statuses))
	}
	if _, err := s.Statuses(ctx, ids[:10]); err != nil || len(g.statuses) != 2 {
		t.Errorf("held statuses read again: %v", err)
	}
	c.add(StatusTTL)
	if _, err := s.Statuses(ctx, ids[:10]); err != nil || len(g.statuses) != 3 || len(g.statuses[2]) != 10 {
		t.Errorf("old statuses not read again: %v", err)
	}
}

func TestScoped(t *testing.T) {
	v := model.Viewer{Login: "octocat"}
	for _, tc := range []struct {
		q, scope, want string
		applied, err   bool
	}{
		{"is:open is:pr", "", "is:open is:pr", false, false},
		{"is:open is:pr", "all", "is:open is:pr", false, false},
		{"is:open is:pr", "me", "is:open is:pr user:octocat", true, false},
		{"is:open is:pr", "org:octo-org", "is:open is:pr org:octo-org", true, false},
		{"is:open repo:octo-org/tool", "me", "is:open repo:octo-org/tool", false, false},
		{"is:open User:hubot", "org:octo-org", "is:open User:hubot", false, false},
		{"is:open -user:hubot", "me", "is:open -user:hubot user:octocat", true, false},
		{"is:open", "org:bad name", "", false, true},
		{"is:open", "everything", "", false, true},
	} {
		got, applied, err := Scoped(tc.q, tc.scope, v)
		if got != tc.want || applied != tc.applied || (err != nil) != tc.err {
			t.Errorf("Scoped(%q, %q) = %q, %v, %v", tc.q, tc.scope, got, applied, err)
		}
	}
	if _, _, err := Scoped("is:open", "me", model.Viewer{}); err == nil {
		t.Error("scope me with no viewer")
	}
}

func TestViewsOfOneSearchWithOtherLimits(t *testing.T) {
	g := &fakeSearch{n: 100}
	s, _ := newListSyncer(t, g, make(pub, 8), logging.Discard())
	ctx := context.Background()
	small, err := s.List(ctx, "q", 10, 1)
	if err != nil || len(small.Rows) != 10 || small.More {
		t.Fatalf("limit 10: %d rows, more %v, %v", len(small.Rows), small.More, err)
	}
	large, err := s.List(ctx, "q", 100, 1)
	if err != nil || len(large.Rows) != github.PageSize || !large.More {
		t.Fatalf("limit 100 after 10: %d rows, more %v, %v", len(large.Rows), large.More, err)
	}
	if large, err = s.List(ctx, "q", 100, 2); err != nil || len(large.Rows) != 60 {
		t.Fatalf("limit 100, page 2: %d rows, %v", len(large.Rows), err)
	}
	if small, err = s.List(ctx, "q", 10, 1); err != nil || len(small.Rows) != 10 {
		t.Errorf("limit 10 after 100: %d rows, %v", len(small.Rows), err)
	}
}

// failingSearch fails every search.
type failingSearch struct{ *fakeSearch }

func (failingSearch) Search(context.Context, string, string) (github.Page, error) {
	return github.Page{}, errors.New("connection reset")
}

func TestFailedBackgroundReadDoesNotLogTheQuery(t *testing.T) {
	g := &fakeSearch{n: 10}
	var logs logBuf
	s, c := newListSyncer(t, g, make(pub, 8), slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	if _, err := s.List(context.Background(), "is:open secret-word", 100, 1); err != nil {
		t.Fatal(err)
	}
	s.gh = failingSearch{g}
	c.add(ListTTL)
	if _, err := s.List(context.Background(), "is:open secret-word", 100, 1); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return strings.Contains(logs.String(), "background read failed") })
	if strings.Contains(logs.String(), "secret-word") {
		t.Errorf("the query is in the log: %s", logs.String())
	}
}

func TestCountsAreHeldForAWhile(t *testing.T) {
	g := &fakeSearch{}
	s, c := newListSyncer(t, g, make(pub, 8), logging.Discard())
	ctx := context.Background()
	qs := make([]string, github.MaxCounts+2)
	for i := range qs {
		qs[i] = fmt.Sprintf("is:open label:l%d", i)
	}
	n, err := s.Counts(ctx, qs)
	if err != nil || len(n) != len(qs) || n[qs[0]] != len(qs[0]) {
		t.Fatalf("counts %v, %v", n, err)
	}
	if len(g.counted) != 2 || len(g.counted[0]) != github.MaxCounts {
		t.Fatalf("read in %d queries", len(g.counted))
	}
	if _, err := s.Counts(ctx, qs[:3]); err != nil || len(g.counted) != 2 {
		t.Errorf("held counts read again: %d, %v", len(g.counted), err)
	}
	c.add(CountTTL)
	if _, err := s.Counts(ctx, qs[:3]); err != nil || len(g.counted) != 3 || len(g.counted[2]) != 3 {
		t.Errorf("old counts not read again: %v, %v", g.counted, err)
	}
}
