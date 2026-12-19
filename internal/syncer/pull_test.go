package syncer

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/babarot/gh-site/internal/diff"
	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/model"
)

// fakePulls is a made-up GitHub with one pull request, whose head moves
// when push is called.
type fakePulls struct {
	fakeGitHub
	mu       sync.Mutex
	head     string
	compared []string
}

func (g *fakePulls) Pull(_ context.Context, repo string, n int) (model.Pull, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return model.Pull{Item: model.Item{ID: "PR_1", Repo: repo, Number: n, PR: true}, HeadOID: g.head, DiffBase: "main"}, nil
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
	f, err := s.DiffFile(ctx, "octo-org/tool", 7, a, 0)
	if err != nil || f.Hunks[0].Lines[1].Text != "at "+a {
		t.Fatalf("%+v %v", f, err)
	}
	// the new head's diff is its own, read when asked for
	if f, err := s.DiffFile(ctx, "octo-org/tool", 7, b, 0); err != nil || f.Hunks[0].Lines[1].Text != "at "+b {
		t.Fatalf("%+v %v", f, err)
	}
	// the head seen first is read again by its commit, not the latest
	f, err = s.DiffFile(ctx, "octo-org/tool", 7, a, 0)
	if err != nil || f.Hunks[0].Lines[1].Text != "at "+a {
		t.Fatalf("%+v %v", f, err)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	want := []string{"main..." + a, "main..." + b, "main..." + a}
	if fmt.Sprint(g.compared) != fmt.Sprint(want) {
		t.Errorf("compared %v", g.compared)
	}
}

func TestDiffFileOutOfRange(t *testing.T) {
	g := &fakePulls{head: strings.Repeat("a", 40)}
	s, _ := newListSyncer(t, nil, make(pub, 8), logging.Discard())
	s.gh = g
	if _, err := s.DiffFile(context.Background(), "octo-org/tool", 7, "", 3); !errors.Is(err, ErrNoSuchFile) {
		t.Errorf("%v", err)
	}
}
