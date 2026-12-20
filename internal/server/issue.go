package server

import (
	"container/list"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/babarot/gh-site/internal/github"
	"github.com/babarot/gh-site/internal/model"
	"github.com/babarot/gh-site/internal/sanitize"
	"github.com/babarot/gh-site/internal/syncer"
)

// proxyPath is where the page loads GitHub's images from: /proxy?u=<URL>.
const proxyPath = "/proxy"

// proxyCSP keeps a file from the proxy from running, should it be opened
// as a page: an SVG can hold a script, and anyone can put one on
// raw.githubusercontent.com.
const proxyCSP = "sandbox; default-src 'none'; style-src 'unsafe-inline'"

// Files are kept in memory for fileTTL, fileBytes of them at most: the
// same badges and pictures show again and again as pages are opened.
const (
	fileTTL   = 10 * time.Minute
	fileBytes = 64 << 20
)

func proxied(u string) string {
	return proxyPath + "?u=" + url.QueryEscape(u)
}

func (s *Server) safe(raw string) string {
	return sanitize.HTML(raw, sanitize.Options{Host: s.GitHubHost, Proxy: proxied})
}

func following(f model.Following) Following {
	out := Following{Subscription: f.Subscription, CanSubscribe: f.CanSubscribe, NoScope: f.NoScope, Participants: nonNil(f.Participants),
		ParticipantCount: f.ParticipantCount, Linked: []IssueRef{}}
	for _, r := range f.Linked {
		out.Linked = append(out.Linked, *ref(&r))
	}
	return out
}

func ref(r *model.Ref) *IssueRef {
	if r == nil {
		return nil
	}
	return &IssueRef{ID: r.ID, Repo: r.Repo, Number: r.Number, PR: r.PR, Title: r.Title, State: r.State, Draft: r.Draft}
}

func (s *Server) timelineOf(tl model.Timeline) Timeline {
	out := Timeline{Events: []IssueEvent{}, Total: tl.Total, Before: tl.Before}
	for _, e := range tl.Events {
		ev := IssueEvent{ID: e.ID, Kind: e.Kind, Actor: e.Actor, ActorAvatarURL: e.ActorAvatarURL, At: e.At.UTC().Format(time.RFC3339), Edited: e.Edited,
			Association: e.Association, Subject: e.Subject, From: e.From, To: e.To, Ref: ref(e.Ref), Commit: e.Commit,
			CommitTitle: e.CommitTitle, CommitURL: e.CommitURL, WillClose: e.WillClose, Reason: e.Reason, Reactions: reactionsOf(e.Reactions),
			CanEdit: e.CanEdit, CanDelete: e.CanDelete, State: e.State, Threads: e.Threads}
		if e.BodyHTML != "" {
			ev.BodyHTML = s.safe(e.BodyHTML)
		}
		if e.Label != nil {
			ev.Label = &Label{Name: e.Label.Name, Color: e.Label.Color}
		}
		out.Events = append(out.Events, ev)
	}
	return out
}

func reactionsOf(rs []model.Reaction) []Reaction {
	out := []Reaction{}
	for _, r := range rs {
		out = append(out, Reaction{Content: r.Content, Count: r.Count, Mine: r.Mine})
	}
	return out
}

// issueParams reads ?repo=owner/name&number=.
func issueParams(w http.ResponseWriter, r *http.Request) (string, int, bool) {
	q := r.URL.Query()
	repo := q.Get("repo")
	n, err := strconv.Atoi(q.Get("number"))
	if !repoName.MatchString(repo) || err != nil || n < 1 {
		fail(w, http.StatusBadRequest, Error{Error: "repo is owner/name and number a number from 1"})
		return "", 0, false
	}
	return repo, n, true
}

func notFoundOr(err error) int {
	if errors.Is(err, github.ErrNotFound) {
		return http.StatusNotFound
	}
	return http.StatusBadGateway
}

// issue is GET /api/issue?repo=&number=.
func (s *Server) issue(w http.ResponseWriter, r *http.Request) {
	repo, n, ok := issueParams(w, r)
	if !ok {
		return
	}
	v, err := s.Backend.Issue(visible(r), repo, n)
	if err != nil {
		fail(w, notFoundOr(err), Error{Error: err.Error()})
		return
	}
	writeJSON(w, s.issueOf(v))
}

// issueOf is an issue as the API answers with it.
func (s *Server) issueOf(v syncer.IssueView) Issue {
	is := v.Issue
	out := Issue{Item: item(is.Item), Following: following(is.Following), SubIssues: []IssueRef{}, Projects: []ProjectItem{}, Timeline: Timeline{Events: []IssueEvent{}},
		Reactions: []Reaction{}, FetchedAt: v.FetchedAt.UTC().Format(time.RFC3339), Refreshing: v.Refreshing, Warning: v.Warning, Unmade: v.Unmade}
	if is.PR {
		return out
	}
	out.StateReason, out.BodyHTML, out.Milestone, out.Type, out.TypeColor = is.StateReason, s.safe(is.BodyHTML), is.Milestone, is.Type, is.TypeColor
	out.Parent, out.SubTotal, out.SubDone, out.ProjectsUnread = ref(is.Parent), is.SubTotal, is.SubDone, is.ProjectsUnread
	out.ProjectsReadOnly, out.Reactions = is.ProjectsReadOnly, reactionsOf(is.Reactions)
	c := is.Can
	out.Can = IssueCan{Update: c.Update, Label: c.Label, Assign: c.Assign, Milestone: c.Milestone, Type: c.Type, Close: c.Close, Reopen: c.Reopen, React: c.React}
	for _, sub := range is.SubIssues {
		out.SubIssues = append(out.SubIssues, *ref(&sub))
	}
	for _, p := range is.Projects {
		pi := ProjectItem{ItemID: p.ItemID, ProjectID: p.ProjectID, Project: p.Project, Number: p.Number, URL: p.URL, Fields: []ProjectField{}}
		for _, f := range p.Fields {
			pi.Fields = append(pi.Fields, ProjectField{Field: f.Field, Value: f.Value, Color: f.Color, FieldID: f.FieldID, OptionID: f.OptionID})
		}
		out.Projects = append(out.Projects, pi)
	}
	out.Timeline = s.timelineOf(is.Timeline)
	return out
}

// timeline is GET /api/timeline?repo=&number=&before=: the events before
// the cursor.
func (s *Server) timeline(w http.ResponseWriter, r *http.Request) {
	repo, n, ok := issueParams(w, r)
	if !ok {
		return
	}
	before := r.URL.Query().Get("before")
	if before == "" {
		fail(w, http.StatusBadRequest, Error{Error: "no before"})
		return
	}
	tl, err := s.Backend.OlderEvents(visible(r), repo, n, before)
	if err != nil {
		fail(w, notFoundOr(err), Error{Error: err.Error()})
		return
	}
	writeJSON(w, s.timelineOf(tl))
}

// proxy is GET /proxy?u=: an image of GitHub's, read with the token where
// GitHub needs it.
func (s *Server) proxy(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", proxyCSP)
	u := r.URL.Query().Get("u")
	c := s.files()
	f, ok := c.get(u)
	if !ok {
		var err error
		f, err = s.Backend.File(visible(r), u)
		he, isHTTP := errors.AsType[*github.HTTPError](err)
		switch {
		case errors.Is(err, github.ErrNotAllowed):
			http.Error(w, "not an image on GitHub", http.StatusForbidden)
			return
		case isHTTP && he.Status == http.StatusNotFound:
			http.Error(w, "GitHub has no such image", http.StatusNotFound)
			return
		case err != nil:
			http.Error(w, "could not read the image from GitHub", http.StatusBadGateway)
			return
		}
		c.put(u, f)
	}
	h.Set("Content-Type", f.Type)
	h.Set("Cache-Control", "private, max-age="+strconv.Itoa(int(fileTTL.Seconds())))
	_, _ = w.Write(f.Body)
}

func (s *Server) files() *fileCache {
	s.filesOnce.Do(func() {
		s.filesv = &fileCache{max: fileBytes, ttl: fileTTL, byURL: map[string]*list.Element{}, order: list.New(), now: time.Now}
	})
	return s.filesv
}

// fileCache keeps the files read last, up to max bytes, each for ttl.
type fileCache struct {
	max int
	ttl time.Duration
	now func() time.Time

	mu    sync.Mutex
	size  int
	byURL map[string]*list.Element
	// order has the latest used first.
	order *list.List
}

type kept struct {
	url string
	f   github.File
	at  time.Time
}

func (c *fileCache) get(u string) (github.File, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.byURL[u]
	if !ok {
		return github.File{}, false
	}
	k, _ := e.Value.(*kept)
	if c.now().Sub(k.at) >= c.ttl {
		c.drop(e)
		return github.File{}, false
	}
	c.order.MoveToFront(e)
	return k.f, true
}

func (c *fileCache) put(u string, f github.File) {
	if len(f.Body) > c.max/4 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.byURL[u]; ok {
		c.drop(e)
	}
	c.byURL[u] = c.order.PushFront(&kept{url: u, f: f, at: c.now()})
	c.size += len(f.Body)
	for c.size > c.max {
		c.drop(c.order.Back())
	}
}

func (c *fileCache) drop(e *list.Element) {
	k, _ := c.order.Remove(e).(*kept)
	delete(c.byURL, k.url)
	c.size -= len(k.f.Body)
}
