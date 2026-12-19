package server

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/babarot/gh-site/internal/github"
	"github.com/babarot/gh-site/internal/model"
	"github.com/babarot/gh-site/internal/syncer"
)

// oid is a commit's ID, as a head is asked for by.
var oid = regexp.MustCompile(`^[0-9a-f]{40}$`)

// pull is GET /api/pull?repo=&number=.
func (s *Server) pull(w http.ResponseWriter, r *http.Request) {
	repo, n, ok := issueParams(w, r)
	if !ok {
		return
	}
	v, err := s.Backend.Pull(visible(r), repo, n)
	if err != nil {
		fail(w, notFoundOr(err), Error{Error: err.Error()})
		return
	}
	writeJSON(w, s.pullOf(v))
}

func (s *Server) pullOf(v syncer.PullView) Pull {
	p := v.Pull
	out := Pull{Item: item(p.Item), BodyHTML: s.safe(p.BodyHTML), Milestone: p.Milestone, BaseRef: p.BaseRef, HeadRef: p.HeadRef,
		HeadRepo: p.HeadRepo, HeadOID: p.HeadOID, Merged: p.Merged, MergedBy: p.MergedBy, Mergeable: p.Mergeable,
		MergeState: p.MergeState, ReviewDecision: p.ReviewDecision, Additions: p.Additions, Deletions: p.Deletions,
		ChangedFiles: p.ChangedFiles, Commits: p.Commits, Checks: Checks{State: p.Checks.State, Total: p.Checks.Total, Runs: []Check{}},
		Reviewers: []Reviewer{}, Timeline: s.timelineOf(p.Timeline), Reactions: reactionsOf(p.Reactions),
		FetchedAt: v.FetchedAt.UTC().Format(time.RFC3339), Refreshing: v.Refreshing}
	if !p.MergedAt.IsZero() {
		out.MergedAt = p.MergedAt.UTC().Format(time.RFC3339)
	}
	for _, c := range p.Checks.Runs {
		out.Checks.Runs = append(out.Checks.Runs, Check{Name: c.Name, Workflow: c.Workflow, Status: c.Status, Conclusion: c.Conclusion,
			URL: c.URL, Description: c.Description, Required: c.Required})
	}
	for _, r := range p.Reviewers {
		out.Reviewers = append(out.Reviewers, Reviewer{Login: r.Login, Team: r.Team, State: r.State})
	}
	return out
}

// threads is GET /api/threads?repo=&number=.
func (s *Server) threads(w http.ResponseWriter, r *http.Request) {
	repo, n, ok := issueParams(w, r)
	if !ok {
		return
	}
	v, err := s.Backend.Threads(visible(r), repo, n)
	if err != nil {
		fail(w, notFoundOr(err), Error{Error: err.Error()})
		return
	}
	out := Threads{Threads: []Thread{}, Total: v.Total, FetchedAt: v.FetchedAt.UTC().Format(time.RFC3339), Refreshing: v.Refreshing}
	for _, t := range v.Threads {
		th := Thread{ID: t.ID, Path: t.Path, Side: t.Side, Line: t.Line, StartLine: t.StartLine, OriginalLine: t.OriginalLine,
			Outdated: t.Outdated, Resolved: t.Resolved, ResolvedBy: t.ResolvedBy, DiffHunk: t.DiffHunk, Review: t.Review,
			Total: t.Total, Comments: s.timelineOf(model.Timeline{Events: t.Comments}).Events}
		out.Threads = append(out.Threads, th)
	}
	writeJSON(w, out)
}

// diffParams reads ?repo=&number=&head=, where head may be left out for
// the pull request's own.
func diffParams(w http.ResponseWriter, r *http.Request) (string, int, string, bool) {
	repo, n, ok := issueParams(w, r)
	if !ok {
		return "", 0, "", false
	}
	head := r.URL.Query().Get("head")
	if head != "" && !oid.MatchString(head) {
		fail(w, http.StatusBadRequest, Error{Error: "head is not a commit"})
		return "", 0, "", false
	}
	return repo, n, head, true
}

// diff is GET /api/diff?repo=&number=&head=.
func (s *Server) diff(w http.ResponseWriter, r *http.Request) {
	repo, n, head, ok := diffParams(w, r)
	if !ok {
		return
	}
	d, err := s.Backend.Diff(visible(r), repo, n, head)
	if errors.Is(err, github.ErrDiffTooLarge) {
		writeJSON(w, Diff{Head: head, Files: []DiffFile{}, TooLarge: true})
		return
	}
	if err != nil {
		fail(w, notFoundOr(err), Error{Error: err.Error()})
		return
	}
	out := Diff{Head: d.Head, Base: d.Base, Files: []DiffFile{}}
	for _, f := range d.Files {
		out.Files = append(out.Files, diffFileOf(f))
	}
	writeJSON(w, out)
}

// diffFile is GET /api/diff/file?repo=&number=&base=&head=&index=, where
// base and head are those GET /api/diff answered with; without base, the
// pull request's.
func (s *Server) diffFile(w http.ResponseWriter, r *http.Request) {
	repo, n, head, ok := diffParams(w, r)
	if !ok {
		return
	}
	base := r.URL.Query().Get("base")
	i, err := strconv.Atoi(r.URL.Query().Get("index"))
	if err != nil || head == "" || len(base) > 255 {
		fail(w, http.StatusBadRequest, Error{Error: "no head or index"})
		return
	}
	f, err := s.Backend.DiffFile(visible(r), repo, n, base, head, i)
	if errors.Is(err, syncer.ErrNoSuchFile) {
		fail(w, http.StatusNotFound, Error{Error: err.Error()})
		return
	}
	if err != nil {
		fail(w, notFoundOr(err), Error{Error: err.Error()})
		return
	}
	out := diffFileOf(f)
	out.Hunks = []Hunk{}
	for _, h := range f.Hunks {
		hk := Hunk{OldStart: h.OldStart, OldLines: h.OldLines, NewStart: h.NewStart, NewLines: h.NewLines, Section: h.Section, Lines: make([]DiffLine, len(h.Lines))}
		for j, l := range h.Lines {
			hk.Lines[j] = DiffLine{Kind: string(l.Kind), Old: l.Old, New: l.New, Text: l.Text}
		}
		out.Hunks = append(out.Hunks, hk)
	}
	writeJSON(w, out)
}

func diffFileOf(f model.DiffFile) DiffFile {
	return DiffFile{Path: f.Path, OldPath: f.OldPath, Status: f.Status, Binary: f.Binary, Additions: f.Additions, Deletions: f.Deletions, Lines: f.Lines}
}
