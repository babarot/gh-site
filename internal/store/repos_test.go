package store

import (
	"slices"
	"testing"
	"time"

	"github.com/babarot/gh-site/internal/model"
)

func names(rs []model.Repo) []string {
	var out []string
	for _, r := range rs {
		out = append(out, r.Name)
	}
	return out
}

func TestReposOfAFinishedReadReplaceTheOld(t *testing.T) {
	s := openTemp(t)
	at := time.Unix(1_800_000_000, 0)
	old := []model.Repo{{ID: "R_1", Name: "octo-org/tool"}, {ID: "R_2", Name: "octo-org/gone"}, {ID: "R_3", Name: "octocat/hello", PushedAt: at}}
	if err := s.PutRepos(RepoSync{Gen: 1, Done: 3, Total: 3, Started: at, Finished: at}, old); err != nil {
		t.Fatal(err)
	}
	// The next read: page 1 of 2, R_1 renamed, R_2 gone
	r := RepoSync{Gen: 2, Next: "c1", Done: 1, Total: 2, Started: at}
	if err := s.PutRepos(r, []model.Repo{{ID: "R_1", Name: "octo-org/tool2"}}); err != nil {
		t.Fatal(err)
	}
	rs, _ := s.Repos()
	if got := names(rs); !slices.Equal(got, []string{"octocat/hello", "octo-org/gone", "octo-org/tool2"}) {
		t.Errorf("while reading: %v", got)
	}
	got, ok, err := s.RepoSync()
	if err != nil || !ok || got.Next != "c1" || !got.Finished.IsZero() {
		t.Errorf("sync %+v %v %v", got, ok, err)
	}
	r.Next, r.Done, r.Finished = "", 2, at.Add(time.Minute)
	if err := s.PutRepos(r, []model.Repo{{ID: "R_3", Name: "octocat/hello"}}); err != nil {
		t.Fatal(err)
	}
	rs, _ = s.Repos()
	if got := names(rs); !slices.Equal(got, []string{"octo-org/tool2", "octocat/hello"}) {
		t.Errorf("after: %v", got)
	}
}

func TestCards(t *testing.T) {
	s := openTemp(t)
	at := time.Unix(1_800_000_000, 0)
	c := Card{Repo: "octo-org/tool", Found: true, Issues: 4, PRs: 2, Items: items(1, 2, 1), Asked: 3, FetchedAt: at}
	if changed, err := s.PutCard(c); err != nil || !changed {
		t.Fatalf("first: %v %v", changed, err)
	}
	if changed, err := s.PutCard(c); err != nil || changed {
		t.Errorf("again, the same: %v %v", changed, err)
	}
	c.Issues = 5
	if changed, _ := s.PutCard(c); !changed {
		t.Error("a count changed but not the card")
	}
	got, err := s.Cards([]string{"octo-org/tool", "octo-org/none"})
	if err != nil || len(got) != 1 || got["octo-org/tool"].Issues != 5 || len(got["octo-org/tool"].Items) != 2 || got["octo-org/tool"].Asked != 3 {
		t.Errorf("cards %+v %v", got, err)
	}
	if rs, _ := s.ItemRepos(); !slices.Equal(rs, []string{"octo-org/tool"}) {
		t.Errorf("item repos %v", rs)
	}
}

func TestContributed(t *testing.T) {
	s := openTemp(t)
	if _, _, ok, _ := s.Contributed(); ok {
		t.Error("read before it was")
	}
	at := time.Unix(1_800_000_000, 0)
	if err := s.PutContributed(nil, at); err != nil {
		t.Fatal(err)
	}
	if rs, got, ok, err := s.Contributed(); err != nil || !ok || len(rs) != 0 || !got.Equal(at) {
		t.Errorf("none: %v %v %v %v", rs, got, ok, err)
	}
	if err := s.PutContributed([]string{"octo-org/tool", "octocat/hello"}, at); err != nil {
		t.Fatal(err)
	}
	if rs, _, _, _ := s.Contributed(); !slices.Equal(rs, []string{"octo-org/tool", "octocat/hello"}) {
		t.Errorf("contributed %v", rs)
	}
}
