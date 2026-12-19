package syncer

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/babarot/gh-site/internal/diff"
	"github.com/babarot/gh-site/internal/github"
	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/model"
	"github.com/babarot/gh-site/internal/sanitize"
	"github.com/babarot/gh-site/internal/store"
)

// ErrNoSuchFile is returned for a file a diff does not have.
var ErrNoSuchFile = errors.New("the diff has no such file")

// PullView is a pull request as held, and whether it is being read again.
type PullView struct {
	Pull       model.Pull
	FetchedAt  time.Time
	Refreshing bool
	// Warning and Unmade are as an IssueView's.
	Warning string
	Unmade  []string
}

// ErrHeadMoved is returned for a review or a merge of a pull request whose
// head is no longer the commit the viewer saw: nothing was sent.
var ErrHeadMoved = errors.New("new commits were pushed after you looked: nothing was sent")

// ThreadsView are the review threads of a pull request as held.
type ThreadsView struct {
	Threads    []model.Thread
	Total      int
	Pending    *model.PendingReview
	FetchedAt  time.Time
	Refreshing bool
}

// Pull returns the pull request repo#number. One held is returned at once,
// and read again in the background when older than DetailTTL; the pages
// are told with ChangedIssue. One not held is read now with ctx's
// priority.
func (s *Syncer) Pull(ctx context.Context, repo string, number int) (PullView, error) {
	key := store.IssueKey(repo, number)
	p, at, ok, err := s.store.Pull(key)
	if err != nil {
		s.log.Warn("read a pull request from the cache", logging.KeyItem, key, logging.KeyErr, err.Error())
		ok = false
	}
	if ok {
		v := PullView{Pull: p, FetchedAt: at}
		if s.now().Sub(at) >= DetailTTL {
			v.Refreshing = true
			s.background("pull "+key, "pull", func(ctx context.Context) error {
				if _, err := s.readPull(ctx, repo, number); err != nil {
					return err
				}
				s.pub.Publish(ChangedIssue, key)
				return nil
			})
		}
		return v, nil
	}
	var v PullView
	err = s.once(ctx, "pull "+key, func() error {
		var err error
		v, err = s.readPull(ctx, repo, number)
		return err
	})
	if err != nil {
		return PullView{}, err
	}
	if v.Pull.ID == "" {
		// another page's read: it is held now
		return s.Pull(ctx, repo, number)
	}
	return v, nil
}

// ReadPull reads the pull request repo#number from GitHub, whatever is
// kept, and tells the open pages: for a write about to be decided on what
// it is now.
func (s *Syncer) ReadPull(ctx context.Context, repo string, number int) (PullView, error) {
	v, err := s.readPull(ctx, repo, number)
	if err == nil {
		s.pub.Publish(ChangedIssue, store.IssueKey(repo, number))
	}
	return v, err
}

func (s *Syncer) readPull(ctx context.Context, repo string, number int) (PullView, error) {
	start := time.Now()
	began := s.now()
	p, err := s.gh.Pull(ctx, repo, number)
	if err != nil {
		return PullView{}, err
	}
	at := s.now()
	key := store.IssueKey(repo, number)
	s.mu.Lock()
	w, ok := s.written[key]
	s.mu.Unlock()
	if ok && !w.Before(began) {
		// A write answered while this was read: what it answered is newer
		if held, at, ok, err := s.store.Pull(key); err == nil && ok {
			return PullView{Pull: held, FetchedAt: at}, nil
		}
	}
	keep(&p.BodyHTML, p.Timeline.Events)
	if err := s.store.PutPull(p, at); err != nil {
		return PullView{}, err
	}
	s.log.Info("pull request read", logging.KeyItem, store.IssueKey(repo, number), "events", len(p.Timeline.Events),
		logging.KeyDurationMS, time.Since(start).Milliseconds())
	return PullView{Pull: p, FetchedAt: at}, nil
}

// Threads returns the review threads of the pull request repo#number, as
// Pull returns the pull request: they are read by a query of their own,
// which takes the longest for a large one.
func (s *Syncer) Threads(ctx context.Context, repo string, number int) (ThreadsView, error) {
	key := store.IssueKey(repo, number)
	rt, at, ok, err := s.store.Threads(key)
	if err != nil {
		s.log.Warn("read review threads from the cache", logging.KeyItem, key, logging.KeyErr, err.Error())
		ok = false
	}
	if ok {
		v := ThreadsView{Threads: rt.Threads, Total: rt.Total, Pending: rt.Pending, FetchedAt: at}
		if s.now().Sub(at) >= DetailTTL {
			v.Refreshing = true
			s.background("threads "+key, "threads", func(ctx context.Context) error {
				if _, err := s.readThreads(ctx, repo, number); err != nil {
					return err
				}
				s.pub.Publish(ChangedThreads, key)
				return nil
			})
		}
		return v, nil
	}
	var v ThreadsView
	err = s.once(ctx, "threads "+key, func() error {
		var err error
		v, err = s.readThreads(ctx, repo, number)
		return err
	})
	if err != nil {
		return ThreadsView{}, err
	}
	if v.Threads == nil {
		return s.Threads(ctx, repo, number)
	}
	return v, nil
}

func (s *Syncer) readThreads(ctx context.Context, repo string, number int) (ThreadsView, error) {
	start := time.Now()
	rt, err := s.gh.Threads(ctx, repo, number)
	if err != nil {
		return ThreadsView{}, err
	}
	ts := rt.Threads
	for i := range ts {
		for j := range ts[i].Comments {
			ts[i].Comments[j].BodyHTML = sanitize.Attachments(ts[i].Comments[j].BodyHTML)
		}
	}
	at := s.now()
	key := store.IssueKey(repo, number)
	if err := s.store.PutThreads(key, rt, at); err != nil {
		return ThreadsView{}, err
	}
	s.log.Info("review threads read", logging.KeyItem, key, "threads", len(ts), logging.KeyDurationMS, time.Since(start).Milliseconds())
	return ThreadsView{Threads: ts, Total: rt.Total, Pending: rt.Pending, FetchedAt: at}, nil
}

// Diff returns the diff of the pull request repo#number at head, without
// its hunks, compared with the pull request's base commit. It is read
// from GitHub by the commits, once, and kept: a push to the pull request
// after does not change it. An empty head is the head of the pull request
// as held.
func (s *Syncer) Diff(ctx context.Context, repo string, number int, head string) (model.Diff, error) {
	pv, err := s.Pull(ctx, repo, number)
	if err != nil {
		return model.Diff{}, err
	}
	if head == "" {
		head = pv.Pull.HeadOID
	}
	return s.diff(ctx, repo, number, pv.Pull.DiffBase, head)
}

// diff is the diff kept between base and head, read when it is not.
func (s *Syncer) diff(ctx context.Context, repo string, number int, base, head string) (model.Diff, error) {
	key := store.IssueKey(repo, number)
	if d, ok, err := s.store.Diff(key, base, head); err == nil && ok {
		return d, nil
	}
	if err := s.readDiff(ctx, repo, number, base, head); err != nil {
		return model.Diff{}, err
	}
	d, ok, err := s.store.Diff(key, base, head)
	if err != nil {
		return model.Diff{}, err
	}
	if !ok {
		return model.Diff{}, fmt.Errorf("diff of %s between %s and %s: not kept", key, base, head)
	}
	return d, nil
}

// readDiff reads the diff of repo#number between the commits base and
// head from GitHub, once at a time, and keeps it.
func (s *Syncer) readDiff(ctx context.Context, repo string, number int, base, head string) error {
	key := store.IssueKey(repo, number)
	return s.once(ctx, "diff "+key+"@"+base+"..."+head, func() error {
		start := time.Now()
		files, err := s.gh.Diff(ctx, repo, base, head)
		if err != nil {
			return err
		}
		d := model.Diff{Head: head, Base: base, Files: make([]model.DiffFile, len(files))}
		patches := make([][]byte, len(files))
		for i, f := range files {
			d.Files[i], patches[i] = f.DiffFile, f.Patch
		}
		if err := s.store.PutDiff(key, d, patches, s.now()); err != nil {
			return err
		}
		s.log.Info("diff read", logging.KeyItem, key, "files", len(files), logging.KeyDurationMS, time.Since(start).Milliseconds())
		return nil
	})
}

// DiffFile returns file i of the diff of repo#number between the commits
// base and head, with its hunks: the diff Diff gave, read again by the
// same commits when it was let go since. An empty base is the pull
// request's, as Diff compares with.
func (s *Syncer) DiffFile(ctx context.Context, repo string, number int, base, head string, i int) (model.DiffFile, error) {
	key := store.IssueKey(repo, number)
	if base == "" {
		pv, err := s.Pull(ctx, repo, number)
		if err != nil {
			return model.DiffFile{}, err
		}
		base = pv.Pull.DiffBase
	}
	d, err := s.diff(ctx, repo, number, base, head)
	if err != nil {
		return model.DiffFile{}, err
	}
	if i < 0 || i >= len(d.Files) {
		return model.DiffFile{}, ErrNoSuchFile
	}
	patch, ok, err := s.store.DiffPatch(key, base, head, i)
	if err != nil {
		return model.DiffFile{}, err
	}
	if !ok {
		// let go since it was read: read again, by the same commits
		if err := s.readDiff(ctx, repo, number, base, head); err != nil {
			return model.DiffFile{}, err
		}
		if patch, ok, err = s.store.DiffPatch(key, base, head, i); err != nil {
			return model.DiffFile{}, err
		}
		if !ok {
			return model.DiffFile{}, fmt.Errorf("file %d of the diff of %s at %s: not kept", i, key, head)
		}
	}
	f := d.Files[i]
	f.Hunks = diff.Parse(patch)
	return f, nil
}

// headed are the changes made only while the pull request's head is the
// commit the viewer saw. A comment on lines is one: GitHub puts it on the
// lines of the head, whatever commit its review is of.
var headed = map[string]bool{model.OpReview: true, model.OpMerge: true, model.OpAutoMerge: true, model.OpThread: true}

// HeadIs returns ErrHeadMoved when the head of the pull request repo#number
// is no longer head, as GitHub has it now.
func (s *Syncer) HeadIs(ctx context.Context, repo string, number int, head string) error {
	now, err := s.gh.Head(ctx, repo, number)
	if err != nil {
		return err
	}
	if now != head {
		return fmt.Errorf("%s#%d is at %.7s, not %.7s: %w", repo, number, now, head, ErrHeadMoved)
	}
	return nil
}

// WritePull makes the change w to the pull request repo#number, keeps it
// as GitHub has it after, and tells the open pages and lists. A review or
// a merge is not sent when the head has moved from w.Head: the viewer is
// to look again first.
func (s *Syncer) WritePull(ctx context.Context, repo string, number int, w model.Write) (PullView, error) {
	start := time.Now()
	key := store.IssueKey(repo, number)
	if headed[w.Op] {
		if w.Head == "" {
			return PullView{}, fmt.Errorf("write %s to %s: no head", w.Op, key)
		}
		if err := s.HeadIs(ctx, repo, number, w.Head); err != nil {
			s.log.Info("pull request write held", logging.KeyItem, key, "op", w.Op, logging.KeyErr, err.Error())
			if errors.Is(err, ErrHeadMoved) {
				s.readAgain(repo, number)
			}
			return PullView{}, err
		}
	}
	p, err := s.gh.WritePull(ctx, repo, number, w)
	if threaded(w) {
		// what was made of it is in the threads: read them, at once when
		// it was made, for the page asking for them after its answer
		if err == nil {
			if _, terr := s.readThreads(ctx, repo, number); terr != nil {
				s.log.Warn("read review threads after a write", logging.KeyItem, key, logging.KeyErr, terr.Error())
			}
			s.pub.Publish(ChangedThreads, key)
		} else {
			s.background("threads "+key, "threads", func(ctx context.Context) error {
				if _, err := s.readThreads(ctx, repo, number); err != nil {
					return err
				}
				s.pub.Publish(ChangedThreads, key)
				return nil
			})
		}
	}
	if headed[w.Op] && github.HeadModified(err) {
		// GitHub saw the push before the head read above did
		s.log.Info("pull request write refused by GitHub", logging.KeyItem, key, "op", w.Op, logging.KeyErr, err.Error())
		s.readAgain(repo, number)
		return PullView{}, fmt.Errorf("%w (%w)", ErrHeadMoved, err)
	}
	v := PullView{}
	if part, ok := errors.AsType[*github.PartError](err); ok {
		s.log.Warn("pull request write made in part", logging.KeyItem, key, "op", w.Op, logging.KeyErr, err.Error())
		v.Warning, v.Unmade = part.Error(), part.Unmade
		if part.Unread {
			held, at, ok, herr := s.store.Pull(key)
			if herr != nil || !ok {
				return PullView{}, err
			}
			v.Pull, v.FetchedAt = held, at
			// what is shown is not what GitHub has now: read it when asked
			s.pub.Publish(ChangedIssue, key)
			return v, nil
		}
	} else if err != nil {
		s.log.Warn("pull request write", logging.KeyItem, key, "op", w.Op, logging.KeyErr, err.Error())
		return PullView{}, err
	}
	at := s.now()
	s.mu.Lock()
	for k, w := range s.written {
		if at.Sub(w) > 10*time.Minute {
			delete(s.written, k)
		}
	}
	s.written[key] = at
	s.mu.Unlock()
	keep(&p.BodyHTML, p.Timeline.Events)
	if err := s.store.PutPull(p, at); err != nil {
		s.log.Warn("keep a written pull request", logging.KeyItem, key, logging.KeyErr, err.Error())
	}
	lists, err := s.store.PutItem(p.Item)
	if err != nil {
		s.log.Warn("keep a written item", logging.KeyItem, key, logging.KeyErr, err.Error())
	}
	s.log.Info("pull request write", logging.KeyItem, key, "op", w.Op, logging.KeyDurationMS, time.Since(start).Milliseconds())
	s.pub.Publish(ChangedIssue, key)
	for _, l := range lists {
		s.pub.Publish(ChangedList, l)
	}
	v.Pull, v.FetchedAt = p, at
	if (w.Op == model.OpReview || w.Op == model.OpThread) && p.HeadOID != w.Head && v.Warning == "" {
		// GitHub has no way to refuse a review or a comment on lines of an
		// older commit: pushed between the head read above and the write,
		// it was sent
		if w.Op == model.OpReview {
			v.Warning = fmt.Sprintf("New commits were pushed while the review was sent: it is of %.7s, and the pull request is now at %.7s. Look at the new changes.", w.Head, p.HeadOID)
		} else {
			v.Warning = fmt.Sprintf("New commits were pushed while the comment was sent: the pull request is now at %.7s, and the comment may be on other lines than those chosen at %.7s. Look at it in the new changes.", p.HeadOID, w.Head)
		}
		s.log.Warn("pull request written as it moved", logging.KeyItem, key, "op", w.Op)
	}
	return v, nil
}

// readAgain reads the pull request repo#number again in the background,
// for the pages to show its new head.
func (s *Syncer) readAgain(repo string, number int) {
	key := store.IssueKey(repo, number)
	s.background("pull "+key, "pull", func(ctx context.Context) error {
		if _, err := s.readPull(ctx, repo, number); err != nil {
			return err
		}
		s.pub.Publish(ChangedIssue, key)
		return nil
	})
}

// threaded says whether w changes the review threads or the pending
// review.
func threaded(w model.Write) bool {
	switch w.Op {
	case model.OpThread, model.OpReply, model.OpResolve, model.OpUnresolve, model.OpDiscard:
		return true
	case model.OpReview:
		return w.Review != ""
	}
	return false
}

// CommitsTTL is how long a pull request's commits are used before they are
// read again: their checks change, and a push adds to them.
const CommitsTTL = time.Minute

type heldCommits struct {
	c  model.Commits
	at time.Time
}

// Commits returns the last commits of a pull request. Those read less than
// CommitsTTL ago are used, unless head, when given, is not the last of
// them: the pull request was pushed to since.
func (s *Syncer) Commits(ctx context.Context, repo string, number int, head string) (model.Commits, error) {
	key := store.IssueKey(repo, number)
	s.mu.Lock()
	h, ok := s.commits[key]
	s.mu.Unlock()
	if ok && s.now().Sub(h.at) < CommitsTTL && (head == "" || lastOID(h.c) == head) {
		return h.c, nil
	}
	c, err := s.gh.Commits(ctx, repo, number)
	if err != nil {
		return model.Commits{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, old := range s.commits {
		if s.now().Sub(old.at) >= CommitsTTL {
			delete(s.commits, k)
		}
	}
	s.commits[key] = heldCommits{c: c, at: s.now()}
	return c, nil
}

func lastOID(c model.Commits) string {
	if len(c.Commits) == 0 {
		return ""
	}
	return c.Commits[len(c.Commits)-1].OID
}

// Viewed returns the paths of a pull request's files the viewer marked as
// viewed. They are read each time: the page holds them while it is open.
func (s *Syncer) Viewed(ctx context.Context, repo string, number int) ([]string, error) {
	return s.gh.Viewed(ctx, repo, number)
}

// SetViewed marks the file at path of the pull request id as viewed, or
// not.
func (s *Syncer) SetViewed(ctx context.Context, id, path string, viewed bool) error {
	err := s.gh.SetViewed(ctx, id, path, viewed)
	if err != nil {
		s.log.Warn("mark a file viewed", logging.KeyErr, err.Error())
	}
	return err
}
