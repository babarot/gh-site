package store

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/babarot/gh-site/internal/model"
)

func openTemp(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// items makes n made-up items numbered from first, updated at day.
func items(first, n, day int) []model.Item {
	var out []model.Item
	for i := range n {
		num := first + i
		out = append(out, model.Item{ID: fmt.Sprintf("I_%d", num), Repo: "octo-org/tool", Number: num, State: model.StateOpen,
			Title: fmt.Sprintf("Item %d", num), Author: "octocat", Labels: []model.Label{{Name: "bug", Color: "d73a4a"}},
			CreatedAt: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC), UpdatedAt: time.Date(2030, 1, day, 0, 0, 0, 0, time.UTC)})
	}
	return out
}

func ids(ms []Member) []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.Item.ID)
	}
	return out
}

func TestListPages(t *testing.T) {
	s := openTemp(t)
	at := time.Unix(1_800_000_000, 0)
	changed, err := s.PutListPage("q", ListPage{Page: 1, Next: "c1", Total: 5, FetchedAt: at}, 0, items(1, 3, 1))
	if err != nil || len(changed) != 3 {
		t.Fatalf("first page: %v, %v", changed, err)
	}
	// a bot's picture is kept with the item it wrote
	page2 := items(4, 2, 1)
	page2[1].Author, page2[1].AuthorAvatarURL = "hubot", "https://avatars.githubusercontent.com/in/1?s=80&v=4"
	if _, err := s.PutListPage("q", ListPage{Page: 2, After: "c1", Total: 5, FetchedAt: at}, 3, page2); err != nil {
		t.Fatal(err)
	}
	ms, err := s.ListMembers("q")
	if err != nil || !slices.Equal(ids(ms), []string{"I_1", "I_2", "I_3", "I_4", "I_5"}) || ms[4].Pos != 4 {
		t.Fatalf("members %v, %v", ids(ms), err)
	}
	if it := ms[0].Item; it.Labels[0].Color != "d73a4a" || len(it.Assignees) != 0 || !it.UpdatedAt.Equal(time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("item %+v", it)
	}
	if it := ms[4].Item; it.Author != "hubot" || it.AuthorAvatarURL != "https://avatars.githubusercontent.com/in/1?s=80&v=4" || ms[0].Item.AuthorAvatarURL != "" {
		t.Errorf("bot's picture %+v", it)
	}

	// The first page read again: I_2 changed and I_9 came in; I_3 left the
	// list. Unchanged I_1 is not written again.
	page1 := append(items(1, 1, 1), items(2, 1, 5)...)
	page1 = append(page1, items(9, 1, 5)...)
	changed, err = s.PutListPage("q", ListPage{Page: 1, Next: "c1", Total: 5, FetchedAt: at.Add(time.Minute)}, 0, page1)
	if err != nil || !slices.Equal(changed, []string{"I_2", "I_9"}) {
		t.Errorf("changed %v, %v", changed, err)
	}
	ms, _ = s.ListMembers("q")
	if !slices.Equal(ids(ms), []string{"I_1", "I_2", "I_9", "I_4", "I_5"}) {
		t.Errorf("members %v", ids(ms))
	}
	pages, _ := s.ListPages("q")
	if len(pages) != 2 || !pages[0].FetchedAt.Equal(at.Add(time.Minute)) || pages[1].After != "c1" {
		t.Errorf("pages %+v", pages)
	}

	// The list shrank to one page: what was after it goes
	if _, err := s.PutListPage("q", ListPage{Page: 1, Total: 2, FetchedAt: at.Add(2 * time.Minute)}, 0, items(1, 2, 5)); err != nil {
		t.Fatal(err)
	}
	ms, _ = s.ListMembers("q")
	pages, _ = s.ListPages("q")
	if !slices.Equal(ids(ms), []string{"I_1", "I_2"}) || len(pages) != 1 {
		t.Errorf("members %v, pages %+v", ids(ms), pages)
	}
	// Another list is its own
	if ms, _ := s.ListMembers("other"); len(ms) != 0 {
		t.Errorf("another list has %v", ids(ms))
	}
}

func TestStatusesGoWhenTheItemChanges(t *testing.T) {
	s := openTemp(t)
	at := time.Unix(1_800_000_000, 0)
	if _, err := s.PutListPage("q", ListPage{Page: 1, FetchedAt: at}, 0, items(1, 2, 1)); err != nil {
		t.Fatal(err)
	}
	if err := s.PutStatuses([]model.PRStatus{{ID: "I_1", Checks: "SUCCESS"}, {ID: "I_2", Checks: "FAILURE", Review: "APPROVED", HeadOID: "abc", Additions: 25, Deletions: 1}}, at); err != nil {
		t.Fatal(err)
	}
	st, err := s.Statuses([]string{"I_1", "I_2", "I_3"})
	if err != nil || len(st) != 2 || st["I_2"].Review != "APPROVED" || st["I_2"].Additions != 25 || st["I_2"].Deletions != 1 || !st["I_2"].FetchedAt.Equal(at) {
		t.Fatalf("statuses %+v, %v", st, err)
	}
	page := append(items(1, 1, 1), items(2, 1, 9)...)
	if _, err := s.PutListPage("q", ListPage{Page: 1, FetchedAt: at}, 0, page); err != nil {
		t.Fatal(err)
	}
	st, _ = s.Statuses([]string{"I_1", "I_2"})
	if _, ok := st["I_2"]; ok || st["I_1"].Checks != "SUCCESS" {
		t.Errorf("after I_2 changed: %+v", st)
	}
}
