package server

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/babarot/gh-site/internal/model"
	"github.com/babarot/gh-site/internal/syncer"
)

// Bounds of what a page may ask for.
const (
	defaultLimit = 100
	maxLimit     = 1000
	maxStatuses  = 100
	// maxCountQueries is the most queries a list asks to count at once.
	maxCountQueries = 4
)

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func (s *Server) views(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, Views{Views: nonNil(s.Views)})
}

// search is GET /api/search?q=&scope=&limit=&page=: the list of the query
// narrowed to the scope, reading page of it from GitHub when it is not
// held or is old.
func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		fail(w, http.StatusBadRequest, Error{Error: "no query"})
		return
	}
	limit, ok := intParam(w, r, "limit", defaultLimit, 1, maxLimit)
	if !ok {
		return
	}
	page, ok := intParam(w, r, "page", 1, 1, maxLimit)
	if !ok {
		return
	}
	ctx := visible(r)
	var v model.Viewer
	if scope := r.URL.Query().Get("scope"); scope == syncer.ScopeMe {
		var err error
		if v, err = s.Backend.Viewer(ctx); err != nil {
			fail(w, http.StatusBadGateway, Error{Error: err.Error()})
			return
		}
	}
	query, scoped, err := syncer.Scoped(q, r.URL.Query().Get("scope"), v)
	if err != nil {
		fail(w, http.StatusBadRequest, Error{Error: err.Error()})
		return
	}
	l, err := s.Backend.List(ctx, query, limit, page)
	if err != nil {
		fail(w, http.StatusBadGateway, Error{Error: err.Error()})
		return
	}
	out := SearchResult{Query: query, Scoped: scoped, Rows: []Row{}, Total: l.Total, More: l.More, Refreshing: l.Refreshing}
	if !l.FetchedAt.IsZero() {
		out.FetchedAt = l.FetchedAt.UTC().Format(time.RFC3339)
	}
	for _, row := range l.Rows {
		out.Rows = append(out.Rows, Row{Item: item(row.Item), Page: row.Page, Stale: row.Stale})
	}
	writeJSON(w, out)
}

// counts is GET /api/counts?scope=&q=: how many items each view has,
// narrowed to the scope, for the sidebar, and each query q (at most a few),
// for a list's Open and Closed.
func (s *Server) counts(w http.ResponseWriter, r *http.Request) {
	ctx := visible(r)
	scope := r.URL.Query().Get("scope")
	var v model.Viewer
	if scope == syncer.ScopeMe {
		var err error
		if v, err = s.Backend.Viewer(ctx); err != nil {
			fail(w, http.StatusBadGateway, Error{Error: err.Error()})
			return
		}
	}
	asked := r.URL.Query()["q"]
	if len(asked) > maxCountQueries {
		fail(w, http.StatusBadRequest, Error{Error: "more than " + strconv.Itoa(maxCountQueries) + " queries at once"})
		return
	}
	ids := map[string]string{}
	var queries []string
	scoped := map[string]string{}
	for _, q := range asked {
		sq, _, err := syncer.Scoped(q, scope, v)
		if err != nil || strings.TrimSpace(q) == "" {
			fail(w, http.StatusBadRequest, Error{Error: "query " + strconv.Quote(q) + " cannot be counted"})
			return
		}
		scoped[q] = sq
		queries = append(queries, sq)
	}
	for _, view := range s.Views {
		q, _, err := syncer.Scoped(view.Query, scope, v)
		if err != nil {
			fail(w, http.StatusBadRequest, Error{Error: err.Error()})
			return
		}
		ids[view.ID] = q
		queries = append(queries, q)
	}
	n, err := s.Backend.Counts(ctx, queries)
	if err != nil {
		fail(w, http.StatusBadGateway, Error{Error: err.Error()})
		return
	}
	out := Counts{Counts: map[string]int{}}
	for id, q := range ids {
		out.Counts[id] = n[q]
	}
	if len(asked) > 0 {
		out.Queries = map[string]int{}
		for q, sq := range scoped {
			out.Queries[q] = n[sq]
		}
	}
	writeJSON(w, out)
}

func intParam(w http.ResponseWriter, r *http.Request, name string, def, lo, hi int) (int, bool) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return def, true
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < lo || n > hi {
		fail(w, http.StatusBadRequest, Error{Error: name + " is not a number between " + strconv.Itoa(lo) + " and " + strconv.Itoa(hi)})
		return 0, false
	}
	return n, true
}

func item(it model.Item) Item {
	out := Item{ID: it.ID, Repo: it.Repo, Number: it.Number, PR: it.PR, State: it.State, Draft: it.Draft, Title: it.Title,
		Author: it.Author, AuthorAvatarURL: it.AuthorAvatarURL, Labels: []Label{}, Assignees: nonNil(it.Assignees), Comments: it.Comments,
		CreatedAt: it.CreatedAt.UTC().Format(time.RFC3339), UpdatedAt: it.UpdatedAt.UTC().Format(time.RFC3339)}
	for _, l := range it.Labels {
		out.Labels = append(out.Labels, Label{Name: l.Name, Color: l.Color})
	}
	return out
}

// statuses is GET /api/statuses?ids=: the statuses of the pull requests on
// screen, by node ID, comma separated.
func (s *Server) statuses(w http.ResponseWriter, r *http.Request) {
	var ids []string
	for id := range strings.SplitSeq(r.URL.Query().Get("ids"), ",") {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) > maxStatuses {
		fail(w, http.StatusBadRequest, Error{Error: "more than " + strconv.Itoa(maxStatuses) + " pull requests at once"})
		return
	}
	sts, err := s.Backend.Statuses(visible(r), ids)
	if err != nil {
		fail(w, http.StatusBadGateway, Error{Error: err.Error()})
		return
	}
	out := Statuses{Statuses: map[string]PRStatus{}}
	for id, st := range sts {
		out.Statuses[id] = PRStatus{Checks: st.Checks, Review: st.Review, Mergeable: st.Mergeable, HeadOID: st.HeadOID, Additions: st.Additions, Deletions: st.Deletions}
	}
	writeJSON(w, out)
}
