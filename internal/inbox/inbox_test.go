package inbox

import (
	"context"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/babarot/gh-site/internal/github"
	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/model"
	"github.com/babarot/gh-site/internal/store"
)

type fakeGitHub struct {
	mu       sync.Mutex
	page     github.NotificationsPage
	since    []string
	asked    [][]string
	read     []string
	done     []string
	readAll  int
	statesOf map[string]string
}

func (g *fakeGitHub) Notifications(_ context.Context, since string) (github.NotificationsPage, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.since = append(g.since, since)
	p := g.page
	p.Inbox.Notifications = slices.Clone(p.Inbox.Notifications)
	return p, nil
}

func (g *fakeGitHub) SubjectStates(_ context.Context, keys []string) (map[string]string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.asked = append(g.asked, keys)
	out := map[string]string{}
	for _, k := range keys {
		if st, ok := g.statesOf[k]; ok {
			out[k] = st
		}
	}
	return out, nil
}

func (g *fakeGitHub) MarkRead(_ context.Context, id string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.read = append(g.read, id)
	return nil
}

func (g *fakeGitHub) MarkDone(_ context.Context, id string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.done = append(g.done, id)
	return nil
}

func (g *fakeGitHub) MarkAllRead(context.Context, time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.readAll++
	return nil
}

type pub struct {
	mu   sync.Mutex
	sent []string
}

func (p *pub) Publish(kind, key string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sent = append(p.sent, kind+":"+key)
}

func newInbox(t *testing.T, g *fakeGitHub) (*Inbox, *store.Store, *pub) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	p := &pub{}
	return New(g, st, p, logging.Discard()), st, p
}

var t0 = time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)

func note(id string, number int, unread bool, at time.Time) model.Notification {
	kind := "Issue"
	if number == 0 {
		kind = "Release"
	}
	return model.Notification{ID: id, Reason: "mention", Unread: unread, UpdatedAt: at, Repo: "octo-org/tool", Kind: kind, Number: number, Title: "Crash on start-up"}
}

func TestReadKeepsStatesAndOutdatesItems(t *testing.T) {
	g := &fakeGitHub{statesOf: map[string]string{"octo-org/tool#1": "OPEN", "octo-org/tool#2": "MERGED"}}
	g.page = github.NotificationsPage{PollInterval: 90 * time.Second, Inbox: model.Inbox{ETag: "A",
		Notifications: []model.Notification{note("1", 1, true, t0), note("2", 2, false, t0), note("3", 0, true, t0)}}}
	b, st, p := newInbox(t, g)
	// the issue kept was read before the notification's change
	if _, err := st.PutIssue(model.Issue{Item: model.Item{Repo: "octo-org/tool", Number: 1, UpdatedAt: t0.Add(-time.Hour)}}, t0); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if wait := b.read(ctx); wait != 90*time.Second {
		t.Errorf("waits %v", wait)
	}
	v, err := b.Get()
	if err != nil || len(v.Notifications) != 3 || v.Notifications[0].State != "OPEN" || v.Notifications[1].State != "MERGED" || v.Notifications[2].State != "" {
		t.Fatalf("%+v %v", v, err)
	}
	if !slices.Contains(p.sent, "issue:octo-org/tool#1") || !slices.Contains(p.sent, "inbox:") {
		t.Errorf("told %v", p.sent)
	}
	// nothing new: GitHub answers 304 for the ETag sent
	g.page = github.NotificationsPage{NotModified: true}
	if wait := b.read(ctx); wait != MinPoll {
		t.Errorf("waits %v", wait)
	}
	if g.since[1] != "A" {
		t.Errorf("sent %q", g.since[1])
	}
	// one changed: only its state is read again
	g.page = github.NotificationsPage{Inbox: model.Inbox{ETag: "B",
		Notifications: []model.Notification{note("1", 1, true, t0.Add(time.Minute)), note("2", 2, false, t0)}}}
	g.statesOf["octo-org/tool#1"] = "CLOSED"
	b.read(ctx)
	if len(g.asked) != 2 || !slices.Equal(g.asked[1], []string{"octo-org/tool#1"}) {
		t.Errorf("asked %v", g.asked)
	}
	v, _ = b.Get()
	if v.Notifications[0].State != "CLOSED" || v.Notifications[1].State != "MERGED" || v.ETag != "B" {
		t.Errorf("%+v", v.Notifications)
	}
}

func TestMarksStayOverAnOlderAnswer(t *testing.T) {
	g := &fakeGitHub{}
	g.page = github.NotificationsPage{Inbox: model.Inbox{ETag: "A",
		Notifications: []model.Notification{note("1", 1, true, t0), note("2", 2, true, t0), note("3", 3, true, t0)}}}
	b, _, _ := newInbox(t, g)
	b.now = func() time.Time { return t0.Add(time.Minute) }
	ctx := context.Background()
	b.read(ctx)
	if n, err := b.ReadItem(ctx, "octo-org/tool", 1); err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
	if err := b.Done(ctx, []string{"2"}); err != nil {
		t.Fatal(err)
	}
	v, _ := b.Get()
	if len(v.Notifications) != 2 || v.Notifications[0].Unread || v.Notifications[1].ID != "3" {
		t.Fatalf("%+v", v.Notifications)
	}
	// GitHub answers as it was before the marks
	b.read(ctx)
	v, _ = b.Get()
	if len(v.Notifications) != 2 || v.Notifications[0].Unread {
		t.Errorf("%+v", v.Notifications)
	}
	// a notification updated after its mark is new again
	g.page.Inbox.Notifications[0] = note("1", 1, true, t0.Add(2*time.Minute))
	b.read(ctx)
	v, _ = b.Get()
	if !v.Notifications[0].Unread {
		t.Errorf("%+v", v.Notifications[0])
	}
	if !slices.Equal(g.read, []string{"1"}) || !slices.Equal(g.done, []string{"2"}) {
		t.Errorf("read %v, done %v", g.read, g.done)
	}
	// an item with nothing unread sends nothing
	if n, _ := b.ReadItem(ctx, "octo-org/tool", 9); n != 0 || len(g.read) != 1 {
		t.Errorf("%d %v", n, g.read)
	}
	if err := b.ReadAll(ctx); err != nil {
		t.Fatal(err)
	}
	v, _ = b.Get()
	if v.Notifications[0].Unread && !v.Notifications[0].UpdatedAt.After(t0.Add(time.Minute)) {
		t.Errorf("%+v", v.Notifications)
	}
	if v.Notifications[1].Unread || g.readAll != 1 {
		t.Errorf("%+v %d", v.Notifications[1], g.readAll)
	}
}
