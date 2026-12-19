package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/babarot/gh-site/internal/model"
)

func TestDiffs(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Unix(1_800_000_000, 0)
	put := func(key, head string, at time.Time) {
		d := model.Diff{Head: head, Base: "main", Files: []model.DiffFile{{Path: "a.go"}, {Path: "b.go"}}}
		if err := s.PutDiff(key, d, [][]byte{[]byte("a " + head), []byte("b " + head)}, at); err != nil {
			t.Fatal(err)
		}
	}
	put("octo-org/tool#1", "aaa", now.Add(-8*24*time.Hour))
	put("octo-org/tool#2", "aaa", now.Add(-3*time.Minute))
	put("octo-org/tool#2", "ccc", now.Add(-2*time.Minute))
	put("octo-org/tool#2", "ddd", now.Add(-time.Minute))
	put("octo-org/tool#2", "bbb", now)
	put("octo-org/tool#2", "bbb", now)
	if _, ok, _ := s.Diff("octo-org/tool#1", "main", "aaa"); ok {
		t.Error("an old diff was kept")
	}
	// the latest heads are kept, for pages still showing them
	for head, want := range map[string]bool{"aaa": false, "ccc": true, "ddd": true, "bbb": true} {
		if _, ok, _ := s.Diff("octo-org/tool#2", "main", head); ok != want {
			t.Errorf("%s kept: %v", head, ok)
		}
	}
	d, ok, err := s.Diff("Octo-Org/tool#2", "main", "bbb")
	if err != nil || !ok || d.Base != "main" || len(d.Files) != 2 {
		t.Fatalf("%+v %v %v", d, ok, err)
	}
	if _, ok, _ := s.Diff("octo-org/tool#2", "release", "bbb"); ok {
		t.Error("found against another base")
	}
	p, ok, err := s.DiffPatch("octo-org/tool#2", "main", "bbb", 1)
	if err != nil || !ok || string(p) != "b bbb" {
		t.Errorf("%q %v %v", p, ok, err)
	}
	if _, ok, _ := s.DiffPatch("octo-org/tool#1", "main", "aaa", 0); ok {
		t.Error("an old file was kept")
	}
}

func TestPullAndThreads(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	at := time.Unix(1_800_000_000, 0)
	p := model.Pull{Item: model.Item{ID: "PR_1", Repo: "octo-org/tool", Number: 3, PR: true}, HeadOID: "abc"}
	if err := s.PutPull(p, at); err != nil {
		t.Fatal(err)
	}
	if got, when, ok, err := s.Pull("octo-org/tool#3"); err != nil || !ok || got.HeadOID != "abc" || !when.Equal(at) {
		t.Errorf("%+v %v %v %v", got, when, ok, err)
	}
	rt := model.ReviewThreads{Threads: []model.Thread{{ID: "T_1", Path: "a.go"}}, Total: 1, Pending: &model.PendingReview{ID: "PRR_1", Commit: "abc"}}
	if err := s.PutThreads("octo-org/tool#3", rt, at); err != nil {
		t.Fatal(err)
	}
	if got, _, ok, err := s.Threads("octo-org/tool#3"); err != nil || !ok || got.Total != 1 || got.Threads[0].ID != "T_1" || got.Pending.ID != "PRR_1" {
		t.Errorf("%+v %v %v", got, ok, err)
	}
	if _, _, ok, _ := s.Pull("octo-org/tool#4"); ok {
		t.Error("found one not kept")
	}
}
