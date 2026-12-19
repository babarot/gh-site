package store

import (
	"testing"
	"time"

	"github.com/babarot/gh-site/internal/model"
)

func TestIssues(t *testing.T) {
	s := openTemp(t)
	at := time.Unix(1_800_000_000, 0)
	is := model.Issue{Item: model.Item{ID: "I_1", Repo: "octo-org/tool", Number: 12, Title: "Crash", UpdatedAt: at}, BodyHTML: "<p>x</p>",
		Timeline: model.Timeline{Total: 1, Events: []model.Event{{ID: "IC_1", Kind: "IssueComment", Actor: "hubot", At: at}}}}
	if _, _, ok, _ := s.Issue("octo-org/tool#12"); ok {
		t.Fatal("kept before it was put")
	}
	if changed, err := s.PutIssue(is, at); err != nil || !changed {
		t.Fatalf("first: %v %v", changed, err)
	}
	if changed, _ := s.PutIssue(is, at.Add(time.Minute)); changed {
		t.Error("the same issue changed")
	}
	got, when, ok, err := s.Issue("OCTO-ORG/tool#12")
	if err != nil || !ok || !when.Equal(at.Add(time.Minute)) || got.Timeline.Events[0].Actor != "hubot" || got.BodyHTML != "<p>x</p>" {
		t.Errorf("issue %+v %v %v %v", got, when, ok, err)
	}
	is.Title = "Crash on start"
	if changed, _ := s.PutIssue(is, at); !changed {
		t.Error("a new title is no change")
	}
}

func TestPutItem(t *testing.T) {
	s := openTemp(t)
	at := time.Unix(1_800_000_000, 0)
	it := model.Item{ID: "I_1", Repo: "octo-org/tool", Number: 12, State: "OPEN", Title: "Crash", CreatedAt: at, UpdatedAt: at}
	if lists, err := s.PutItem(it); err != nil || lists != nil {
		t.Fatalf("an item no list holds: %v %v", lists, err)
	}
	for _, l := range []string{"is:open", "author:@me"} {
		if _, err := s.PutListPage(l, ListPage{FetchedAt: at}, 0, []model.Item{it}); err != nil {
			t.Fatal(err)
		}
	}
	it.State, it.UpdatedAt = "CLOSED", at.Add(time.Minute)
	lists, err := s.PutItem(it)
	if err != nil || len(lists) != 2 || lists[0] != "author:@me" {
		t.Fatalf("lists %v %v", lists, err)
	}
	ms, _ := s.ListMembers("is:open")
	if ms[0].Item.State != "CLOSED" {
		t.Errorf("held %+v", ms[0].Item)
	}
	// an older answer does not undo a newer one
	it.State, it.UpdatedAt = "OPEN", at
	if lists, _ := s.PutItem(it); lists != nil {
		t.Errorf("older answer kept: %v", lists)
	}
}
