package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/babarot/gh-site/internal/model"
)

func TestInboxAndOutdate(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	at := time.Unix(1_800_000_000, 0)
	in := model.Inbox{ETag: "Tue, 01 Jan 2030 00:00:00 GMT", Notifications: []model.Notification{{ID: "1", Repo: "octo-org/tool", Number: 3, Kind: "Issue", Unread: true}}}
	if err := s.PutInbox(in, at); err != nil {
		t.Fatal(err)
	}
	got, when, ok, err := s.Inbox()
	if err != nil || !ok || !when.Equal(at) || got.ETag != in.ETag || got.Notifications[0].ID != "1" {
		t.Fatalf("%+v %v %v %v", got, when, ok, err)
	}
	is := model.Issue{Item: model.Item{Repo: "octo-org/tool", Number: 3, UpdatedAt: at}}
	if _, err := s.PutIssue(is, at); err != nil {
		t.Fatal(err)
	}
	// a notification of no later change leaves it be
	if old, err := s.Outdate("octo-org/tool#3", at); err != nil || old {
		t.Errorf("%v %v", old, err)
	}
	if old, err := s.Outdate("octo-org/tool#3", at.Add(time.Minute)); err != nil || !old {
		t.Errorf("%v %v", old, err)
	}
	if _, fetched, _, _ := s.Issue("octo-org/tool#3"); !fetched.Equal(time.Unix(0, 0)) {
		t.Errorf("still fetched at %v", fetched)
	}
	if old, _ := s.Outdate("octo-org/tool#9", at); old {
		t.Error("one not kept was outdated")
	}
}
