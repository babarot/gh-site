package syncer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/babarot/gh-site/internal/github"
	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/model"
	"github.com/babarot/gh-site/internal/store"
)

// ListTTL is how long a page of a list is shown as read before it is read
// again, in the background, when a page asks for it.
const ListTTL = time.Minute

// StatusTTL is how long a pull request's status is used before it is read
// again. Checks and reviews change it without the pull request's UpdatedAt
// moving, so it goes by time.
const StatusTTL = time.Minute

// List is a list as cache.db holds it.
type List struct {
	Rows []Row
	// Total is how many items GitHub says match.
	Total int
	// More is true when a page after the last held can be read.
	More bool
	// FetchedAt is when the first page was read; zero before it was.
	FetchedAt time.Time
	// Refreshing is true when a page of it is being read in the
	// background: the pages are told when it is done.
	Refreshing bool
}

// Row is one row of a list.
type Row struct {
	Item model.Item
	// Page is the page the row was read on, from 1.
	Page int
	// Stale is true when the row's page was read before the first page
	// was last: it may have left the list since, or moved in it.
	Stale bool
}

// listID names a list in the log: its query is what the user typed, which
// is not logged.
func listID(q string) string {
	h := sha256.Sum256([]byte(q))
	return hex.EncodeToString(h[:4])
}

// List returns the list of items matching q, at most limit, as cache.db
// holds it (which may be more, read for a view with a larger limit), and reads page (from 1) of it from GitHub: now when it is not
// held, with ctx's priority; in the background when it is older than
// ListTTL. A page past the end, or past limit, is not read.
func (s *Syncer) List(ctx context.Context, q string, limit, page int) (List, error) {
	pages, err := s.store.ListPages(q)
	if err != nil {
		return List{}, err
	}
	page = min(max(page, 1), len(pages)+1)
	refreshing := false
	switch {
	case page == len(pages)+1:
		if s.canRead(pages, page, limit) {
			err := s.once(ctx, readKey(q, page), func() error {
				_, err := s.readPage(ctx, q, page)
				return err
			})
			if err != nil {
				return List{}, err
			}
			if pages, err = s.store.ListPages(q); err != nil {
				return List{}, err
			}
		}
	case s.now().Sub(pages[page-1].FetchedAt) >= ListTTL:
		refreshing = true
		s.background(readKey(q, page), "list "+listID(q), func(ctx context.Context) error {
			// The pages are told even when nothing changed: they show when
			// the list was read, and that it is being read. Not after a
			// failure, which they would answer by asking again.
			_, err := s.readPage(ctx, q, page)
			if err == nil {
				s.pub.Publish(ChangedList, q)
			}
			return err
		})
	}
	return s.held(q, limit, pages, refreshing)
}

func readKey(q string, page int) string { return fmt.Sprintf("list %d %s", page, q) }

// canRead says whether page can be read: the one before it says there is
// more, and it starts within limit.
func (s *Syncer) canRead(pages []store.ListPage, page, limit int) bool {
	if (page-1)*github.PageSize >= limit {
		return false
	}
	return page == 1 || pages[page-2].Next != ""
}

// held is the list as cache.db holds it.
func (s *Syncer) held(q string, limit int, pages []store.ListPage, refreshing bool) (List, error) {
	l := List{Refreshing: refreshing}
	if len(pages) == 0 {
		return l, nil
	}
	l.Total, l.FetchedAt = pages[0].Total, pages[0].FetchedAt
	l.More = s.canRead(pages, len(pages)+1, limit)
	ms, err := s.store.ListMembers(q)
	if err != nil {
		return List{}, err
	}
	seen := map[string]bool{}
	for _, m := range ms {
		if len(l.Rows) == limit {
			break
		}
		// A row moved up to a page read again is also still on the page
		// it was on: it is shown once, where it is now
		if seen[m.Item.ID] {
			continue
		}
		seen[m.Item.ID] = true
		p := min(m.Pos/github.PageSize+1, len(pages))
		l.Rows = append(l.Rows, Row{Item: m.Item, Page: p, Stale: pages[p-1].FetchedAt.Before(pages[0].FetchedAt)})
	}
	return l, nil
}

// readPage reads page of the list from GitHub and keeps it in place of
// what the page held. changed says whether the list now differs.
func (s *Syncer) readPage(ctx context.Context, q string, page int) (changed bool, err error) {
	pages, err := s.store.ListPages(q)
	if err != nil {
		return false, err
	}
	after := ""
	if page > 1 {
		if len(pages) < page-1 {
			return false, fmt.Errorf("page %d of a list held to page %d", page, len(pages))
		}
		after = pages[page-2].Next
	}
	before, err := s.store.ListMembers(q)
	if err != nil {
		return false, err
	}
	start := time.Now()
	p, err := s.gh.Search(ctx, q, after)
	if err != nil {
		return false, err
	}
	// The page is kept whole, past limit too: another view may search
	// the same with a larger limit
	first, items := (page-1)*github.PageSize, p.Items
	updated, err := s.store.PutListPage(q, store.ListPage{Page: page, After: after, Next: p.Next, Total: p.Total, FetchedAt: s.now()}, first, items)
	if err != nil {
		return false, err
	}
	after2, err := s.store.ListMembers(q)
	if err != nil {
		return false, err
	}
	s.log.Info("list page read", logging.KeyList, listID(q), logging.KeyPage, page, "rows", len(items), "changed", len(updated),
		logging.KeyCost, p.Cost, logging.KeyDurationMS, time.Since(start).Milliseconds())
	return len(updated) > 0 || !slices.EqualFunc(before, after2, func(a, b store.Member) bool { return a.Item.ID == b.Item.ID }), nil
}

// Statuses are the statuses of the pull requests by their node IDs. Those
// held for less than StatusTTL are used; the rest are read now, with ctx's
// priority.
func (s *Syncer) Statuses(ctx context.Context, ids []string) (map[string]model.PRStatus, error) {
	held, err := s.store.Statuses(ids)
	if err != nil {
		return nil, err
	}
	out := map[string]model.PRStatus{}
	var stale []string
	for _, id := range ids {
		if st, ok := held[id]; ok && s.now().Sub(st.FetchedAt) < StatusTTL {
			out[id] = st.PRStatus
			continue
		}
		stale = append(stale, id)
	}
	for chunk := range slices.Chunk(stale, github.MaxStatuses) {
		sts, err := s.gh.PRStatuses(ctx, chunk)
		if err != nil {
			return nil, err
		}
		if err := s.store.PutStatuses(sts, s.now()); err != nil {
			return nil, err
		}
		for _, st := range sts {
			out[st.ID] = st
		}
	}
	return out, nil
}

// Scope narrows a list to the repositories of one owner.
const (
	// ScopeAll does not narrow.
	ScopeAll = "all"
	// ScopeMe is the user's own repositories.
	ScopeMe = "me"
	// ScopeOrg is "org:" and the organization's login.
	ScopeOrg = "org:"
)

var (
	ownerQualifier = regexp.MustCompile(`(?i)(^|\s)(user|org|repo):\S`)
	login          = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)
)

// Scoped is q narrowed to scope. A query that names its own owner or
// repository (user:, org: or repo:) is left as it is, with applied false:
// both together would match nothing.
func Scoped(q, scope string, v model.Viewer) (query string, applied bool, err error) {
	q = strings.TrimSpace(q)
	var qualifier string
	switch {
	case scope == "" || scope == ScopeAll:
		return q, false, nil
	case scope == ScopeMe:
		if v.Login == "" {
			return "", false, fmt.Errorf("scope me: not known who is logged in")
		}
		qualifier = "user:" + v.Login
	case strings.HasPrefix(scope, ScopeOrg) && login.MatchString(strings.TrimPrefix(scope, ScopeOrg)):
		qualifier = "org:" + strings.TrimPrefix(scope, ScopeOrg)
	default:
		return "", false, fmt.Errorf("scope %q: not me, all or org:<login>", scope)
	}
	if ownerQualifier.MatchString(q) {
		return q, false, nil
	}
	return strings.TrimSpace(q + " " + qualifier), true, nil
}

// CountTTL is how long a count is used before it is read again. The
// sidebar's counts need not be exact, and each read costs a point.
const CountTTL = 5 * time.Minute

type heldCount struct {
	n  int
	at time.Time
}

// Counts returns how many items match each query. Those read less than
// CountTTL ago are used; the rest are read now, with ctx's priority, in as
// few queries as GitHub takes.
func (s *Syncer) Counts(ctx context.Context, queries []string) (map[string]int, error) {
	out := make(map[string]int, len(queries))
	var stale []string
	s.mu.Lock()
	for _, q := range queries {
		if c, ok := s.counts[q]; ok && s.now().Sub(c.at) < CountTTL {
			out[q] = c.n
		} else if !slices.Contains(stale, q) {
			stale = append(stale, q)
		}
	}
	s.mu.Unlock()
	for chunk := range slices.Chunk(stale, github.MaxCounts) {
		ns, err := s.gh.Counts(ctx, chunk)
		if err != nil {
			return nil, err
		}
		s.mu.Lock()
		for i, q := range chunk {
			s.counts[q] = heldCount{n: ns[i], at: s.now()}
			out[q] = ns[i]
		}
		s.mu.Unlock()
	}
	return out, nil
}
