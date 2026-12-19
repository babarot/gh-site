package syncer

import (
	"context"
	"time"

	"github.com/babarot/gh-site/internal/github"
	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/model"
	"github.com/babarot/gh-site/internal/sanitize"
	"github.com/babarot/gh-site/internal/store"
)

// DetailTTL is how long an issue read is shown before it is read again: some
// of it, such as its Projects' fields, changes without its updatedAt.
const DetailTTL = time.Minute

// IssueView is an issue as held, and whether it is being read again.
type IssueView struct {
	Issue     model.Issue
	FetchedAt time.Time
	// Refreshing is true while it is read again; an issue event tells when
	// it was.
	Refreshing bool
}

// Issue returns the issue repo#number. One held is returned at once, and
// read again in the background when older than DetailTTL; one not held is
// read now with ctx's priority. A pull request comes back with only its
// Item, PR set, and is not kept.
func (s *Syncer) Issue(ctx context.Context, repo string, number int) (IssueView, error) {
	key := store.IssueKey(repo, number)
	is, at, ok, err := s.store.Issue(key)
	if err != nil {
		s.log.Warn("read an issue from the cache", logging.KeyItem, key, logging.KeyErr, err.Error())
		ok = false
	}
	if ok {
		v := IssueView{Issue: is, FetchedAt: at}
		if s.now().Sub(at) >= DetailTTL {
			v.Refreshing = true
			s.background("issue "+key, "issue", func(ctx context.Context) error {
				if _, err := s.readIssue(ctx, repo, number); err != nil {
					return err
				}
				s.pub.Publish(ChangedIssue, key)
				return nil
			})
		}
		return v, nil
	}
	var v IssueView
	err = s.once(ctx, "issue "+key, func() error {
		var err error
		v, err = s.readIssue(ctx, repo, number)
		return err
	})
	if err != nil {
		return IssueView{}, err
	}
	if v.Issue.ID == "" {
		// another page's read: it is held now
		return s.Issue(ctx, repo, number)
	}
	return v, nil
}

func (s *Syncer) readIssue(ctx context.Context, repo string, number int) (IssueView, error) {
	start := time.Now()
	is, err := s.gh.Issue(ctx, repo, number)
	if err != nil {
		return IssueView{}, err
	}
	at := s.now()
	if is.PR {
		return IssueView{Issue: is, FetchedAt: at}, nil
	}
	keep(&is.BodyHTML, is.Timeline.Events)
	changed, err := s.store.PutIssue(is, at)
	if err != nil {
		return IssueView{}, err
	}
	s.log.Info("issue read", logging.KeyItem, store.IssueKey(repo, number), "changed", changed,
		"events", len(is.Timeline.Events), logging.KeyDurationMS, time.Since(start).Milliseconds())
	return IssueView{Issue: is, FetchedAt: at}, nil
}

// keep rewrites the images of a body and the comments to URLs that do not
// expire, before they are kept.
func keep(body *string, events []model.Event) {
	*body = sanitize.Attachments(*body)
	for i := range events {
		events[i].BodyHTML = sanitize.Attachments(events[i].BodyHTML)
	}
}

// OlderEvents reads, with ctx's priority, the events of an issue before the
// cursor. They are not kept: the page that asked shows them.
func (s *Syncer) OlderEvents(ctx context.Context, repo string, number int, before string) (model.Timeline, error) {
	tl, err := s.gh.OlderEvents(ctx, repo, number, before)
	if err != nil {
		return model.Timeline{}, err
	}
	var none string
	keep(&none, tl.Events)
	return tl, nil
}

// File reads an image from GitHub, with ctx's priority.
func (s *Syncer) File(ctx context.Context, url string) (github.File, error) {
	return s.gh.File(ctx, url)
}
