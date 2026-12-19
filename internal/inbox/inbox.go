// Package inbox keeps the user's GitHub notifications: it reads them every
// so often, as GitHub asks, from when the server starts until it stops, and
// marks them read or done.
package inbox

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/babarot/gh-site/internal/github"
	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/model"
	"github.com/babarot/gh-site/internal/sched"
	"github.com/babarot/gh-site/internal/store"
)

// GitHub is what the inbox reads and marks notifications with.
type GitHub interface {
	Notifications(ctx context.Context, since string) (github.NotificationsPage, error)
	SubjectStates(ctx context.Context, keys []string) (map[string]string, error)
	MarkRead(ctx context.Context, id string) error
	MarkDone(ctx context.Context, id string) error
	MarkAllRead(ctx context.Context, at time.Time) error
}

// Store is where the inbox is kept.
type Store interface {
	Inbox() (model.Inbox, time.Time, bool, error)
	PutInbox(in model.Inbox, at time.Time) error
	Outdate(key string, updated time.Time) (bool, error)
}

// Publisher tells the open pages that something changed.
type Publisher interface {
	Publish(kind, key string)
}

// Kinds of change the inbox tells of.
const (
	// ChangedInbox is the notifications.
	ChangedInbox = "inbox"
	// ChangedIssue comes with an issue's or pull request's owner/name#number:
	// a notification says it changed since it was kept.
	ChangedIssue = "issue"
)

// MinPoll is the shortest wait between two reads, whatever GitHub says.
const MinPoll = 60 * time.Second

// markKeep is how long a mark made here is laid over what GitHub answers:
// a read begun before the mark may answer as it was.
const markKeep = 10 * time.Minute

// Inbox is the user's notifications.
type Inbox struct {
	gh    GitHub
	store Store
	pub   Publisher
	log   *slog.Logger
	now   func() time.Time
	// wake asks Run to read now.
	wake chan struct{}

	// save is held from laying the marks over an inbox to keeping it: a
	// poll and a mark keep one after the other, never an inbox laid before
	// the other's mark.
	save sync.Mutex

	mu sync.Mutex
	// marks are the threads marked read or done here, and when
	marks map[string]mark
	// readAll is when every notification was last marked read here.
	readAll time.Time
}

type mark struct {
	done bool
	at   time.Time
}

// New returns the inbox, kept in st.
func New(gh GitHub, st Store, pub Publisher, log *slog.Logger) *Inbox {
	return &Inbox{gh: gh, store: st, pub: pub, log: log, now: time.Now, wake: make(chan struct{}, 1), marks: map[string]mark{}}
}

// View is the inbox as kept.
type View struct {
	model.Inbox
	// FetchedAt is when it was read; zero when it has not been yet.
	FetchedAt time.Time
}

// Get returns the inbox as kept. It asks for a read when there is none.
func (b *Inbox) Get() (View, error) {
	in, at, ok, err := b.store.Inbox()
	if err != nil {
		return View{}, err
	}
	if !ok {
		b.Wake()
		return View{Inbox: model.Inbox{Notifications: []model.Notification{}}}, nil
	}
	if in.Notifications == nil {
		in.Notifications = []model.Notification{}
	}
	return View{Inbox: in, FetchedAt: at}, nil
}

// Wake asks Run to read the notifications now.
func (b *Inbox) Wake() {
	select {
	case b.wake <- struct{}{}:
	default:
	}
}

// Run reads the notifications at once, then again each time GitHub's poll
// interval has passed or Wake is called, until ctx is done.
func (b *Inbox) Run(ctx context.Context) {
	ctx = sched.WithPriority(ctx, sched.Background)
	for {
		wait := b.read(ctx)
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		case <-b.wake:
			t.Stop()
		}
	}
}

// read reads the notifications once, and says how long to wait before the
// next read.
func (b *Inbox) read(ctx context.Context) time.Duration {
	start := time.Now()
	old, _, _, err := b.store.Inbox()
	if err != nil {
		b.log.Warn("read the inbox from the cache", logging.KeyErr, err.Error())
	}
	page, err := b.gh.Notifications(ctx, old.ETag)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			b.log.Warn("read notifications", logging.KeyErr, err.Error())
		}
		return MinPoll
	}
	wait := max(page.PollInterval, MinPoll)
	if page.NotModified {
		b.log.Debug("notifications not modified", logging.KeyDurationMS, time.Since(start).Milliseconds())
		return wait
	}
	in := page.Inbox
	b.states(ctx, old, &in)
	b.save.Lock()
	defer b.save.Unlock()
	b.lay(&in)
	// a notification newer than the issue kept says it is old
	known := map[string]time.Time{}
	for _, n := range old.Notifications {
		known[n.ID] = n.UpdatedAt
	}
	for _, n := range in.Notifications {
		if n.Number == 0 || !n.UpdatedAt.After(known[n.ID]) {
			continue
		}
		key := store.IssueKey(n.Repo, n.Number)
		if outdated, err := b.store.Outdate(key, n.UpdatedAt); err != nil {
			b.log.Warn("mark an item old", logging.KeyItem, key, logging.KeyErr, err.Error())
		} else if outdated {
			b.pub.Publish(ChangedIssue, key)
		}
	}
	if err := b.store.PutInbox(in, b.now()); err != nil {
		b.log.Warn("keep the inbox", logging.KeyErr, err.Error())
		return wait
	}
	b.pub.Publish(ChangedInbox, "")
	b.log.Info("notifications read", "notifications", len(in.Notifications), logging.KeyDurationMS, time.Since(start).Milliseconds())
	return wait
}

// states fills in the state of each issue and pull request: kept from old
// when the notification has not changed, read for the others.
func (b *Inbox) states(ctx context.Context, old model.Inbox, in *model.Inbox) {
	was := map[string]model.Notification{}
	for _, n := range old.Notifications {
		was[n.ID] = n
	}
	var keys []string
	for i, n := range in.Notifications {
		if n.Number == 0 {
			continue
		}
		if w, ok := was[n.ID]; ok && w.State != "" && w.StateAt.Equal(n.UpdatedAt) {
			in.Notifications[i].State, in.Notifications[i].StateAt = w.State, w.StateAt
			continue
		}
		if k := store.IssueKey(n.Repo, n.Number); !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return
	}
	sts, err := b.gh.SubjectStates(ctx, keys)
	if err != nil {
		b.log.Warn("read the states of notifications", logging.KeyErr, err.Error())
		return
	}
	for i, n := range in.Notifications {
		if st, ok := sts[store.IssueKey(n.Repo, n.Number)]; ok && n.Number != 0 && in.Notifications[i].State == "" {
			in.Notifications[i].State, in.Notifications[i].StateAt = st, n.UpdatedAt
		}
	}
}

// lay puts the marks made here over what GitHub answered: an answer read
// before a mark may not show it yet. A notification updated after its mark
// is new again.
func (b *Inbox) lay(in *model.Inbox) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	for id, m := range b.marks {
		if now.Sub(m.at) > markKeep {
			delete(b.marks, id)
		}
	}
	out := in.Notifications[:0]
	for _, n := range in.Notifications {
		m, ok := b.marks[n.ID]
		if ok && !n.UpdatedAt.After(m.at) {
			if m.done {
				continue
			}
			n.Unread = false
		}
		if !b.readAll.IsZero() && now.Sub(b.readAll) <= markKeep && !n.UpdatedAt.After(b.readAll) {
			n.Unread = false
		}
		out = append(out, n)
	}
	in.Notifications = out
}

// Read marks the threads ids read.
func (b *Inbox) Read(ctx context.Context, ids []string) error {
	return b.markEach(ctx, ids, false)
}

// Done marks the threads ids done: they leave the inbox.
func (b *Inbox) Done(ctx context.Context, ids []string) error {
	return b.markEach(ctx, ids, true)
}

// ReadItem marks read the unread threads of the issue or pull request
// owner/name#number, and says how many there were.
func (b *Inbox) ReadItem(ctx context.Context, repo string, number int) (int, error) {
	in, _, _, err := b.store.Inbox()
	if err != nil {
		return 0, err
	}
	var ids []string
	for _, n := range in.Notifications {
		if n.Unread && n.Number == number && n.Repo == repo {
			ids = append(ids, n.ID)
		}
	}
	if len(ids) == 0 {
		return 0, nil
	}
	return len(ids), b.markEach(ctx, ids, false)
}

func (b *Inbox) markEach(ctx context.Context, ids []string, done bool) error {
	var made []string
	var err error
	for _, id := range ids {
		if done {
			err = b.gh.MarkDone(ctx, id)
		} else {
			err = b.gh.MarkRead(ctx, id)
		}
		if err != nil {
			break
		}
		made = append(made, id)
	}
	if len(made) > 0 {
		at := b.now()
		b.mu.Lock()
		for _, id := range made {
			b.marks[id] = mark{done: done, at: at}
		}
		b.mu.Unlock()
		b.keep(func(in *model.Inbox) { b.lay(in) })
	}
	if err != nil {
		op := "read"
		if done {
			op = "done"
		}
		b.log.Warn("mark notifications "+op, "marked", len(made), "asked", len(ids), logging.KeyErr, err.Error())
	}
	return err
}

// ReadAll marks every notification read.
func (b *Inbox) ReadAll(ctx context.Context) error {
	at := b.now()
	if err := b.gh.MarkAllRead(ctx, at); err != nil {
		return err
	}
	b.mu.Lock()
	b.readAll = at
	b.mu.Unlock()
	b.keep(func(in *model.Inbox) { b.lay(in) })
	return nil
}

// keep changes the inbox kept with f, and tells the pages.
func (b *Inbox) keep(f func(in *model.Inbox)) {
	b.save.Lock()
	defer b.save.Unlock()
	in, at, ok, err := b.store.Inbox()
	if err != nil || !ok {
		return
	}
	f(&in)
	if err := b.store.PutInbox(in, at); err != nil {
		b.log.Warn("keep the inbox", logging.KeyErr, err.Error())
		return
	}
	b.pub.Publish(ChangedInbox, "")
}
