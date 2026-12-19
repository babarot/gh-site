package syncer

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/babarot/gh-site/internal/diff"
	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/model"
	"github.com/babarot/gh-site/internal/sched"
)

// fakePulls is a made-up GitHub with one pull request, whose head moves
// when push is called.
type fakePulls struct {
	fakeGitHub
	mu       sync.Mutex
	head     string
	base     string
	compared []string
	writes   []string
	refuse   error
	pushAt   string

	threadReads int
	commitReads int
}

func (g *fakePulls) Commits(context.Context, string, int) (model.Commits, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.commitReads++
	return model.Commits{Commits: []model.Commit{{OID: g.head, Headline: "Add a timeout"}}, Total: 1}, nil
}

func (g *fakePulls) Threads(context.Context, string, int) (model.ReviewThreads, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.threadReads++
	return model.ReviewThreads{Threads: []model.Thread{}, Pending: &model.PendingReview{ID: "PRR_1", Commit: g.head}}, nil
}

func (g *fakePulls) Head(context.Context, string, int) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.head, nil
}

func (g *fakePulls) WritePull(ctx context.Context, repo string, n int, w model.Write) (model.Pull, error) {
	g.mu.Lock()
	g.writes = append(g.writes, w.Op)
	refuse := g.refuse
	if g.pushAt != "" {
		// pushed after the head was read, before the write was made
		g.head, g.pushAt = g.pushAt, ""
	}
	g.mu.Unlock()
	if refuse != nil {
		return model.Pull{}, refuse
	}
	return g.Pull(ctx, repo, n)
}

func (g *fakePulls) Pull(_ context.Context, repo string, n int) (model.Pull, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	base := g.base
	if base == "" {
		base = "main"
	}
	return model.Pull{Item: model.Item{ID: "PR_1", Repo: repo, Number: n, PR: true}, HeadOID: g.head, DiffBase: base}, nil
}

func (g *fakePulls) Diff(_ context.Context, _, base, head string) ([]diff.File, error) {
	g.mu.Lock()
	g.compared = append(g.compared, base+"..."+head)
	g.mu.Unlock()
	// what the diff says depends on the commit asked for only
	return diff.Split(fmt.Appendf(nil, "diff --git a/main.go b/main.go\n--- a/main.go\n+++ b/main.go\n@@ -1 +1 @@\n-old\n+at %s\n", head)), nil
}

func (g *fakePulls) push(head string) {
	g.mu.Lock()
	g.head = head
	g.mu.Unlock()
}

func TestDiffStaysAtTheHeadSeen(t *testing.T) {
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	g := &fakePulls{head: a}
	s, c := newListSyncer(t, nil, make(pub, 8), logging.Discard())
	s.gh = g
	ctx := context.Background()
	d, err := s.Diff(ctx, "octo-org/tool", 7, "")
	if err != nil || d.Head != a || len(d.Files) != 1 {
		t.Fatalf("%+v %v", d, err)
	}
	// pushed after the diff was read, and the pull request read again
	g.push(b)
	c.add(DetailTTL)
	if _, err := s.readPull(ctx, "octo-org/tool", 7); err != nil {
		t.Fatal(err)
	}
	f, err := s.DiffFile(ctx, "octo-org/tool", 7, "main", a, 0)
	if err != nil || f.Hunks[0].Lines[1].Text != "at "+a {
		t.Fatalf("%+v %v", f, err)
	}
	// the new head's diff is its own, read when asked for, on a new base
	g.mu.Lock()
	g.base = "release"
	g.mu.Unlock()
	if _, err := s.readPull(ctx, "octo-org/tool", 7); err != nil {
		t.Fatal(err)
	}
	if f, err := s.DiffFile(ctx, "octo-org/tool", 7, "release", b, 0); err != nil || f.Hunks[0].Lines[1].Text != "at "+b {
		t.Fatalf("%+v %v", f, err)
	}
	// the head seen first is still kept, for the page that shows it
	f, err = s.DiffFile(ctx, "octo-org/tool", 7, "main", a, 0)
	if err != nil || f.Hunks[0].Lines[1].Text != "at "+a {
		t.Fatalf("%+v %v", f, err)
	}
	// let go after more pushes, it is read again by the commits it was
	// read with, not the pull request's base now
	for _, h := range []string{strings.Repeat("c", 40), strings.Repeat("d", 40)} {
		if _, err := s.DiffFile(ctx, "octo-org/tool", 7, "release", h, 0); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok, _ := s.store.Diff("octo-org/tool#7", "main", a); ok {
		t.Fatal("the first head is still kept")
	}
	f, err = s.DiffFile(ctx, "octo-org/tool", 7, "main", a, 0)
	if err != nil || f.Hunks[0].Lines[1].Text != "at "+a {
		t.Fatalf("%+v %v", f, err)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	want := []string{"main..." + a, "release..." + b, "release..." + strings.Repeat("c", 40), "release..." + strings.Repeat("d", 40), "main..." + a}
	if fmt.Sprint(g.compared) != fmt.Sprint(want) {
		t.Errorf("compared %v", g.compared)
	}
}

func TestDiffFileOutOfRange(t *testing.T) {
	g := &fakePulls{head: strings.Repeat("a", 40)}
	s, _ := newListSyncer(t, nil, make(pub, 8), logging.Discard())
	s.gh = g
	if _, err := s.DiffFile(context.Background(), "octo-org/tool", 7, "main", strings.Repeat("a", 40), 3); !errors.Is(err, ErrNoSuchFile) {
		t.Errorf("%v", err)
	}
}

func TestWritePullHeldWhenTheHeadMoved(t *testing.T) {
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	g := &fakePulls{head: a}
	s, _ := newListSyncer(t, nil, make(pub, 64), logging.Discard())
	s.gh = g
	ctx := context.Background()
	if _, err := s.Pull(ctx, "octo-org/tool", 7); err != nil {
		t.Fatal(err)
	}
	// pushed after the page read it
	g.push(b)
	for _, w := range []model.Write{
		{Op: model.OpReview, ID: "PR_1", Head: a, Event: "APPROVE"},
		{Op: model.OpMerge, ID: "PR_1", Head: a, Method: "SQUASH"},
		{Op: model.OpAutoMerge, ID: "PR_1", Head: a},
		{Op: model.OpThread, ID: "PR_1", Head: a, Path: "main.go", Line: 1, Side: "RIGHT", Body: "Why?"},
	} {
		if _, err := s.WritePull(ctx, "octo-org/tool", 7, w); !errors.Is(err, ErrHeadMoved) {
			t.Errorf("%s: %v", w.Op, err)
		}
	}
	if _, err := s.WritePull(ctx, "octo-org/tool", 7, model.Write{Op: model.OpReview, ID: "PR_1", Event: "APPROVE"}); err == nil {
		t.Error("a review without a head was sent")
	}
	g.mu.Lock()
	sent := slices.Clone(g.writes)
	g.mu.Unlock()
	if len(sent) != 0 {
		t.Fatalf("sent %v", sent)
	}
	// at the head seen, it is sent, and what is kept is read after
	v, err := s.WritePull(ctx, "octo-org/tool", 7, model.Write{Op: model.OpReview, ID: "PR_1", Head: b, Event: "APPROVE"})
	if err != nil || v.Pull.HeadOID != b {
		t.Fatalf("%+v %v", v, err)
	}
	// changes that are not of a commit go whatever the head
	if _, err := s.WritePull(ctx, "octo-org/tool", 7, model.Write{Op: model.OpComment, ID: "PR_1", Body: "hi"}); err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if want := []string{model.OpReview, model.OpComment}; !slices.Equal(g.writes, want) {
		t.Errorf("sent %v, want %v", g.writes, want)
	}
}

func TestWritePullRefusedByGitHubForAPush(t *testing.T) {
	a := strings.Repeat("a", 40)
	// GitHub read the head before the push; its merge did not
	g := &fakePulls{head: a, refuse: &api.GraphQLError{Errors: []api.GraphQLErrorItem{{Message: "Head branch was modified. Review and try the merge again."}}}}
	s, _ := newListSyncer(t, nil, make(pub, 64), logging.Discard())
	s.gh = g
	_, err := s.WritePull(context.Background(), "octo-org/tool", 7, model.Write{Op: model.OpMerge, ID: "PR_1", Head: a})
	if !errors.Is(err, ErrHeadMoved) {
		t.Fatalf("%v", err)
	}
	g.refuse = &api.GraphQLError{Errors: []api.GraphQLErrorItem{{Message: "Pull request is not mergeable"}}}
	if _, err := s.WritePull(context.Background(), "octo-org/tool", 7, model.Write{Op: model.OpMerge, ID: "PR_1", Head: a}); errors.Is(err, ErrHeadMoved) {
		t.Fatalf("%v", err)
	}
}

func TestWritePullSaysAReviewMayCoverAPush(t *testing.T) {
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	g := &fakePulls{head: a, pushAt: b}
	s, _ := newListSyncer(t, nil, make(pub, 64), logging.Discard())
	s.gh = g
	v, err := s.WritePull(context.Background(), "octo-org/tool", 7, model.Write{Op: model.OpReview, ID: "PR_1", Head: a, Event: "APPROVE"})
	if err != nil || !strings.Contains(v.Warning, "New commits were pushed while the review was sent") || v.Pull.HeadOID != b {
		t.Fatalf("%+v %v", v, err)
	}
}

func TestWritePullReadsTheThreadsAgain(t *testing.T) {
	a := strings.Repeat("a", 40)
	g := &fakePulls{head: a}
	ch := make(pub, 64)
	s, _ := newListSyncer(t, nil, ch, logging.Discard())
	s.gh = g
	ctx := context.Background()
	w := model.Write{Op: model.OpThread, ID: "PR_1", Head: a, Path: "main.go", Line: 1, Side: "RIGHT", Body: "Why?"}
	if _, err := s.WritePull(ctx, "octo-org/tool", 7, w); err != nil {
		t.Fatal(err)
	}
	// what the page asks for after the answer is what GitHub has now
	v, err := s.Threads(ctx, "octo-org/tool", 7)
	if err != nil || v.Pending == nil || v.Pending.ID != "PRR_1" {
		t.Fatalf("%+v %v", v, err)
	}
	g.mu.Lock()
	reads := g.threadReads
	g.mu.Unlock()
	if reads != 1 {
		t.Errorf("read %d times", reads)
	}
	// a comment is not of the threads
	if _, err := s.WritePull(ctx, "octo-org/tool", 7, model.Write{Op: model.OpComment, ID: "PR_1", Body: "hi"}); err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.threadReads != 1 {
		t.Errorf("read %d times", g.threadReads)
	}
}

func TestCommitsAreHeldUntilPushedOrOld(t *testing.T) {
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	g := &fakePulls{head: a}
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	s := New(context.Background(), g, memStoreAt(t), make(pub, 8), sched.New(sched.Options{}), logging.Discard())
	s.now = c.now
	ctx := context.Background()
	for range 2 {
		if cs, err := s.Commits(ctx, "octo-org/tool", 7, a); err != nil || len(cs.Commits) != 1 || cs.Commits[0].OID != a {
			t.Fatalf("%+v %v", cs, err)
		}
	}
	if g.commitReads != 1 {
		t.Errorf("held commits read again: %d", g.commitReads)
	}
	// pushed to: the page shows a head the held commits do not end with
	g.head = b
	if cs, _ := s.Commits(ctx, "octo-org/tool", 7, b); g.commitReads != 2 || cs.Commits[0].OID != b {
		t.Errorf("not read again after a push: %d", g.commitReads)
	}
	c.add(CommitsTTL)
	if _, _ = s.Commits(ctx, "octo-org/tool", 7, ""); g.commitReads != 3 {
		t.Errorf("old commits not read again: %d", g.commitReads)
	}
}
