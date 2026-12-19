package syncer

import (
	"context"
	"errors"
	"fmt"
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
)

// fakeHome is a made-up GitHub of repositories: cards, a repository list of
// n in pages of 2, and failures when told.
type fakeHome struct {
	fakeGitHub
	mu     sync.Mutex
	cards  [][]string
	pages  []string
	n      int
	failAt string
	issues int
}

func (g *fakeHome) Cards(_ context.Context, repos []string, n int) ([]github.Card, int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.cards = append(g.cards, repos)
	var out []github.Card
	for _, r := range repos {
		c := github.Card{Repo: r, Found: r != "octo-org/gone", Issues: g.issues, PRs: 1}
		for i := range n {
			c.Items = append(c.Items, model.Item{ID: fmt.Sprintf("%s#%d", r, i), Repo: r, Number: i, UpdatedAt: time.Unix(1_800_000_000, 0)})
		}
		if !c.Found {
			c.Items, c.Issues, c.PRs = nil, 0, 0
		}
		out = append(out, c)
	}
	return out, 1, nil
}

func (g *fakeHome) Repos(_ context.Context, after string) (github.RepoPage, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pages = append(g.pages, after)
	if after != "" && after == g.failAt {
		return github.RepoPage{}, fmt.Errorf("read: %w", sched.ErrHeld)
	}
	from := 0
	if after != "" {
		from, _ = strconv.Atoi(strings.TrimPrefix(after, "c"))
	}
	p := github.RepoPage{Total: g.n}
	for i := from; i < min(g.n, from+2); i++ {
		owner := "octocat"
		if i%2 == 1 {
			owner = "big-org"
		}
		p.Repos = append(p.Repos, model.Repo{ID: fmt.Sprintf("R_%d", i), Name: fmt.Sprintf("%s/repo%d", owner, i)})
	}
	if from+2 < g.n {
		p.Next = fmt.Sprintf("c%d", from+2)
	}
	return p, nil
}

func (g *fakeHome) Contributed(context.Context) ([]string, error) {
	return []string{"octo-org/committed"}, nil
}

func (g *fakeHome) SearchRepos(_ context.Context, q string) ([]model.Repo, error) {
	if !strings.Contains(q, "user:big-org") {
		return nil, errors.New("searched without the owner")
	}
	return []model.Repo{{ID: "R_x", Name: "big-org/found-on-github"}}, nil
}

func (g *fakeHome) asked() [][]string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.cards)
}

func TestHomeReadsAllCardsInOneQuery(t *testing.T) {
	g := &fakeHome{issues: 4}
	p := make(pub, 8)
	s, c := newListSyncer(t, nil, p, logging.Discard())
	s.gh = g
	favs := []string{"octo-org/tool", "octo-org/gone", "octocat/hello"}
	home, err := s.Home(context.Background(), favs, 3)
	if err != nil {
		t.Fatal(err)
	}
	if a := g.asked(); len(a) != 1 || len(a[0]) != 3 {
		t.Fatalf("asked %v", a)
	}
	if len(home.Cards) != 3 || home.Cards[0].Issues != 4 || len(home.Cards[0].Items) != 3 || home.Cards[1].Found || home.Refreshing {
		t.Errorf("home %+v", home)
	}
	// held: nothing is read
	if _, err := s.Home(context.Background(), favs, 3); err != nil || len(g.asked()) != 1 {
		t.Errorf("read again within the minute: %v", g.asked())
	}
	// fewer items: from what is held
	if h, _ := s.Home(context.Background(), favs, 2); len(h.Cards[0].Items) != 2 || len(g.asked()) != 1 {
		t.Errorf("fewer items read again: %v", g.asked())
	}
	// a new favorite: only it is read now
	if _, err := s.Home(context.Background(), append(favs, "octocat/new"), 3); err != nil {
		t.Fatal(err)
	}
	if a := g.asked(); len(a) != 2 || !slices.Equal(a[1], []string{"octocat/new"}) {
		t.Errorf("asked %v", a)
	}
	// old: read again in the background, in one query, and the pages told
	c.add(ListTTL)
	g.mu.Lock()
	g.issues = 5
	g.mu.Unlock()
	h, err := s.Home(context.Background(), favs, 3)
	if err != nil || !h.Refreshing {
		t.Fatalf("old home: %+v %v", h.Refreshing, err)
	}
	if k := <-p; k != ChangedHome {
		t.Errorf("told %q", k)
	}
	if a := g.asked(); len(a) != 3 || len(a[2]) != 3 {
		t.Errorf("asked %v", a)
	}
}

func TestReposAreReadInTheBackgroundAndResumed(t *testing.T) {
	g := &fakeHome{n: 7, failAt: "c4"}
	p := make(pub, 32)
	s, c := newListSyncer(t, nil, p, logging.Discard())
	s.gh = g
	s.SearchOnly = []string{"big-org"}
	r, err := s.Repos()
	if err != nil || !r.Reading {
		t.Fatalf("first: %+v %v", r, err)
	}
	// usable while it reads: what was read so far is there
	waitFor(t, func() bool { r, _ = s.Repos(); return len(r.Repos) == 2 && !s.running("repos") })
	if r.Done != 4 || r.Total != 7 || !r.Finished.IsZero() {
		t.Errorf("stopped at %+v", r)
	}
	// big-org's are not kept
	for _, x := range r.Repos {
		if strings.HasPrefix(x.Name, "big-org/") {
			t.Errorf("kept %s", x.Name)
		}
	}
	// not started again at once after it stopped
	if r, _ := s.Repos(); r.Reading {
		t.Error("started again at once")
	}
	// a while later it goes on from where it stopped
	g.mu.Lock()
	g.failAt = ""
	g.mu.Unlock()
	c.add(retryRepos)
	if _, err := s.Repos(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { r, _ = s.Repos(); return !r.Finished.IsZero() })
	if len(r.Repos) != 4 || r.Done != 7 {
		t.Errorf("finished %+v", r)
	}
	if want := []string{"", "c2", "c4", "c4", "c6"}; !slices.Equal(g.pages, want) {
		t.Errorf("read after %q, want %q", g.pages, want)
	}
	active, _ := s.Active(10)
	if !slices.Equal(active, []string{"octo-org/committed"}) {
		t.Errorf("active %v", active)
	}
	// read again only after a day
	if r, _ := s.Repos(); r.Reading {
		t.Error("read again at once")
	}
	c.add(ReposTTL)
	if r, _ := s.Repos(); !r.Reading {
		t.Error("not read again after a day")
	}
	waitFor(t, func() bool { return !s.running("repos") })
}

func TestFindRepos(t *testing.T) {
	g := &fakeHome{n: 6}
	s, _ := newListSyncer(t, nil, make(pub, 32), logging.Discard())
	s.gh = g
	if _, err := s.Repos(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { r, _ := s.Repos(); return !r.Finished.IsZero() })
	got, err := s.FindRepos(context.Background(), "repo3", 10)
	if err != nil || len(got) != 1 || got[0].Name != "big-org/repo3" {
		t.Errorf("found %v %v", got, err)
	}
	got, _ = s.FindRepos(context.Background(), "oc rp", 10)
	if len(got) != 3 {
		t.Errorf("octocat's by letters: %v", got)
	}
	s.SearchOnly = []string{"big-org"}
	got, err = s.FindRepos(context.Background(), "found", 10)
	if err != nil || len(got) != 1 || got[0].Name != "big-org/found-on-github" {
		t.Errorf("searched on GitHub: %v %v", got, err)
	}
}

func TestMatch(t *testing.T) {
	order := []string{"octo-org/tool", "octo-org/toolkit", "octo-org/my-tool", "octo-org/tidy-ools"}
	var scores []int
	for _, n := range order {
		scores = append(scores, Match(n, "tool"))
	}
	if !slices.IsSortedFunc(scores, func(a, b int) int { return b - a }) || scores[3] == 0 {
		t.Errorf("scores %v", scores)
	}
	if Match("octo-org/tool", "zzz") != 0 || Match("octo-org/tool", "tool zzz") != 0 {
		t.Error("matched what is not there")
	}
	// letters in order count within the name, close together
	if Match("octo-org/design-thumbnail-generator", "enhan") != 0 || Match("enhan-org/x", "enhn") != 0 || Match("octo-org/enhancd", "enhcd") == 0 {
		t.Error("letters in order")
	}
}
