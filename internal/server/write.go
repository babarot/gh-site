package server

import (
	"errors"
	"net/http"
	"regexp"
	"slices"

	"github.com/babarot/gh-site/internal/github"
	"github.com/babarot/gh-site/internal/model"
)

// maxWrite is the largest write the API reads: an issue's body may be
// 65,536 characters, up to four bytes each.
const maxWrite = 1 << 20

// nodeID is GitHub's node ID, or a Project option's.
var nodeID = regexp.MustCompile(`^[A-Za-z0-9_=-]{1,100}$`)

var (
	ops = []string{model.OpCreate, model.OpTitle, model.OpBody, model.OpComment, model.OpEditComment, model.OpDeleteComment,
		model.OpLabels, model.OpAssignees, model.OpMilestone, model.OpType, model.OpClose, model.OpReopen, model.OpParent,
		model.OpAddSub, model.OpRemoveSub, model.OpMoveSub, model.OpAddProject, model.OpSetField, model.OpReact, model.OpSubscribe}
	reasons  = []string{"", "COMPLETED", "NOT_PLANNED", "DUPLICATE"}
	contents = []string{"THUMBS_UP", "THUMBS_DOWN", "LAUGH", "HOORAY", "CONFUSED", "HEART", "ROCKET", "EYES"}
)

// check says what is wrong with a write, before it is sent.
func check(in IssueWrite) string {
	switch {
	case !slices.Contains(ops, in.Op):
		return "no such op: " + in.Op
	case !repoName.MatchString(in.Repo):
		return "repo is owner/name"
	case in.Op != model.OpCreate && (in.Number < 1 || !nodeID.MatchString(in.ID)):
		return "number and id name the issue"
	case (in.Op == model.OpCreate || in.Op == model.OpTitle) && in.Title == "":
		return "an issue needs a title"
	case (in.Op == model.OpComment || in.Op == model.OpEditComment) && in.Body == "":
		return "a comment needs a body"
	case !slices.Contains(reasons, in.Reason):
		return "no such reason: " + in.Reason
	case in.Op == model.OpReact && !slices.Contains(contents, in.Content):
		return "no such reaction: " + in.Content
	}
	ids := slices.Concat(in.Add, in.Remove, in.Labels, in.Assignees,
		[]string{in.Target, in.After, in.Before, in.Duplicate, in.Item, in.Field, in.Option, in.Milestone, in.Type, in.Parent})
	for _, id := range ids {
		if id != "" && !nodeID.MatchString(id) {
			return "not an ID: " + id
		}
	}
	return ""
}

// write is POST /api/write: a change to an issue, answered with the issue
// as GitHub has it after.
func (s *Server) write(w http.ResponseWriter, r *http.Request) {
	var in IssueWrite
	if !readJSONUpTo(w, r, &in, maxWrite) {
		return
	}
	if why := check(in); why != "" {
		fail(w, http.StatusBadRequest, Error{Error: why})
		return
	}
	v, err := s.Backend.Write(asked(r), in.Repo, in.Number, model.Write{
		Op: in.Op, ID: in.ID, Repo: in.Repo, Title: in.Title, Body: in.Body, Add: in.Add, Remove: in.Remove, Target: in.Target,
		After: in.After, Before: in.Before, Reason: in.Reason, Duplicate: in.Duplicate, Item: in.Item, Field: in.Field,
		Option: in.Option, Content: in.Content, Undo: in.Undo, Labels: in.Labels, Assignees: in.Assignees,
		Milestone: in.Milestone, Type: in.Type, Parent: in.Parent,
	})
	if err != nil {
		fail(w, writeStatus(err), Error{Error: err.Error()})
		return
	}
	writeJSON(w, s.issueOf(v))
}

// writeStatus is the status of a write GitHub refused: 403 for one the
// token may not make, 422 for one GitHub said no to, 502 when GitHub could
// not be asked.
func writeStatus(err error) int {
	switch {
	case errors.Is(err, github.ErrNoProjectScope), errors.Is(err, github.ErrNoNotificationsScope):
		return http.StatusForbidden
	case errors.Is(err, github.ErrNotFound):
		return http.StatusNotFound
	}
	if github.Refused(err) {
		return http.StatusUnprocessableEntity
	}
	return http.StatusBadGateway
}

var kinds = []string{github.OptLabels, github.OptAssignees, github.OptMilestones, github.OptTypes, github.OptProjects, github.OptFields,
	github.OptReviewers}

// options is GET /api/options?repo=&kind=&q=.
func (s *Server) options(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	repo, kind, text := q.Get("repo"), q.Get("kind"), q.Get("q")
	switch {
	case !validRepo(w, repo):
		return
	case !slices.Contains(kinds, kind):
		fail(w, http.StatusBadRequest, Error{Error: "no such kind: " + kind})
		return
	case kind == github.OptFields && !nodeID.MatchString(text):
		fail(w, http.StatusBadRequest, Error{Error: "q is the Project's ID"})
		return
	case len(text) > 256:
		fail(w, http.StatusBadRequest, Error{Error: "q is too long"})
		return
	}
	opts, err := s.Backend.Options(asked(r), repo, kind, text)
	if err != nil {
		fail(w, notFoundOr(err), Error{Error: err.Error()})
		return
	}
	out := Options{Options: []Option{}}
	for _, o := range opts {
		out.Options = append(out.Options, Option{ID: o.ID, Name: o.Name, Color: o.Color, Description: o.Description, Field: o.Field, FieldID: o.FieldID})
	}
	writeJSON(w, out)
}

// find is GET /api/find?repo=&q=.
func (s *Server) find(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	repo, text := q.Get("repo"), q.Get("q")
	if !validRepo(w, repo) {
		return
	}
	if len(text) > 256 {
		fail(w, http.StatusBadRequest, Error{Error: "q is too long"})
		return
	}
	refs, err := s.Backend.FindIssues(asked(r), repo, text)
	if err != nil {
		fail(w, notFoundOr(err), Error{Error: err.Error()})
		return
	}
	out := FoundIssues{Issues: []IssueRef{}}
	for _, x := range refs {
		out.Issues = append(out.Issues, *ref(&x))
	}
	writeJSON(w, out)
}

// source is GET /api/source?id=.
func (s *Server) source(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if !nodeID.MatchString(id) {
		fail(w, http.StatusBadRequest, Error{Error: "id is a node ID"})
		return
	}
	body, err := s.Backend.Source(asked(r), id)
	if err != nil {
		fail(w, notFoundOr(err), Error{Error: err.Error()})
		return
	}
	writeJSON(w, Source{Body: body})
}

// markdown is POST /api/markdown.
func (s *Server) markdown(w http.ResponseWriter, r *http.Request) {
	var in MarkdownRequest
	if !readJSONUpTo(w, r, &in, maxWrite) || !validRepo(w, in.Repo) {
		return
	}
	html, err := s.Backend.Markdown(asked(r), in.Repo, in.Text)
	if err != nil {
		fail(w, notFoundOr(err), Error{Error: err.Error()})
		return
	}
	writeJSON(w, Markdown{HTML: s.safe(html)})
}
