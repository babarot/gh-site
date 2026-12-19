package syncer

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/babarot/gh-site/internal/diff"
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
}

// ThreadsView are the review threads of a pull request as held.
type ThreadsView struct {
	Threads    []model.Thread
	Total      int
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

func (s *Syncer) readPull(ctx context.Context, repo string, number int) (PullView, error) {
	start := time.Now()
	p, err := s.gh.Pull(ctx, repo, number)
	if err != nil {
		return PullView{}, err
	}
	at := s.now()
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
	ts, total, at, ok, err := s.store.Threads(key)
	if err != nil {
		s.log.Warn("read review threads from the cache", logging.KeyItem, key, logging.KeyErr, err.Error())
		ok = false
	}
	if ok {
		v := ThreadsView{Threads: ts, Total: total, FetchedAt: at}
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
	ts, total, err := s.gh.Threads(ctx, repo, number)
	if err != nil {
		return ThreadsView{}, err
	}
	for i := range ts {
		for j := range ts[i].Comments {
			ts[i].Comments[j].BodyHTML = sanitize.Attachments(ts[i].Comments[j].BodyHTML)
		}
	}
	at := s.now()
	key := store.IssueKey(repo, number)
	if err := s.store.PutThreads(key, ts, total, at); err != nil {
		return ThreadsView{}, err
	}
	s.log.Info("review threads read", logging.KeyItem, key, "threads", len(ts), logging.KeyDurationMS, time.Since(start).Milliseconds())
	return ThreadsView{Threads: ts, Total: total, FetchedAt: at}, nil
}

// Diff returns the diff of the pull request repo#number at head, without
// its hunks. It is read from GitHub by the commit, once, and kept: a push
// to the pull request after does not change it. An empty head is the
// head of the pull request as held.
func (s *Syncer) Diff(ctx context.Context, repo string, number int, head string) (model.Diff, error) {
	key := store.IssueKey(repo, number)
	pv, err := s.Pull(ctx, repo, number)
	if err != nil {
		return model.Diff{}, err
	}
	if head == "" {
		head = pv.Pull.HeadOID
	}
	if d, ok, err := s.store.Diff(key, head); err == nil && ok {
		return d, nil
	}
	if err := s.readDiff(ctx, repo, number, pv.Pull.DiffBase, head); err != nil {
		return model.Diff{}, err
	}
	d, ok, err := s.store.Diff(key, head)
	if err != nil {
		return model.Diff{}, err
	}
	if !ok {
		return model.Diff{}, fmt.Errorf("diff of %s at %s: not kept", key, head)
	}
	return d, nil
}

// readDiff reads the diff of repo#number between the commits base and
// head from GitHub, once at a time, and keeps it.
func (s *Syncer) readDiff(ctx context.Context, repo string, number int, base, head string) error {
	key := store.IssueKey(repo, number)
	return s.once(ctx, "diff "+key+"@"+head, func() error {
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
// same commits when it was let go since.
func (s *Syncer) DiffFile(ctx context.Context, repo string, number int, base, head string, i int) (model.DiffFile, error) {
	key := store.IssueKey(repo, number)
	d, ok, err := s.store.Diff(key, head)
	if err != nil {
		return model.DiffFile{}, err
	}
	if !ok || d.Base != base {
		if err := s.readDiff(ctx, repo, number, base, head); err != nil {
			return model.DiffFile{}, err
		}
		if d, ok, err = s.store.Diff(key, head); err != nil {
			return model.DiffFile{}, err
		}
		if !ok {
			return model.DiffFile{}, fmt.Errorf("diff of %s at %s: not kept", key, head)
		}
	}
	if i < 0 || i >= len(d.Files) {
		return model.DiffFile{}, ErrNoSuchFile
	}
	patch, ok, err := s.store.DiffPatch(key, d.Head, i)
	if err != nil {
		return model.DiffFile{}, err
	}
	if !ok {
		// let go since Diff read it: read again, by the same commits
		if err := s.readDiff(ctx, repo, number, d.Base, d.Head); err != nil {
			return model.DiffFile{}, err
		}
		if patch, ok, err = s.store.DiffPatch(key, d.Head, i); err != nil {
			return model.DiffFile{}, err
		}
		if !ok {
			return model.DiffFile{}, fmt.Errorf("file %d of the diff of %s at %s: not kept", i, key, d.Head)
		}
	}
	f := d.Files[i]
	f.Hunks = diff.Parse(patch)
	return f, nil
}
