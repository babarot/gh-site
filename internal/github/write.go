package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/babarot/gh-site/internal/model"
)

// ErrNoProjectScope is returned for a change to a Project when the token
// may only read them.
var ErrNoProjectScope = errors.New("the token may not change Projects: run gh auth refresh -s project")

// ErrNoNotificationsScope is returned for a change to a subscription when
// the token may not make it.
var ErrNoNotificationsScope = errors.New("the token may not change subscriptions: run gh auth refresh -s notifications")

// mutation is a write being put together: the fields of one mutation, sent
// at once and run by GitHub in order, and their variables.
type mutation struct {
	fields []string
	decls  []string
	vars   map[string]any
	// path leads from the last field's answer to the issue.
	path []string
	// names say what each field changes: PartComment for a comment sent
	// with another change, PartChange for the change asked for.
	names []string
}

// The parts of a write, as PartError names those not made.
const (
	PartComment = "comment"
	PartChange  = "change"
)

// v declares a variable and returns its name in the query.
func (m *mutation) v(name, typ string, val any) string {
	m.decls = append(m.decls, "$"+name+": "+typ)
	m.vars[name] = val
	return "$" + name
}

func (m *mutation) add(f string) {
	m.fields = append(m.fields, fmt.Sprintf("m%d: %s", len(m.fields), f))
	m.names = append(m.names, PartChange)
}

// done is the answer of a field that is not the last.
const done = `{ clientMutationId }`

func (m *mutation) comment(id, body string) {
	m.add(`addComment(input: {subjectId: ` + id + `, body: ` + m.v("body", "String!", body) + `}) ` + done)
	m.names[len(m.names)-1] = PartComment
}

// document is the mutation, with the variables and fragment its fields
// use: GitHub refuses one declared and not used.
func (m *mutation) document(projects bool) string {
	body := strings.Join(m.fields, "\n  ")
	frag := ""
	if strings.Contains(body, "...Detail") {
		frag = "\n" + detailFragment(projects)
	}
	var decls []string
	for _, d := range m.decls {
		name, _, _ := strings.Cut(d, ":")
		if regexp.MustCompile(regexp.QuoteMeta(name) + `\b`).MatchString(body + frag) {
			decls = append(decls, d)
		} else {
			delete(m.vars, strings.TrimPrefix(name, "$"))
		}
	}
	return "mutation(" + strings.Join(decls, ", ") + ") {\n  " + body + "\n}" + frag
}

// projectsReadable says whether the issue's Projects are asked for.
func (c *Client) projectsReadable() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.noProjects.IsZero() || c.now().Sub(c.noProjects) >= projectsRetry
}

// Write makes the change w to the issue repo#number, and returns the issue
// as GitHub answered the write: the page is drawn from it, not read again.
// A comment deleted, or a new issue, is read after.
func (c *Client) Write(ctx context.Context, repo string, number int, w model.Write) (model.Issue, error) {
	if w.Op == model.OpCreate {
		return c.create(ctx, w)
	}
	if (w.Op == model.OpAddProject || w.Op == model.OpSetField) && !c.projectWritable() {
		return model.Issue{}, ErrNoProjectScope
	}
	m := &mutation{vars: map[string]any{"last": TimelinePage}}
	m.decls = append(m.decls, "$last: Int!")
	id := m.v("id", "ID!", w.ID)
	detail := `{ ...Detail }`
	m.path = []string{"issue"}
	switch w.Op {
	case model.OpTitle:
		m.add(`updateIssue(input: {id: ` + id + `, title: ` + m.v("title", "String!", w.Title) + `}) { issue ` + detail + ` }`)
	case model.OpBody:
		m.add(`updateIssue(input: {id: ` + id + `, body: ` + m.v("body", "String!", w.Body) + `}) { issue ` + detail + ` }`)
	case model.OpComment:
		m.add(`addComment(input: {subjectId: ` + id + `, body: ` + m.v("body", "String!", w.Body) + `}) { subject { ... on Issue ` + detail + ` } }`)
		m.path = []string{"subject"}
	case model.OpEditComment:
		m.add(`updateIssueComment(input: {id: ` + m.v("target", "ID!", w.Target) + `, body: ` + m.v("body", "String!", w.Body) + `}) { issueComment { issue ` + detail + ` } }`)
		m.path = []string{"issueComment", "issue"}
	case model.OpDeleteComment:
		// The answer has nothing of the issue
		m.add(`deleteIssueComment(input: {id: ` + m.v("target", "ID!", w.Target) + `}) ` + done)
		m.path = nil
	case model.OpLabels, model.OpAssignees:
		what, ids, field := "Labels", "labelIds", "labelable"
		if w.Op == model.OpAssignees {
			what, ids, field = "Assignees", "assigneeIds", "assignable"
		}
		if len(w.Add)+len(w.Remove) == 0 {
			return model.Issue{}, fmt.Errorf("write %s: nothing to add or remove", w.Op)
		}
		var calls []string
		if len(w.Add) > 0 {
			calls = append(calls, `add`+what+`To`+strings.ToUpper(field[:1])+field[1:]+`(input: {`+field+`Id: `+id+`, `+ids+`: `+m.v("add", "[ID!]!", w.Add)+`})`)
		}
		if len(w.Remove) > 0 {
			calls = append(calls, `remove`+what+`From`+strings.ToUpper(field[:1])+field[1:]+`(input: {`+field+`Id: `+id+`, `+ids+`: `+m.v("remove", "[ID!]!", w.Remove)+`})`)
		}
		for i, f := range calls {
			if i < len(calls)-1 {
				m.add(f + " " + done)
			} else {
				m.add(f + ` { ` + field + ` { ... on Issue ` + detail + ` } }`)
			}
		}
		m.path = []string{field}
	case model.OpMilestone:
		m.add(`updateIssue(input: {id: ` + id + `, milestoneId: ` + m.v("target", "ID", nullable(w.Target)) + `}) { issue ` + detail + ` }`)
	case model.OpType:
		m.add(`updateIssueIssueType(input: {issueId: ` + id + `, issueTypeId: ` + m.v("target", "ID", nullable(w.Target)) + `}) { issue ` + detail + ` }`)
	case model.OpClose:
		if w.Body != "" {
			m.comment(id, w.Body)
		}
		args := `issueId: ` + id
		if w.Reason != "" {
			args += `, stateReason: ` + m.v("reason", "IssueClosedStateReason", w.Reason)
		}
		if w.Duplicate != "" {
			args += `, duplicateIssueId: ` + m.v("duplicate", "ID", w.Duplicate)
		}
		m.add(`closeIssue(input: {` + args + `}) { issue ` + detail + ` }`)
	case model.OpReopen:
		if w.Body != "" {
			m.comment(id, w.Body)
		}
		m.add(`reopenIssue(input: {issueId: ` + id + `}) { issue ` + detail + ` }`)
	case model.OpParent:
		// The parent is changed from the child: the answer's sub-issue is
		// this one
		m.path = []string{"subIssue"}
		if w.Target != "" {
			m.add(`addSubIssue(input: {issueId: ` + m.v("target", "ID!", w.Target) + `, subIssueId: ` + id + `, replaceParent: true}) { subIssue ` + detail + ` }`)
		} else if len(w.Remove) == 1 {
			m.add(`removeSubIssue(input: {issueId: ` + m.v("target", "ID!", w.Remove[0]) + `, subIssueId: ` + id + `}) { subIssue ` + detail + ` }`)
		} else {
			return model.Issue{}, errors.New("write parent: no parent to set or take away")
		}
	case model.OpAddSub:
		m.add(`addSubIssue(input: {issueId: ` + id + `, subIssueId: ` + m.v("target", "ID!", w.Target) + `}) { issue ` + detail + ` }`)
	case model.OpRemoveSub:
		m.add(`removeSubIssue(input: {issueId: ` + id + `, subIssueId: ` + m.v("target", "ID!", w.Target) + `}) { issue ` + detail + ` }`)
	case model.OpMoveSub:
		args := `issueId: ` + id + `, subIssueId: ` + m.v("target", "ID!", w.Target)
		switch {
		case w.After != "":
			args += `, afterId: ` + m.v("after", "ID", w.After)
		case w.Before != "":
			args += `, beforeId: ` + m.v("before", "ID", w.Before)
		default:
			return model.Issue{}, errors.New("write moveSub: no place to move to")
		}
		m.add(`reprioritizeSubIssue(input: {` + args + `}) { issue ` + detail + ` }`)
	case model.OpAddProject:
		m.add(`addProjectV2ItemById(input: {projectId: ` + m.v("target", "ID!", w.Target) + `, contentId: ` + id + `}) { item { content { ... on Issue ` + detail + ` } } }`)
		m.path = []string{"item", "content"}
	case model.OpSetField:
		args := `projectId: ` + m.v("target", "ID!", w.Target) + `, itemId: ` + m.v("item", "ID!", w.Item) + `, fieldId: ` + m.v("field", "ID!", w.Field)
		if w.Option == "" {
			m.add(`clearProjectV2ItemFieldValue(input: {` + args + `}) { projectV2Item { content { ... on Issue ` + detail + ` } } }`)
		} else {
			m.add(`updateProjectV2ItemFieldValue(input: {` + args + `, value: {singleSelectOptionId: ` + m.v("option", "String!", w.Option) + `}}) { projectV2Item { content { ... on Issue ` + detail + ` } } }`)
		}
		m.path = []string{"projectV2Item", "content"}
	case model.OpSubscribe:
		m.add(`updateSubscription(input: {subscribableId: ` + id + `, state: ` + subscription(w.Undo) + `}) { subscribable { ... on Issue ` + detail + ` } }`)
		m.path = []string{"subscribable"}
	case model.OpReact:
		f := "addReaction"
		if w.Undo {
			f = "removeReaction"
		}
		m.add(f + `(input: {subjectId: ` + m.v("target", "ID!", w.Target) + `, content: ` + m.v("content", "ReactionContent!", w.Content) + `}) { subject { ... on Issue ` + detail + ` ... on IssueComment { issue ` + detail + ` } } }`)
		m.path = []string{"subject"}
	default:
		return model.Issue{}, fmt.Errorf("write: no such change %q", w.Op)
	}
	projects := c.projectsReadable()
	var data map[string]json.RawMessage
	err := c.mutate(ctx, m.document(projects), m.vars, &data)
	if err != nil {
		if (w.Op == model.OpAddProject || w.Op == model.OpSetField) && scopesShort(err) && !made(data, 0) {
			return model.Issue{}, ErrNoProjectScope
		}
		if w.Op == model.OpSubscribe && scopesShort(err) {
			return model.Issue{}, ErrNoNotificationsScope
		}
		err = fmt.Errorf("write %s to %s#%d: %w", w.Op, repo, number, err)
		// A field with an answer was made: GitHub runs the fields in
		// order, and one refused leaves its answer null
		some := false
		for i := range m.fields {
			some = some || made(data, i)
		}
		if !some {
			return model.Issue{}, err
		}
		last := made(data, len(m.fields)-1)
		if projects && last && onlyProjectsRefused(err) {
			// Every change was made; only the answer's Projects were
			// refused. The issue is read without them.
			c.mu.Lock()
			c.noProjects = c.now()
			c.mu.Unlock()
			err = nil
		}
		is, rerr := c.Issue(ctx, repo, number)
		if err == nil && rerr == nil {
			return is, nil
		}
		if err == nil {
			err = fmt.Errorf("write %s to %s#%d was made, but the issue could not be read after: %w", w.Op, repo, number, rerr)
		}
		var unmade []string
		for i, name := range m.names {
			if !made(data, i) && !slices.Contains(unmade, name) {
				unmade = append(unmade, name)
			}
		}
		if err == nil {
			unmade = nil
		}
		return is, &PartError{Err: err, Unmade: unmade, Unread: rerr != nil}
	}
	if m.path == nil {
		is, rerr := c.Issue(ctx, repo, number)
		if rerr != nil {
			return is, &PartError{Err: fmt.Errorf("write %s to %s#%d was made, but the issue could not be read after: %w", w.Op, repo, number, rerr), Unread: true}
		}
		return is, nil
	}
	n, err := dig(data[fmt.Sprintf("m%d", len(m.fields)-1)], m.path)
	if err != nil {
		return model.Issue{}, fmt.Errorf("write %s to %s#%d: %w", w.Op, repo, number, err)
	}
	return c.issue(n, projects), nil
}

// PartError is a write of which some was made: GitHub runs each field
// of a mutation, and may refuse some while it makes others. Unmade names
// the parts not made (PartComment, PartChange); the issue is read after,
// so the page shows what was. Unread is set when that read failed too.
// Asking again for the whole change would make again what was made.
type PartError struct {
	Err    error
	Unmade []string
	Unread bool
}

func (e *PartError) Error() string { return e.Err.Error() }
func (e *PartError) Unwrap() error { return e.Err }

// made says whether field i of a mutation has an answer: it was made.
func made(data map[string]json.RawMessage, i int) bool {
	raw := bytes.TrimSpace(data[fmt.Sprintf("m%d", i)])
	return len(raw) > 0 && !bytes.Equal(raw, []byte("null"))
}

// nullable is nil for an empty ID, which clears the field it is given to.
func nullable(id string) any {
	if id == "" {
		return nil
	}
	return id
}

// dig follows path from a field's answer to the issue in it. A comment
// reacted to holds its issue one level further.
func dig(raw json.RawMessage, path []string) (*issueNode, error) {
	for _, k := range path {
		var o map[string]json.RawMessage
		if err := json.Unmarshal(raw, &o); err != nil || o == nil {
			return nil, errors.New("the answer has no issue")
		}
		raw = o[k]
	}
	var o map[string]json.RawMessage
	if err := json.Unmarshal(raw, &o); err != nil || o == nil {
		return nil, errors.New("the answer has no issue")
	}
	if in, ok := o["issue"]; ok {
		raw = in
	}
	var n issueNode
	if err := json.Unmarshal(raw, &n); err != nil {
		return nil, err
	}
	if n.ID == "" {
		return nil, errors.New("the answer has no issue")
	}
	return &n, nil
}

// Refused says whether GitHub answered err: it said no to the query, and
// asking again will not change that.
func Refused(err error) bool {
	_, ok := errors.AsType[*api.GraphQLError](err)
	return ok
}

// onlyProjectsRefused says whether every error GitHub gave was for reading
// Projects the token may not: the change itself was made.
func onlyProjectsRefused(err error) bool {
	ge, ok := errors.AsType[*api.GraphQLError](err)
	if !ok || len(ge.Errors) == 0 {
		return false
	}
	for _, e := range ge.Errors {
		if e.Type != "INSUFFICIENT_SCOPES" || !slices.Contains(e.Path, any("projectItems")) {
			return false
		}
	}
	return true
}

// create makes a new issue, and reads it.
func (c *Client) create(ctx context.Context, w model.Write) (model.Issue, error) {
	repoID, err := c.repoID(ctx, w.Repo)
	if err != nil {
		return model.Issue{}, err
	}
	m := &mutation{vars: map[string]any{}}
	args := `repositoryId: ` + m.v("repo", "ID!", repoID) + `, title: ` + m.v("title", "String!", w.Title) + `, body: ` + m.v("body", "String", w.Body)
	if len(w.Labels) > 0 {
		args += `, labelIds: ` + m.v("labels", "[ID!]", w.Labels)
	}
	if len(w.Assignees) > 0 {
		args += `, assigneeIds: ` + m.v("assignees", "[ID!]", w.Assignees)
	}
	if w.Milestone != "" {
		args += `, milestoneId: ` + m.v("milestone", "ID", w.Milestone)
	}
	if w.Type != "" {
		args += `, issueTypeId: ` + m.v("type", "ID", w.Type)
	}
	if w.Parent != "" {
		args += `, parentIssueId: ` + m.v("parent", "ID", w.Parent)
	}
	m.add(`createIssue(input: {` + args + `}) { issue { id number title repository { nameWithOwner } } }`)
	q := "mutation(" + strings.Join(m.decls, ", ") + ") {\n  " + strings.Join(m.fields, "\n  ") + "\n}"
	var resp struct {
		M0 *struct {
			Issue *struct {
				ID, Title  string
				Number     int
				Repository struct{ NameWithOwner string }
			}
		}
	}
	err = c.mutate(ctx, q, m.vars, &resp)
	if resp.M0 == nil || resp.M0.Issue == nil {
		if err == nil {
			err = errors.New("the answer has no issue")
		}
		return model.Issue{}, fmt.Errorf("create an issue in %s: %w", w.Repo, err)
	}
	// It was made, whatever else GitHub said: asking again would make
	// another
	n := resp.M0.Issue
	is, rerr := c.Issue(ctx, n.Repository.NameWithOwner, n.Number)
	if rerr != nil {
		is = model.Issue{Item: model.Item{ID: n.ID, Repo: n.Repository.NameWithOwner, Number: n.Number, Title: n.Title, State: model.StateOpen}}
		return is, &PartError{Err: fmt.Errorf("created %s#%d, but could not read it after: %w", is.Repo, is.Number, rerr), Unread: true}
	}
	return is, nil
}

func (c *Client) repoID(ctx context.Context, repo string) (string, error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok {
		return "", fmt.Errorf("%q is not owner/name", repo)
	}
	var resp struct {
		Repository *struct{ ID string }
	}
	q := `query($owner: String!, $name: String!) { repository(owner: $owner, name: $name) { id } ` + rateLimitField + ` }`
	if err := c.query(ctx, q, map[string]any{"owner": owner, "name": name}, &resp); err != nil {
		if notFound(err) {
			return "", fmt.Errorf("repository %s: %w", repo, ErrNotFound)
		}
		return "", fmt.Errorf("repository %s: %w", repo, err)
	}
	if resp.Repository == nil {
		return "", fmt.Errorf("repository %s: %w", repo, ErrNotFound)
	}
	return resp.Repository.ID, nil
}

// Source reads the Markdown of an issue's or a comment's body, to edit it.
func (c *Client) Source(ctx context.Context, id string) (string, error) {
	var resp struct {
		Node *struct{ Body *string }
	}
	q := `query($id: ID!) { node(id: $id) { ... on Issue { body } ... on PullRequest { body } ... on IssueComment { body } } ` + rateLimitField + ` }`
	if err := c.query(ctx, q, map[string]any{"id": id}, &resp); err != nil {
		return "", fmt.Errorf("source of %s: %w", id, err)
	}
	if resp.Node == nil || resp.Node.Body == nil {
		return "", fmt.Errorf("source of %s: %w", id, ErrNotFound)
	}
	return *resp.Node.Body, nil
}

// Markdown draws text as GitHub would in repo, to preview it. The HTML is
// not yet made safe to show.
func (c *Client) Markdown(ctx context.Context, repo, text string) (string, error) {
	b, err := json.Marshal(map[string]string{"text": text, "mode": "gfm", "context": repo})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(asRead(ctx), http.MethodPost, c.base+"markdown", bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.rest.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 300 {
		var e struct{ Message string }
		_ = json.Unmarshal(body, &e)
		return "", &HTTPError{Status: resp.StatusCode, Message: e.Message}
	}
	return string(body), nil
}

// The kinds of Option a picker asks for.
const (
	OptLabels     = "labels"
	OptAssignees  = "assignees"
	OptMilestones = "milestones"
	OptTypes      = "types"
	OptProjects   = "projects"
	// OptReviewers are people and teams to ask for a review: a team's
	// name is org/slug.
	OptReviewers = "reviewers"
	// OptFields are the single select fields of the Project q.
	OptFields = "fields"
)

type optionNode struct {
	ID, Name, Color, Description string
	Login, Title                 string
	Closed                       bool
	IsEnabled                    *bool
	Options                      []struct{ ID, Name, Color string }
}

type optionNodes struct{ Nodes []optionNode }

// Options reads what a field of repo's issues may be set to. q narrows
// labels and assignees by name; for OptFields it is the Project's ID.
func (c *Client) Options(ctx context.Context, repo, kind, q string) ([]model.Option, error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok {
		return nil, fmt.Errorf("options: %q is not owner/name", repo)
	}
	vars := map[string]any{"owner": owner, "name": name}
	var sel string
	switch kind {
	case OptLabels:
		vars["q"] = nullable(q)
		sel = `labels(first: 100, query: $q, orderBy: {field: NAME, direction: ASC}) { nodes { id name color description } }`
	case OptAssignees:
		vars["q"] = nullable(q)
		sel = `assignableUsers(first: 30, query: $q) { nodes { id login name } }`
	case OptMilestones:
		sel = `milestones(first: 50, states: [OPEN], orderBy: {field: DUE_DATE, direction: ASC}) { nodes { id title description } }`
	case OptTypes:
		sel = `issueTypes(first: 30) { nodes { id name color description isEnabled } }`
	case OptProjects:
		sel = `projectsV2(first: 20, orderBy: {field: UPDATED_AT, direction: DESC}) { nodes { id title closed } }
    owner { ... on ProjectV2Owner { projectsV2(first: 20, orderBy: {field: UPDATED_AT, direction: DESC}) { nodes { id title closed } } } }`
	case OptFields:
		return c.fields(ctx, q)
	case OptReviewers:
		return c.reviewerOptions(ctx, owner, name, q)
	default:
		return nil, fmt.Errorf("options: no such kind %q", kind)
	}
	decl := "$owner: String!, $name: String!"
	if _, ok := vars["q"]; ok {
		decl += ", $q: String"
	}
	query := `query(` + decl + `) { repository(owner: $owner, name: $name) { ` + sel + ` } ` + rateLimitField + ` }`
	var resp struct {
		Repository *struct {
			Labels, AssignableUsers, Milestones, IssueTypes, ProjectsV2 optionNodes
			Owner                                                       *struct{ ProjectsV2 optionNodes }
		}
	}
	if err := c.query(ctx, query, vars, &resp); err != nil {
		if kind == OptProjects && scopesShort(err) {
			return nil, fmt.Errorf("options %s of %s: the token may not read Projects: run gh auth refresh -s read:project", kind, repo)
		}
		return nil, fmt.Errorf("options %s of %s: %w", kind, repo, err)
	}
	r := resp.Repository
	if r == nil {
		return nil, fmt.Errorf("options of %s: %w", repo, ErrNotFound)
	}
	out := []model.Option{}
	seen := map[string]bool{}
	for _, ns := range [][]optionNode{r.Labels.Nodes, r.AssignableUsers.Nodes, r.Milestones.Nodes, r.IssueTypes.Nodes, r.ProjectsV2.Nodes, ownerProjects(r.Owner)} {
		for _, n := range ns {
			if n.Closed || (n.IsEnabled != nil && !*n.IsEnabled) || seen[n.ID] {
				continue
			}
			seen[n.ID] = true
			o := model.Option{ID: n.ID, Name: n.Name, Color: n.Color, Description: n.Description}
			switch {
			case n.Login != "":
				o.Name, o.Description = n.Login, n.Name
			case n.Title != "":
				o.Name = n.Title
			}
			out = append(out, o)
		}
	}
	return out, nil
}

func ownerProjects(o *struct{ ProjectsV2 optionNodes }) []optionNode {
	if o == nil {
		return nil
	}
	return o.ProjectsV2.Nodes
}

// fields reads the single select fields of a Project, with their options.
func (c *Client) fields(ctx context.Context, project string) ([]model.Option, error) {
	var resp struct {
		Node *struct {
			Fields struct{ Nodes []optionNode }
		}
	}
	q := `query($id: ID!) { node(id: $id) { ... on ProjectV2 { fields(first: 50) { nodes { ... on ProjectV2SingleSelectField { id name options { id name color } } } } } } ` + rateLimitField + ` }`
	if err := c.query(ctx, q, map[string]any{"id": project}, &resp); err != nil {
		return nil, fmt.Errorf("fields of Project %s: %w", project, err)
	}
	if resp.Node == nil {
		return nil, fmt.Errorf("fields of Project %s: %w", project, ErrNotFound)
	}
	out := []model.Option{}
	for _, f := range resp.Node.Fields.Nodes {
		for _, o := range f.Options {
			out = append(out, model.Option{ID: o.ID, Name: o.Name, Color: o.Color, Field: f.Name, FieldID: f.ID})
		}
	}
	return out, nil
}

// FindIssues finds issues of repo by words in their title, or by number,
// to make one a parent or sub-issue.
func (c *Client) FindIssues(ctx context.Context, repo, q string) ([]model.Ref, error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok {
		return nil, fmt.Errorf("find issues: %q is not owner/name", repo)
	}
	q = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(q), "#"))
	vars := map[string]any{"q": "repo:" + repo + " is:issue " + q}
	decl, byNumber := "$q: String!", ""
	if n, err := strconv.Atoi(q); err == nil && n > 0 {
		vars["owner"], vars["name"], vars["n"] = owner, name, n
		decl += ", $owner: String!, $name: String!, $n: Int!"
		byNumber = `repository(owner: $owner, name: $name) { issue(number: $n) { ` + refFields + ` } }`
	}
	query := `query(` + decl + `) {
  search(type: ISSUE, query: $q, first: 10) { nodes { ... on Issue { ` + refFields + ` } } }
  ` + byNumber + `
  ` + rateLimitField + `
}`
	var resp struct {
		Search     struct{ Nodes []refNode }
		Repository *struct{ Issue *refNode }
	}
	if err := c.query(ctx, query, vars, &resp); err != nil && (resp.Search.Nodes == nil || !notFound(err)) {
		return nil, fmt.Errorf("find issues of %s: %w", repo, err)
	}
	out := []model.Ref{}
	seen := map[string]bool{}
	nodes := resp.Search.Nodes
	if resp.Repository != nil && resp.Repository.Issue != nil {
		nodes = append([]refNode{*resp.Repository.Issue}, nodes...)
	}
	for _, n := range nodes {
		n.Typename = "Issue"
		if r := n.ref(); r != nil && !seen[r.ID] {
			seen[r.ID] = true
			out = append(out, *r)
		}
	}
	return out, nil
}

// reviewerOptions are the people who may be assigned in owner/name, and
// the teams of its owner, when it is an organization the token may read.
func (c *Client) reviewerOptions(ctx context.Context, owner, name, q string) ([]model.Option, error) {
	people, err := c.Options(ctx, owner+"/"+name, OptAssignees, q)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Organization *struct {
			Teams struct {
				Nodes []struct{ ID, Slug, Name string }
			}
		}
	}
	tq := `query($owner: String!, $q: String) { organization(login: $owner) { teams(first: 20, query: $q) { nodes { id slug name } } } ` + rateLimitField + ` }`
	// a user's repository has no teams, and the token may not read an
	// organization's: the people are still there to ask
	if err := c.query(ctx, tq, map[string]any{"owner": owner, "q": nullable(q)}, &resp); err != nil || resp.Organization == nil {
		return people, nil
	}
	for _, t := range resp.Organization.Teams.Nodes {
		people = append(people, model.Option{ID: t.ID, Name: owner + "/" + t.Slug, Description: t.Name})
	}
	return people, nil
}

// subscription is the state updateSubscription sets: subscribed, or with
// undo not.
func subscription(undo bool) string {
	if undo {
		return "UNSUBSCRIBED"
	}
	return "SUBSCRIBED"
}
