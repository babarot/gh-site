package server

import (
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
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
	out := Pull{Item: item(p.Item), Following: following(p.Following), BodyHTML: s.safe(p.BodyHTML), Milestone: p.Milestone, BaseRef: p.BaseRef, HeadRef: p.HeadRef,
		HeadRepo: p.HeadRepo, HeadOID: p.HeadOID, Merged: p.Merged, MergedBy: p.MergedBy, Mergeable: p.Mergeable,
		MergeState: p.MergeState, ReviewDecision: p.ReviewDecision, Additions: p.Additions, Deletions: p.Deletions,
		ChangedFiles: p.ChangedFiles, Commits: p.Commits, Checks: Checks{State: p.Checks.State, Total: p.Checks.Total, Runs: []Check{}},
		Reviewers: []Reviewer{}, Timeline: s.timelineOf(p.Timeline), Reactions: reactionsOf(p.Reactions),
		FetchedAt: v.FetchedAt.UTC().Format(time.RFC3339), Refreshing: v.Refreshing, Warning: v.Warning, Unmade: v.Unmade,
		Mine: p.Mine, MergeMethods: append([]string{}, p.MergeMethods...), DefaultMethod: p.DefaultMethod,
		AutoMergeAllowed: p.AutoMergeAllowed, ViewerReview: p.ViewerReview,
		Can: PullCan{Update: p.Can.Update, Label: p.Can.Label, Assign: p.Can.Assign, Close: p.Can.Close, Reopen: p.Can.Reopen,
			React: p.Can.React, Merge: p.Can.Merge, EnableAutoMerge: p.Can.EnableAutoMerge, DisableAutoMerge: p.Can.DisableAutoMerge}}
	if a := p.AutoMerge; a != nil {
		out.AutoMerge = &AutoMerge{Method: a.Method, By: a.By}
	}
	if !p.MergedAt.IsZero() {
		out.MergedAt = p.MergedAt.UTC().Format(time.RFC3339)
	}
	for _, c := range p.Checks.Runs {
		out.Checks.Runs = append(out.Checks.Runs, Check{Name: c.Name, Workflow: c.Workflow, Status: c.Status, Conclusion: c.Conclusion,
			URL: c.URL, Description: c.Description, Required: c.Required})
	}
	for _, r := range p.Reviewers {
		out.Reviewers = append(out.Reviewers, Reviewer{Login: r.Login, Team: r.Team, State: r.State, AvatarURL: r.AvatarURL})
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
	if p := v.Pending; p != nil {
		out.Pending = &PendingReview{ID: p.ID, Commit: p.Commit, Comments: p.Comments}
	}
	for _, t := range v.Threads {
		th := Thread{ID: t.ID, Path: t.Path, Side: t.Side, StartSide: t.StartSide, Line: t.Line, StartLine: t.StartLine,
			OriginalLine: t.OriginalLine, Outdated: t.Outdated, Resolved: t.Resolved, ResolvedBy: t.ResolvedBy, DiffHunk: t.DiffHunk,
			Review: t.Review, Total: t.Total, Comments: s.timelineOf(model.Timeline{Events: t.Comments}).Events,
			CanReply: t.CanReply, CanResolve: t.CanResolve, CanUnresolve: t.CanUnresolve}
		out.Threads = append(out.Threads, th)
	}
	writeJSON(w, out)
}

// commits is GET /api/commits?repo=&number=&head=: the last commits of
// a pull request. head, when given, is the commit the page shows; commits
// held from before it are read again.
func (s *Server) commits(w http.ResponseWriter, r *http.Request) {
	repo, n, ok := issueParams(w, r)
	if !ok {
		return
	}
	head := r.URL.Query().Get("head")
	if head != "" && !oid.MatchString(head) {
		fail(w, http.StatusBadRequest, Error{Error: "head is a commit"})
		return
	}
	c, err := s.Backend.Commits(visible(r), repo, n, head)
	if err != nil {
		fail(w, notFoundOr(err), Error{Error: err.Error()})
		return
	}
	out := Commits{Commits: []Commit{}, Total: c.Total}
	for _, k := range c.Commits {
		out.Commits = append(out.Commits, Commit{OID: k.OID, Headline: k.Headline, Author: k.Author, At: k.At.UTC().Format(time.RFC3339),
			URL: k.URL, Checks: k.Checks})
	}
	writeJSON(w, out)
}

// viewed is GET /api/viewed?repo=&number=.
func (s *Server) viewed(w http.ResponseWriter, r *http.Request) {
	repo, n, ok := issueParams(w, r)
	if !ok {
		return
	}
	paths, err := s.Backend.Viewed(visible(r), repo, n)
	if err != nil {
		fail(w, notFoundOr(err), Error{Error: err.Error()})
		return
	}
	writeJSON(w, Viewed{Paths: paths})
}

// maxPath is the longest path a file is marked by.
const maxPath = 4096

// setViewed is POST /api/viewed: it answers 204 when GitHub took it.
func (s *Server) setViewed(w http.ResponseWriter, r *http.Request) {
	var in ViewedWrite
	if !readJSONUpTo(w, r, &in, maxWrite) {
		return
	}
	switch {
	case !repoName.MatchString(in.Repo) || in.Number < 1 || !nodeID.MatchString(in.ID):
		fail(w, http.StatusBadRequest, Error{Error: "repo, number and id name the pull request"})
		return
	case in.Path == "" || len(in.Path) > maxPath:
		fail(w, http.StatusBadRequest, Error{Error: "path names a file"})
		return
	}
	if err := s.Backend.SetViewed(asked(r), in.ID, in.Path, in.Viewed); err != nil {
		fail(w, writeStatus(err), Error{Error: err.Error()})
		return
	}
	w.WriteHeader(http.StatusNoContent)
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

var (
	pullOps = []string{model.OpTitle, model.OpBody, model.OpComment, model.OpEditComment, model.OpDeleteComment, model.OpLabels,
		model.OpAssignees, model.OpMilestone, model.OpClose, model.OpReopen, model.OpReact, model.OpReviewers, model.OpReady,
		model.OpDraft, model.OpMerge, model.OpAutoMerge, model.OpNoAutoMerge, model.OpReview, model.OpThread, model.OpReply,
		model.OpResolve, model.OpUnresolve, model.OpDiscard, model.OpSubscribe}
	sides   = []string{"LEFT", "RIGHT"}
	methods = []string{"", "MERGE", "SQUASH", "REBASE"}
	events  = []string{"APPROVE", "REQUEST_CHANGES", "COMMENT"}
	// reviewerName is a login, or org/team for a team.
	reviewerName = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})(?:/[A-Za-z0-9._-]{1,100})?$`)
)

// checkPull says what is wrong with a write to a pull request, before it
// is sent.
func checkPull(in PullWrite) string {
	headed := in.Op == model.OpMerge || in.Op == model.OpAutoMerge || in.Op == model.OpReview || in.Op == model.OpThread
	switch {
	case !slices.Contains(pullOps, in.Op):
		return "no such op: " + in.Op
	case !repoName.MatchString(in.Repo):
		return "repo is owner/name"
	case in.Number < 1 || !nodeID.MatchString(in.ID):
		return "number and id name the pull request"
	case in.Op == model.OpTitle && in.Title == "":
		return "a pull request needs a title"
	case (in.Op == model.OpComment || in.Op == model.OpEditComment) && in.Body == "":
		return "a comment needs a body"
	case in.Op == model.OpReact && !slices.Contains(contents, in.Content):
		return "no such reaction: " + in.Content
	case headed && !oid.MatchString(in.Head):
		return "head is the commit the page showed"
	case !slices.Contains(methods, in.Method):
		return "no such merge method: " + in.Method
	case in.Op == model.OpReview && !slices.Contains(events, in.Event):
		return "no such review: " + in.Event
	case in.Op == model.OpReview && in.Event != "APPROVE" && in.Body == "" && in.Review == "":
		return "this review needs a body"
	case in.Review != "" && !nodeID.MatchString(in.Review):
		return "review is the pending review's ID"
	case (in.Op == model.OpThread || in.Op == model.OpReply) && in.Body == "":
		return "a comment needs a body"
	case (in.Op == model.OpReply || in.Op == model.OpResolve || in.Op == model.OpUnresolve || in.Op == model.OpDiscard) && in.Target == "":
		return "target is the thread or review"
	}
	if in.Op == model.OpThread {
		switch {
		case in.Path == "" || len(in.Path) > 4096 || strings.ContainsRune(in.Path, 0):
			return "path is the file's"
		case in.Line < 1 || !slices.Contains(sides, in.Side):
			return "line and side place the comment"
		case in.StartLine != 0 && (in.StartLine < 1 || !slices.Contains(sides, in.StartSide) || in.StartSide == in.Side && in.StartLine >= in.Line):
			return "startLine and startSide begin a range before line"
		}
	}
	names := slices.Concat(in.Add, in.Remove)
	if in.Op == model.OpReviewers {
		for _, n := range names {
			if !reviewerName.MatchString(n) {
				return "not a login or team: " + n
			}
		}
		names = nil
	}
	for _, id := range append(names, in.Target) {
		if id != "" && !nodeID.MatchString(id) {
			return "not an ID: " + id
		}
	}
	return ""
}

// writePull is POST /api/pull/write.
func (s *Server) writePull(w http.ResponseWriter, r *http.Request) {
	var in PullWrite
	if !readJSONUpTo(w, r, &in, maxWrite) {
		return
	}
	if why := checkPull(in); why != "" {
		fail(w, http.StatusBadRequest, Error{Error: why})
		return
	}
	v, err := s.Backend.WritePull(asked(r), in.Repo, in.Number, model.Write{
		Op: in.Op, ID: in.ID, Title: in.Title, Body: in.Body, Add: in.Add, Remove: in.Remove, Target: in.Target,
		Content: in.Content, Undo: in.Undo, Head: in.Head, Method: in.Method, Event: in.Event, Review: in.Review,
		Path: in.Path, Line: in.Line, Side: in.Side, StartLine: in.StartLine, StartSide: in.StartSide,
	})
	if errors.Is(err, syncer.ErrHeadMoved) {
		fail(w, http.StatusConflict, Error{Error: err.Error(), HeadMoved: true})
		return
	}
	if err != nil {
		fail(w, writeStatus(err), Error{Error: err.Error()})
		return
	}
	writeJSON(w, s.pullOf(v))
}
