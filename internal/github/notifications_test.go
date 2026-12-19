package github

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/babarot/gh-site/internal/sched"
)

func notificationsJSON(from, n int) string {
	var parts []string
	for i := from; i < from+n; i++ {
		kind, url := "Issue", fmt.Sprintf("https://api.github.com/repos/octo-org/tool/issues/%d", i)
		if i%2 == 0 {
			kind, url = "PullRequest", fmt.Sprintf("https://api.github.com/repos/octo-org/tool/pulls/%d", i)
		}
		if i == 3 {
			kind, url = "Release", "https://api.github.com/repos/octo-org/tool/releases/77"
		}
		parts = append(parts, fmt.Sprintf(`{"id":"%d","reason":"mention","unread":true,"updated_at":"2030-01-01T00:00:00Z",
		  "subject":{"title":"Thing %d","url":%q,"type":%q},"repository":{"full_name":"octo-org/tool"}}`, i, i, url, kind))
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func TestNotificationsReadsPagesAndIsToldNothingChanged(t *testing.T) {
	g := newGitHub(t, func(n int, w http.ResponseWriter, r *http.Request, _ string) {
		switch {
		case r.Header.Get("If-None-Match") == "A":
			w.Header().Set("X-Poll-Interval", "120")
			w.WriteHeader(http.StatusNotModified)
		case r.URL.Query().Get("page") == "1":
			if r.URL.Query().Get("all") != "true" {
				t.Errorf("asked %s", r.URL)
			}
			w.Header().Set("ETag", "A")
			w.Header().Set("X-Poll-Interval", "90")
			w.Header().Set("Link", `<https://api.github.com/notifications?page=2>; rel="next"`)
			_, _ = io.WriteString(w, notificationsJSON(1, 50))
		default:
			if r.Header.Get("If-None-Match") != "" {
				t.Error("a later page is asked if modified")
			}
			w.Header().Set("Link", `<https://api.github.com/notifications?page=3>; rel="next"`)
			_, _ = io.WriteString(w, notificationsJSON(51, 50))
		}
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	ctx := context.Background()
	p, err := c.Notifications(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	ns := p.Inbox.Notifications
	if len(ns) != MaxNotifications || !p.Inbox.More || p.Inbox.ETag != "A" || p.PollInterval != 90*time.Second || g.count() != 2 {
		t.Fatalf("%d %v %q %v %d", len(ns), p.Inbox.More, p.Inbox.ETag, p.PollInterval, g.count())
	}
	if ns[0].Number != 1 || ns[0].Kind != "Issue" || ns[1].Number != 2 || ns[1].Kind != "PullRequest" || ns[2].Number != 0 || ns[0].Repo != "octo-org/tool" || !ns[0].Unread {
		t.Errorf("%+v", ns[:3])
	}
	p, err = c.Notifications(ctx, "A")
	if err != nil || !p.NotModified || p.Inbox.ETag != "A" || p.PollInterval != 120*time.Second {
		t.Errorf("%+v %v", p, err)
	}
}

func TestSubjectStatesInOneQuery(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, _ *http.Request, _ string) {
		_, _ = io.WriteString(w, `{"data":{"s0":{"issueOrPullRequest":{"state":"MERGED"}},"s1":null,"rateLimit":{"cost":1}},
		  "errors":[{"type":"NOT_FOUND","path":["s1"],"message":"Could not resolve to a Repository"}]}`)
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	sts, err := c.SubjectStates(context.Background(), []string{"octo-org/tool#2", "octo-org/gone#5"})
	if err != nil || sts["octo-org/tool#2"] != "MERGED" || len(sts) != 1 || g.count() != 1 {
		t.Fatalf("%v %v", sts, err)
	}
	if _, err := c.SubjectStates(context.Background(), []string{"octo-org/tool#x"}); err == nil {
		t.Error("a bad key was asked for")
	}
}

func TestMarkReadAndDone(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, _ *http.Request, _ string) { w.WriteHeader(http.StatusResetContent) })
	c := newClient(t, g, sched.New(sched.Options{WriteGap: time.Millisecond}), nil, nil)
	ctx := context.Background()
	if err := c.MarkRead(ctx, "12"); err != nil {
		t.Fatal(err)
	}
	if err := c.MarkDone(ctx, "13"); err != nil {
		t.Fatal(err)
	}
	if err := c.MarkAllRead(ctx, time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	got := []string{g.seen[0].Method + " " + g.seen[0].URL.Path, g.seen[1].Method + " " + g.seen[1].URL.Path, g.seen[2].Method + " " + g.seen[2].URL.Path}
	want := []string{"PATCH /notifications/threads/12", "DELETE /notifications/threads/13", "PUT /notifications"}
	for i := range want {
		if !strings.HasSuffix(got[i], strings.TrimPrefix(want[i], "")) {
			t.Errorf("%d: %s, want %s", i, got[i], want[i])
		}
	}
	if !strings.Contains(g.bodies[2], `"last_read_at":"2030-01-01T00:00:00Z"`) {
		t.Errorf("body %s", g.bodies[2])
	}
}
