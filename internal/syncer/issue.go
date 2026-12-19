package syncer

import (
	"context"
	"errors"
	"strings"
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
	// Warning says what of a write was not made, when some of it was;
	// Unmade names those parts (github.PartComment, github.PartChange).
	Warning string
	Unmade  []string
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
	began := s.now()
	is, err := s.gh.Issue(ctx, repo, number)
	if err != nil {
		return IssueView{}, err
	}
	at := s.now()
	if is.PR {
		return IssueView{Issue: is, FetchedAt: at}, nil
	}
	key := store.IssueKey(repo, number)
	s.mu.Lock()
	w, ok := s.written[key]
	s.mu.Unlock()
	if ok && !w.Before(began) {
		// A write answered while this was read: what it answered is newer
		if held, at, ok, err := s.store.Issue(key); err == nil && ok {
			return IssueView{Issue: held, FetchedAt: at}, nil
		}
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

// Write makes the change w to the issue repo#number (for a new issue, in
// w.Repo), keeps what GitHub answered, and tells the open pages. The lists
// that hold the issue are told too.
func (s *Syncer) Write(ctx context.Context, repo string, number int, w model.Write) (IssueView, error) {
	start := time.Now()
	key := store.IssueKey(repo, number)
	if w.Op == model.OpCreate {
		key = w.Repo
	}
	is, err := s.gh.Write(ctx, repo, number, w)
	var warning string
	var unmade []string
	if part, ok := errors.AsType[*github.PartError](err); ok {
		// Some of it was made: it is shown as made, with what was not
		s.log.Warn("issue write made in part", logging.KeyItem, key, "op", w.Op, logging.KeyErr, err.Error())
		warning, unmade = part.Error(), part.Unmade
		if part.Unread {
			v := IssueView{Issue: is, FetchedAt: s.now(), Warning: warning, Unmade: unmade}
			if is.ID == "" {
				held, at, ok, herr := s.store.Issue(store.IssueKey(repo, number))
				if herr != nil || !ok {
					return IssueView{}, err
				}
				v.Issue, v.FetchedAt = held, at
			}
			// what is shown is not what GitHub has now: read it when asked
			s.pub.Publish(ChangedIssue, store.IssueKey(v.Issue.Repo, v.Issue.Number))
			return v, nil
		}
	} else if err != nil {
		s.log.Warn("issue write", logging.KeyItem, key, "op", w.Op, logging.KeyErr, err.Error())
		return IssueView{}, err
	}
	at := s.now()
	key = store.IssueKey(is.Repo, is.Number)
	s.mu.Lock()
	for k, w := range s.written {
		// a read that long is over
		if at.Sub(w) > 10*time.Minute {
			delete(s.written, k)
		}
	}
	s.written[key] = at
	s.mu.Unlock()
	keep(&is.BodyHTML, is.Timeline.Events)
	if _, err := s.store.PutIssue(is, at); err != nil {
		s.log.Warn("keep a written issue", logging.KeyItem, key, logging.KeyErr, err.Error())
	}
	lists, err := s.store.PutItem(is.Item)
	if err != nil {
		s.log.Warn("keep a written item", logging.KeyItem, key, logging.KeyErr, err.Error())
	}
	s.log.Info("issue write", logging.KeyItem, key, "op", w.Op, logging.KeyDurationMS, time.Since(start).Milliseconds())
	s.pub.Publish(ChangedIssue, key)
	for _, l := range lists {
		s.pub.Publish(ChangedList, l)
	}
	return IssueView{Issue: is, FetchedAt: at, Warning: warning, Unmade: unmade}, nil
}

// OptionsTTL is how long the options of a picker are used before they are
// read again: labels and milestones change seldom.
const OptionsTTL = 5 * time.Minute

type heldOptions struct {
	opts []model.Option
	at   time.Time
}

// Options returns what a field of repo's issues may be set to, read with
// ctx's priority, or held from a read in the last OptionsTTL.
func (s *Syncer) Options(ctx context.Context, repo, kind, q string) ([]model.Option, error) {
	key := strings.ToLower(repo) + " " + kind + " " + q
	s.mu.Lock()
	h, ok := s.options[key]
	s.mu.Unlock()
	if ok && s.now().Sub(h.at) < OptionsTTL {
		return h.opts, nil
	}
	opts, err := s.gh.Options(ctx, repo, kind, q)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	for k, h := range s.options {
		if s.now().Sub(h.at) >= OptionsTTL {
			delete(s.options, k)
		}
	}
	s.options[key] = heldOptions{opts: opts, at: s.now()}
	s.mu.Unlock()
	return opts, nil
}

// FindIssues finds issues of repo by words in their title or by number.
func (s *Syncer) FindIssues(ctx context.Context, repo, q string) ([]model.Ref, error) {
	return s.gh.FindIssues(ctx, repo, q)
}

// Source reads the Markdown of an issue's or comment's body, to edit it.
func (s *Syncer) Source(ctx context.Context, id string) (string, error) {
	return s.gh.Source(ctx, id)
}

// Markdown draws text as GitHub would in repo, to preview it.
func (s *Syncer) Markdown(ctx context.Context, repo, text string) (string, error) {
	html, err := s.gh.Markdown(ctx, repo, text)
	if err != nil {
		return "", err
	}
	return sanitize.Attachments(html), nil
}
