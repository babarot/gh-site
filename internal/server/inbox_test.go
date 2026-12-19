package server

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/babarot/gh-site/internal/inbox"
	"github.com/babarot/gh-site/internal/model"
)

type fakeInbox struct {
	view  inbox.View
	marks []string
}

func (f *fakeInbox) Get() (inbox.View, error) { return f.view, nil }

func (f *fakeInbox) Read(_ context.Context, ids []string) error {
	f.marks = append(f.marks, "read "+ids[0])
	return nil
}

func (f *fakeInbox) Done(_ context.Context, ids []string) error {
	f.marks = append(f.marks, "done "+ids[0])
	return nil
}

func (f *fakeInbox) ReadAll(context.Context) error {
	f.marks = append(f.marks, "readAll")
	return nil
}

func (f *fakeInbox) ReadItem(_ context.Context, repo string, number int) (int, error) {
	f.marks = append(f.marks, "readItem "+repo)
	return 1, nil
}

func TestInbox(t *testing.T) {
	s, _ := newRepoServer()
	at := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	f := &fakeInbox{view: inbox.View{FetchedAt: at, Inbox: model.Inbox{Notifications: []model.Notification{
		{ID: "1", Reason: "mention", Unread: true, UpdatedAt: at, Repo: "octo-org/tool", Kind: "PullRequest", Number: 2, Title: "Add a timeout", State: "MERGED"},
		{ID: "2", Reason: "subscribed", UpdatedAt: at, Repo: "octo-org/tool", Kind: "Release", Title: "v1.0.0"},
	}}}}
	s.Inbox, s.ReadOnOpen, s.GitHubHost = f, true, "github.com"
	w := s.do(t, req{method: http.MethodGet, target: "/api/inbox", cookie: testToken})
	var got Inbox
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if len(got.Notifications) != 2 || got.Notifications[0].State != "MERGED" || got.Notifications[0].URL != "" ||
		got.Notifications[1].URL != "https://github.com/octo-org/tool/releases" || !got.ReadOnOpen || got.FetchedAt != "2030-01-01T00:00:00Z" {
		t.Errorf("%+v", got)
	}
	post := func(body string) int {
		return s.do(t, req{method: http.MethodPost, target: "/api/inbox", body: body, origin: origin, cookie: testToken}).Code
	}
	for _, body := range []string{`{"op":"read","ids":["1"]}`, `{"op":"done","ids":["2"]}`, `{"op":"readAll"}`, `{"op":"readItem","repo":"octo-org/tool","number":2}`} {
		if c := post(body); c != 200 {
			t.Errorf("%s: %d", body, c)
		}
	}
	if want := []string{"read 1", "done 2", "readAll", "readItem octo-org/tool"}; !slices.Equal(f.marks, want) {
		t.Errorf("marks %v", f.marks)
	}
	for _, body := range []string{`{"op":"read"}`, `{"op":"read","ids":["../x"]}`, `{"op":"readItem","repo":"x"}`, `{"op":"unsubscribe"}`} {
		if c := post(body); c != http.StatusBadRequest {
			t.Errorf("%s: %d", body, c)
		}
	}
	if len(f.marks) != 4 {
		t.Errorf("marks %v", f.marks)
	}
}
