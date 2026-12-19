package syncer

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/model"
	"github.com/babarot/gh-site/internal/sched"
	"github.com/babarot/gh-site/internal/store"
)

// ReposTTL is how long the repository list read is kept before it is read
// again: repositories come and go seldom, and the list is read in pages of
// 100 at a point each.
const ReposTTL = 24 * time.Hour

// retryRepos is how long after a read of the repository list failed, or
// was held for want of points, it is not started again.
const retryRepos = 5 * time.Minute

// Repos is the repository list as held, and how reading it goes.
type Repos struct {
	Repos []model.Repo
	// Reading is true while the list is read; Done of Total are read.
	Reading     bool
	Done, Total int
	// Finished is when the last read ended; zero before any did.
	Finished time.Time
}

// Repos returns the repository list held, and starts reading it in the
// background when it never was, or was more than ReposTTL ago, or a read
// stopped before it ended, unless that was less than retryRepos ago.
// Repositories of the owners in SearchOnly are not kept.
func (s *Syncer) Repos() (Repos, error) {
	sync, ok, err := s.store.RepoSync()
	if err != nil {
		return Repos{}, err
	}
	reading := s.running("repos")
	s.mu.Lock()
	failed := s.reposFailed
	s.mu.Unlock()
	due := !ok || sync.Finished.IsZero() || s.now().Sub(sync.Finished) >= ReposTTL
	if !reading && due && s.now().Sub(failed) >= retryRepos {
		reading = true
		s.background("repos", "repositories", func(ctx context.Context) error {
			err := s.readRepos(ctx)
			if err != nil {
				s.mu.Lock()
				s.reposFailed = s.now()
				s.mu.Unlock()
			}
			return err
		})
	}
	rs, err := s.store.Repos()
	if err != nil {
		return Repos{}, err
	}
	return Repos{Repos: rs, Reading: reading, Done: sync.Done, Total: sync.Total, Finished: sync.Finished}, nil
}

// readRepos reads the repository list page by page, going on from where a
// read stopped, and tells the pages after each. Then it reads which
// repositories the user committed to, when that is old.
func (s *Syncer) readRepos(ctx context.Context) error {
	sync, ok, err := s.store.RepoSync()
	if err != nil {
		return err
	}
	if !ok || !sync.Finished.IsZero() || sync.Next == "" {
		sync = store.RepoSync{Gen: sync.Gen + 1, Started: s.now()}
	}
	skip := map[string]bool{}
	for _, o := range s.SearchOnly {
		skip[strings.ToLower(o)] = true
	}
	for {
		start := time.Now()
		p, err := s.gh.Repos(ctx, sync.Next)
		if err != nil {
			// Held for want of points, the read goes on next time
			if errors.Is(err, sched.ErrHeld) {
				s.log.Info("repositories read held", logging.KeyErr, err.Error())
			}
			return err
		}
		var keep []model.Repo
		for _, r := range p.Repos {
			if !skip[strings.ToLower(model.Owner(r.Name))] {
				keep = append(keep, r)
			}
		}
		sync.Next, sync.Total, sync.Done = p.Next, p.Total, sync.Done+len(p.Repos)
		if p.Next == "" {
			sync.Finished = s.now()
		}
		if err := s.store.PutRepos(sync, keep); err != nil {
			return err
		}
		s.log.Info("repositories page read", "done", sync.Done, "total", sync.Total, logging.KeyDurationMS, time.Since(start).Milliseconds())
		s.pub.Publish(ChangedRepos, "")
		if p.Next == "" {
			break
		}
	}
	if _, at, ok, err := s.store.Contributed(); err == nil && (!ok || s.now().Sub(at) >= ReposTTL) {
		rs, err := s.gh.Contributed(ctx)
		if err != nil {
			return err
		}
		if err := s.store.PutContributed(rs, s.now()); err != nil {
			return err
		}
		s.pub.Publish(ChangedRepos, "")
	}
	return nil
}

// Active are the repositories with activity of the user's: those of the
// issues and pull requests the lists hold, then those committed to in the
// last year. At most n.
func (s *Syncer) Active(n int) ([]string, error) {
	items, err := s.store.ItemRepos()
	if err != nil {
		return nil, err
	}
	commits, _, _, err := s.store.Contributed()
	if err != nil {
		return nil, err
	}
	var out []string
	seen := map[string]bool{}
	for _, r := range append(items, commits...) {
		if k := strings.ToLower(r); !seen[k] && len(out) < n {
			seen[k] = true
			out = append(out, r)
		}
	}
	return out, nil
}

// FindRepos are the repositories held whose names match q, best first, at
// most n, archived ones left out. When there are SearchOnly owners, GitHub
// is searched for theirs too, with ctx's priority; if that fails, the held
// ones are returned with the error.
func (s *Syncer) FindRepos(ctx context.Context, q string, n int) ([]model.Repo, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, nil
	}
	rs, err := s.store.Repos()
	if err != nil {
		return nil, err
	}
	type scored struct {
		r     model.Repo
		score int
	}
	var found []scored
	for _, r := range rs {
		if r.Archived {
			continue
		}
		if sc := Match(r.Name, q); sc > 0 {
			found = append(found, scored{r, sc})
		}
	}
	sort.SliceStable(found, func(i, j int) bool {
		if found[i].score != found[j].score {
			return found[i].score > found[j].score
		}
		return found[i].r.PushedAt.After(found[j].r.PushedAt)
	})
	var out []model.Repo
	for _, f := range found[:min(n, len(found))] {
		out = append(out, f.r)
	}
	if len(s.SearchOnly) == 0 || len(out) >= n {
		return out, nil
	}
	var query strings.Builder
	query.WriteString(q + " in:name archived:false")
	for _, o := range s.SearchOnly {
		query.WriteString(" user:" + o)
	}
	more, err := s.gh.SearchRepos(ctx, query.String())
	if err != nil {
		return out, err
	}
	for _, r := range more {
		if len(out) < n && !slices.ContainsFunc(out, func(x model.Repo) bool { return strings.EqualFold(x.Name, r.Name) }) {
			out = append(out, r)
		}
	}
	return out, nil
}

// Match scores how well a repository's owner/name matches what was typed:
// 0 for not at all. Every word must match; the name matching exactly
// scores most, then the name starting with it, then containing it, then
// its letters appearing in order.
func Match(name, q string) int {
	name = strings.ToLower(name)
	_, short, _ := strings.Cut(name, "/")
	total := 0
	for w := range strings.FieldsSeq(strings.ToLower(q)) {
		var sc int
		switch {
		case short == w || name == w:
			sc = 1000
		case strings.HasPrefix(short, w):
			sc = 800
		case strings.HasPrefix(name, w):
			sc = 700
		case strings.Contains(name, w):
			sc = 500 - strings.Index(name, w)
		default:
			sc = subsequence(short, w)
		}
		if sc <= 0 {
			return 0
		}
		total += sc
	}
	return total
}

// subsequence scores w's letters appearing in s in order, fewer letters
// between them better; 0 when they do not, or are too far apart to be
// what was meant.
func subsequence(s, w string) int {
	gaps, i := 0, 0
	for _, r := range w {
		j := strings.IndexRune(s[i:], r)
		if j < 0 {
			return 0
		}
		gaps += j
		i += j + len(string(r))
	}
	if gaps > 2*len(w) {
		return 0
	}
	return max(1, 300-gaps)
}
