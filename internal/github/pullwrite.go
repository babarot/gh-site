package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/babarot/gh-site/internal/model"
)

// WritePull makes the change w to the pull request repo#number, and reads
// it after: the page is drawn from that read. A review or a merge is made
// as of w.Head; the caller checks first that it is still the head, since
// GitHub takes a review of an older commit without a word.
func (c *Client) WritePull(ctx context.Context, repo string, number int, w model.Write) (model.Pull, error) {
	m := &mutation{vars: map[string]any{}}
	id := m.v("id", "ID!", w.ID)
	pr := `pullRequestId: ` + id
	var removeUsers, removeTeams []string
	switch w.Op {
	case model.OpTitle:
		m.add(`updatePullRequest(input: {` + pr + `, title: ` + m.v("title", "String!", w.Title) + `}) ` + done)
	case model.OpBody:
		m.add(`updatePullRequest(input: {` + pr + `, body: ` + m.v("body", "String!", w.Body) + `}) ` + done)
	case model.OpMilestone:
		m.add(`updatePullRequest(input: {` + pr + `, milestoneId: ` + m.v("target", "ID", nullable(w.Target)) + `}) ` + done)
	case model.OpComment:
		m.add(`addComment(input: {subjectId: ` + id + `, body: ` + m.v("body", "String!", w.Body) + `}) ` + done)
	case model.OpSubscribe:
		m.add(`updateSubscription(input: {subscribableId: ` + id + `, state: ` + subscription(w.Undo) + `}) ` + done)
	case model.OpEditComment:
		m.add(`updateIssueComment(input: {id: ` + m.v("target", "ID!", w.Target) + `, body: ` + m.v("body", "String!", w.Body) + `}) ` + done)
	case model.OpDeleteComment:
		m.add(`deleteIssueComment(input: {id: ` + m.v("target", "ID!", w.Target) + `}) ` + done)
	case model.OpLabels, model.OpAssignees:
		what, ids, field := "Labels", "labelIds", "Labelable"
		if w.Op == model.OpAssignees {
			what, ids, field = "Assignees", "assigneeIds", "Assignable"
		}
		if len(w.Add)+len(w.Remove) == 0 {
			return model.Pull{}, fmt.Errorf("write %s: nothing to add or remove", w.Op)
		}
		arg := strings.ToLower(field[:1]) + field[1:] + `Id: ` + id
		if len(w.Add) > 0 {
			m.add(`add` + what + `To` + field + `(input: {` + arg + `, ` + ids + `: ` + m.v("add", "[ID!]!", w.Add) + `}) ` + done)
		}
		if len(w.Remove) > 0 {
			m.add(`remove` + what + `From` + field + `(input: {` + arg + `, ` + ids + `: ` + m.v("remove", "[ID!]!", w.Remove) + `}) ` + done)
		}
	case model.OpReviewers:
		if len(w.Add)+len(w.Remove) == 0 {
			return model.Pull{}, errors.New("write reviewers: nothing to add or remove")
		}
		if len(w.Add) > 0 {
			users, teams := reviewers(w.Add)
			m.add(`requestReviewsByLogin(input: {` + pr + `, userLogins: ` + m.v("users", "[String!]", users) +
				`, teamSlugs: ` + m.v("teams", "[String!]", teams) + `, union: true}) ` + done)
		}
		// GraphQL can only set the whole list of those asked: the ones to
		// take away are taken away by REST, after
		removeUsers, removeTeams = reviewers(w.Remove)
		for i, t := range removeTeams {
			_, removeTeams[i], _ = strings.Cut(t, "/")
		}
	case model.OpClose, model.OpReopen:
		if w.Body != "" {
			m.comment(id, w.Body)
		}
		f := "closePullRequest"
		if w.Op == model.OpReopen {
			f = "reopenPullRequest"
		}
		m.add(f + `(input: {` + pr + `}) ` + done)
	case model.OpReact:
		f := "addReaction"
		if w.Undo {
			f = "removeReaction"
		}
		m.add(f + `(input: {subjectId: ` + m.v("target", "ID!", w.Target) + `, content: ` + m.v("content", "ReactionContent!", w.Content) + `}) ` + done)
	case model.OpReady:
		m.add(`markPullRequestReadyForReview(input: {` + pr + `}) ` + done)
	case model.OpDraft:
		m.add(`convertPullRequestToDraft(input: {` + pr + `}) ` + done)
	case model.OpMerge, model.OpAutoMerge:
		if w.Head == "" {
			return model.Pull{}, fmt.Errorf("write %s: no head", w.Op)
		}
		f := "mergePullRequest"
		if w.Op == model.OpAutoMerge {
			f = "enablePullRequestAutoMerge"
		}
		// GitHub refuses it too when the head is no longer this one
		m.add(f + `(input: {` + pr + `, mergeMethod: ` + m.v("method", "PullRequestMergeMethod", nullable(w.Method)) +
			`, expectedHeadOid: ` + m.v("head", "GitObjectID", w.Head) + `}) ` + done)
	case model.OpNoAutoMerge:
		m.add(`disablePullRequestAutoMerge(input: {` + pr + `}) ` + done)
	case model.OpReview:
		if w.Head == "" {
			return model.Pull{}, errors.New("write review: no head")
		}
		if w.Review != "" {
			// the pending review, with its comments: it is of the commit
			// it was begun at
			m.add(`submitPullRequestReview(input: {pullRequestReviewId: ` + m.v("review", "ID!", w.Review) +
				`, event: ` + m.v("event", "PullRequestReviewEvent!", w.Event) + `, body: ` + m.v("body", "String", nullable(w.Body)) + `}) ` + done)
			break
		}
		m.add(`addPullRequestReview(input: {` + pr + `, commitOID: ` + m.v("head", "GitObjectID", w.Head) +
			`, event: ` + m.v("event", "PullRequestReviewEvent", w.Event) + `, body: ` + m.v("body", "String", nullable(w.Body)) + `}) ` + done)
	case model.OpThread:
		review := w.Review
		if review == "" {
			// a review is begun, pending, of the commit whose diff the
			// comment is on: the head, as the comment goes on the head's
			// lines whatever commit its review is of
			var err error
			if review, err = c.beginReview(ctx, w.ID, w.Head); err != nil {
				return model.Pull{}, fmt.Errorf("write thread to %s#%d: %w", repo, number, err)
			}
		}
		args := `pullRequestReviewId: ` + m.v("review", "ID!", review) + `, path: ` + m.v("path", "String!", w.Path) +
			`, line: ` + m.v("line", "Int!", w.Line) + `, side: ` + m.v("side", "DiffSide", w.Side) + `, body: ` + m.v("body", "String!", w.Body)
		if w.StartLine > 0 {
			args += `, startLine: ` + m.v("startLine", "Int", w.StartLine) + `, startSide: ` + m.v("startSide", "DiffSide", w.StartSide)
		}
		m.add(`addPullRequestReviewThread(input: {` + args + `}) ` + done)
	case model.OpReply:
		// to the pending review, when there is one: GitHub puts it there
		m.add(`addPullRequestReviewThreadReply(input: {pullRequestReviewThreadId: ` + m.v("target", "ID!", w.Target) +
			`, body: ` + m.v("body", "String!", w.Body) + `}) ` + done)
	case model.OpResolve, model.OpUnresolve:
		f := "resolveReviewThread"
		if w.Op == model.OpUnresolve {
			f = "unresolveReviewThread"
		}
		m.add(f + `(input: {threadId: ` + m.v("target", "ID!", w.Target) + `}) ` + done)
	case model.OpDiscard:
		m.add(`deletePullRequestReview(input: {pullRequestReviewId: ` + m.v("target", "ID!", w.Target) + `}) ` + done)
	default:
		return model.Pull{}, fmt.Errorf("write: no such change %q to a pull request", w.Op)
	}
	if len(m.fields) > 0 {
		var data map[string]json.RawMessage
		if err := c.mutate(ctx, m.document(false), m.vars, &data); err != nil {
			if w.Op == model.OpSubscribe && scopesShort(err) {
				return model.Pull{}, ErrNoNotificationsScope
			}
			err = fmt.Errorf("write %s to %s#%d: %w", w.Op, repo, number, err)
			if !anyMade(data, len(m.fields)) {
				return model.Pull{}, err
			}
			// GitHub runs the fields in order: one refused leaves its
			// answer null, and those made are not to be asked again
			var unmade []string
			for i, name := range m.names {
				if !made(data, i) && !slices.Contains(unmade, name) {
					unmade = append(unmade, name)
				}
			}
			p, rerr := c.Pull(ctx, repo, number)
			return p, &PartError{Err: err, Unmade: unmade, Unread: rerr != nil}
		}
	}
	if len(removeUsers)+len(removeTeams) > 0 {
		if err := c.unrequest(ctx, repo, number, removeUsers, removeTeams); err != nil {
			err = fmt.Errorf("write %s to %s#%d: %w", w.Op, repo, number, err)
			if len(m.fields) == 0 {
				return model.Pull{}, err
			}
			p, rerr := c.Pull(ctx, repo, number)
			return p, &PartError{Err: err, Unmade: []string{PartChange}, Unread: rerr != nil}
		}
	}
	p, err := c.Pull(ctx, repo, number)
	if err != nil {
		return p, &PartError{Err: fmt.Errorf("write %s to %s#%d was made, but the pull request could not be read after: %w", w.Op, repo, number, err), Unread: true}
	}
	return p, nil
}

// anyMade says whether any of the first n fields of a mutation was made.
func anyMade(data map[string]json.RawMessage, n int) bool {
	for i := range n {
		if made(data, i) {
			return true
		}
	}
	return false
}

// reviewers splits names into users' logins and teams' org/slug.
func reviewers(names []string) (users, teams []string) {
	users, teams = []string{}, []string{}
	for _, n := range names {
		if strings.Contains(n, "/") {
			teams = append(teams, n)
		} else {
			users = append(users, n)
		}
	}
	return users, teams
}

// unrequest takes back the reviews asked of users and teams (their slugs).
func (c *Client) unrequest(ctx context.Context, repo string, number int, users, teams []string) error {
	b, err := json.Marshal(map[string][]string{"reviewers": users, "team_reviewers": teams})
	if err != nil {
		return err
	}
	owner, name, _ := strings.Cut(repo, "/")
	u := fmt.Sprintf("%srepos/%s/%s/pulls/%d/requested_reviewers", c.base, url.PathEscape(owner), url.PathEscape(name), number)
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, u, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.rest.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		var e struct{ Message string }
		_ = json.Unmarshal(body, &e)
		return &HTTPError{Status: resp.StatusCode, Message: e.Message}
	}
	return nil
}

// Head reads the commit the head of the pull request repo#number is at
// now. It costs 1 point.
func (c *Client) Head(ctx context.Context, repo string, number int) (string, error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok {
		return "", fmt.Errorf("head: %q is not owner/name", repo)
	}
	var resp struct {
		Repository *struct {
			PullRequest *struct{ HeadRefOid string }
		}
	}
	q := `query($owner: String!, $name: String!, $number: Int!) { repository(owner: $owner, name: $name) { pullRequest(number: $number) { headRefOid } } ` + rateLimitField + ` }`
	if err := c.query(ctx, q, map[string]any{"owner": owner, "name": name, "number": number}, &resp); err != nil {
		if notFound(err) {
			return "", fmt.Errorf("head of %s#%d: %w", repo, number, ErrNotFound)
		}
		return "", fmt.Errorf("head of %s#%d: %w", repo, number, err)
	}
	if resp.Repository == nil || resp.Repository.PullRequest == nil {
		return "", fmt.Errorf("head of %s#%d: %w", repo, number, ErrNotFound)
	}
	return resp.Repository.PullRequest.HeadRefOid, nil
}

// HeadModified says whether GitHub refused a merge because the pull
// request's head is no longer the commit it was asked for at.
func HeadModified(err error) bool {
	ge, ok := errors.AsType[*api.GraphQLError](err)
	if !ok {
		return false
	}
	for _, e := range ge.Errors {
		if strings.Contains(strings.ToLower(e.Message), "head branch was modified") {
			return true
		}
	}
	return false
}

// beginReview makes a pending review of the pull request pr, of the
// commit head, and returns its ID.
func (c *Client) beginReview(ctx context.Context, pr, head string) (string, error) {
	if head == "" {
		return "", errors.New("no head to begin a review at")
	}
	var resp struct {
		M0 *struct {
			PullRequestReview *struct{ ID string }
		}
	}
	q := `mutation($id: ID!, $head: GitObjectID) { m0: addPullRequestReview(input: {pullRequestId: $id, commitOID: $head}) { pullRequestReview { id } } }`
	if err := c.mutate(ctx, q, map[string]any{"id": pr, "head": head}, &resp); err != nil {
		return "", err
	}
	if resp.M0 == nil || resp.M0.PullRequestReview == nil {
		return "", errors.New("no review was begun")
	}
	return resp.M0.PullRequestReview.ID, nil
}
