package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/babarot/gh-site/internal/diff"
	"github.com/babarot/gh-site/internal/model"
)

// MaxChecks is how many of a pull request's checks are read.
const MaxChecks = 100

// MaxThreads is how many review threads of a pull request are read, in
// pages of 100; MaxThreadComments how many comments of each.
const (
	MaxThreads        = 500
	MaxThreadComments = 50
)

// MaxDiff is the largest diff read. GitHub refuses larger ones first, in
// most cases.
const MaxDiff = 64 << 20

// ErrDiffTooLarge is returned for a diff GitHub would not give, or larger
// than MaxDiff.
var ErrDiffTooLarge = errors.New("the diff is too large to show")

// pullTimelineTypes are the events the pull request page shows.
const pullTimelineTypes = `[ISSUE_COMMENT, PULL_REQUEST_REVIEW, PULL_REQUEST_COMMIT, LABELED_EVENT, UNLABELED_EVENT,
  ASSIGNED_EVENT, UNASSIGNED_EVENT, CLOSED_EVENT, REOPENED_EVENT, MERGED_EVENT, RENAMED_TITLE_EVENT,
  MILESTONED_EVENT, DEMILESTONED_EVENT, CROSS_REFERENCED_EVENT, REFERENCED_EVENT, READY_FOR_REVIEW_EVENT,
  CONVERT_TO_DRAFT_EVENT, REVIEW_REQUESTED_EVENT, REVIEW_REQUEST_REMOVED_EVENT, REVIEW_DISMISSED_EVENT,
  HEAD_REF_FORCE_PUSHED_EVENT, HEAD_REF_DELETED_EVENT, BASE_REF_CHANGED_EVENT, LOCKED_EVENT, UNLOCKED_EVENT]`

const reviewerFields = `__typename ... on User { login } ... on Bot { login avatarUrl(size: 80) } ... on Mannequin { login } ... on Team { slug avatarUrl(size: 80) }`

const pullEventFields = `
    ... on PullRequestReview { id createdAt author { login ... on Bot { avatarUrl(size: 80) } } bodyHTML lastEditedAt authorAssociation state viewerCanUpdate viewerCanDelete comments { totalCount } ` + reactionFields + ` }
    ... on PullRequestCommit { id commit { abbreviatedOid messageHeadline url committedDate author { name user { login } } } }
    ... on MergedEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } mergeRefName commit { abbreviatedOid messageHeadline url } }
    ... on ReadyForReviewEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } }
    ... on ConvertToDraftEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } }
    ... on ReviewRequestedEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } requestedReviewer { ` + reviewerFields + ` } }
    ... on ReviewRequestRemovedEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } requestedReviewer { ` + reviewerFields + ` } }
    ... on ReviewDismissedEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } review { author { login ... on Bot { avatarUrl(size: 80) } } } }
    ... on HeadRefForcePushedEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } beforeCommit { abbreviatedOid } afterCommit { abbreviatedOid } }
    ... on HeadRefDeletedEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } headRefName }
    ... on BaseRefChangedEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } previousRefName currentRefName }
  }`

// pullTimelineFields are timelineFields with the events only a pull
// request has.
var pullTimelineFields = strings.TrimSuffix(timelineFields, "}") + pullEventFields

const checkFields = `statusCheckRollup { state contexts(first: 100) { totalCount nodes { __typename
  ... on CheckRun { name status conclusion detailsUrl isRequired(pullRequestNumber: $number) checkSuite { workflowRun { workflow { name } } } }
  ... on StatusContext { context state targetUrl description isRequired(pullRequestNumber: $number) } } } }`

const pullQuery = `query($owner: String!, $name: String!, $number: Int!, $last: Int!) {
  repository(owner: $owner, name: $name) {
    mergeCommitAllowed squashMergeAllowed rebaseMergeAllowed autoMergeAllowed viewerDefaultMergeMethod viewerPermission
    pullRequest(number: $number) {
      viewerDidAuthor viewerCanUpdate viewerCanLabel viewerCanAssign viewerCanClose viewerCanReopen viewerCanReact
      viewerCanEnableAutoMerge viewerCanDisableAutoMerge viewerLatestReview { state }
      ` + followFields + `
      closingIssuesReferences(first: 10) { nodes { __typename ` + refFields + ` } }
      autoMergeRequest { mergeMethod enabledBy { login ... on Bot { avatarUrl(size: 80) } } }
      isDraft ` + itemFields + `
      bodyHTML
      milestone { title }
      baseRefName baseRefOid headRefName headRefOid headRepository { nameWithOwner }
      merged mergedAt mergedBy { login ... on Bot { avatarUrl(size: 80) } }
      mergeCommit { oid parents(first: 2) { totalCount nodes { oid } } }
      mergeable mergeStateStatus reviewDecision
      additions deletions changedFiles commits { totalCount }
      ` + checkFields + `
      reviewRequests(first: 20) { nodes { requestedReviewer { ` + reviewerFields + ` } } }
      latestOpinionatedReviews(first: 20) { nodes { state author { login ... on Bot { avatarUrl(size: 80) } } } }
      ` + reactionFields + `
      timelineItems(last: $last, itemTypes: ` + pullTimelineTypes + `) { ` + "TIMELINE" + ` }
    }
  }
  ` + rateLimitField + `
}`

const threadsQuery = `query($owner: String!, $name: String!, $number: Int!, $after: String, $comments: Int!) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) {
      reviews(states: PENDING, first: 1) { nodes { id commit { oid } comments { totalCount } } }
      reviewThreads(first: 100, after: $after) {
        totalCount
        pageInfo { hasNextPage endCursor }
        nodes {
          id path diffSide startDiffSide line startLine originalLine isOutdated isResolved resolvedBy { login }
          viewerCanReply viewerCanResolve viewerCanUnresolve
          comments(first: $comments) { totalCount nodes {
            id createdAt author { login ... on Bot { avatarUrl(size: 80) } } bodyHTML lastEditedAt authorAssociation diffHunk
            viewerCanUpdate viewerCanDelete pullRequestReview { id } ` + reactionFields + `
          } }
        }
      }
    }
  }
  ` + rateLimitField + `
}`

// pullDocument is pullQuery with the timeline's fields in place of its mark.
func pullDocument() string { return strings.Replace(pullQuery, "TIMELINE", pullTimelineFields, 1) }

type pullNode struct {
	itemNode
	followNode
	BodyHTML                 string
	Milestone                *struct{ Title string }
	BaseRefName, HeadRefName string
	BaseRefOid               string
	HeadRefOid               string
	HeadRepository           *struct{ NameWithOwner string }
	Merged                   bool
	MergedAt                 *time.Time
	MergedBy                 *login
	MergeCommit              *struct {
		Oid     string
		Parents struct {
			TotalCount int
			Nodes      []struct{ Oid string }
		}
	}
	Mergeable, MergeStateStatus, ReviewDecision string
	Additions, Deletions, ChangedFiles          int
	Commits                                     struct{ TotalCount int }
	StatusCheckRollup                           *struct {
		State    string
		Contexts struct {
			TotalCount int
			Nodes      []struct {
				Typename   string `json:"__typename"`
				Name       string
				Status     string
				Conclusion string
				DetailsURL string `json:"detailsUrl"`
				IsRequired bool
				CheckSuite *struct {
					WorkflowRun *struct{ Workflow struct{ Name string } }
				}
				Context     string
				State       string
				TargetURL   string `json:"targetUrl"`
				Description string
			}
		}
	}
	ReviewRequests struct {
		Nodes []struct{ RequestedReviewer *reviewerNode }
	}
	LatestOpinionatedReviews struct {
		Nodes []struct {
			State  string
			Author *login
		}
	}
	ReactionGroups []reactionGroup
	TimelineItems  timelineNode

	ViewerDidAuthor, ViewerCanUpdate, ViewerCanLabel, ViewerCanAssign bool
	ViewerCanClose, ViewerCanReopen, ViewerCanReact                   bool
	ViewerCanEnableAutoMerge, ViewerCanDisableAutoMerge               bool
	ViewerLatestReview                                                *struct{ State string }
	AutoMergeRequest                                                  *struct {
		MergeMethod string
		EnabledBy   *login
	}
}

// repoMergeNode is what a repository says of merging its pull requests.
type repoMergeNode struct {
	MergeCommitAllowed, SquashMergeAllowed, RebaseMergeAllowed, AutoMergeAllowed bool
	ViewerDefaultMergeMethod, ViewerPermission                                   string
}

type reviewerNode struct {
	Typename string `json:"__typename"`
	Login    string
	Slug     string
	// AvatarURL is a team's picture, or a bot's: GitHub draws one when the
	// team has none, and neither is found by its name as a user's is by
	// the login
	AvatarURL string `json:"avatarUrl"`
}

func (r *reviewerNode) name() (string, bool) {
	if r == nil {
		return "", false
	}
	if r.Typename == "Team" {
		return r.Slug, true
	}
	return r.Login, false
}

// Pull reads a pull request: its body, the latest TimelinePage events, its
// checks and reviewers. Its review threads are read by Threads, and its
// diff by Diff. It costs 1 point.
func (c *Client) Pull(ctx context.Context, repo string, number int) (model.Pull, error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok {
		return model.Pull{}, fmt.Errorf("pull request: %q is not owner/name", repo)
	}
	vars := map[string]any{"owner": owner, "name": name, "number": number, "last": TimelinePage}
	var resp struct {
		Repository *struct {
			repoMergeNode
			PullRequest *pullNode
		}
	}
	if err := c.query(ctx, pullDocument(), vars, &resp); err != nil {
		if notFound(err) {
			return model.Pull{}, fmt.Errorf("pull request %s#%d: %w", repo, number, ErrNotFound)
		}
		return model.Pull{}, fmt.Errorf("pull request %s#%d: %w", repo, number, err)
	}
	if resp.Repository == nil || resp.Repository.PullRequest == nil {
		return model.Pull{}, fmt.Errorf("pull request %s#%d: %w", repo, number, ErrNotFound)
	}
	n := resp.Repository.PullRequest
	n.Typename = "PullRequest"
	p := n.pull()
	p.NoScope = !c.notificationsWritable()
	r := resp.Repository.repoMergeNode
	for _, m := range []struct {
		ok   bool
		name string
	}{{r.MergeCommitAllowed, "MERGE"}, {r.SquashMergeAllowed, "SQUASH"}, {r.RebaseMergeAllowed, "REBASE"}} {
		if m.ok {
			p.MergeMethods = append(p.MergeMethods, m.name)
		}
	}
	p.DefaultMethod, p.AutoMergeAllowed = r.ViewerDefaultMergeMethod, r.AutoMergeAllowed
	switch r.ViewerPermission {
	case "WRITE", "MAINTAIN", "ADMIN":
		p.Can.Merge = true
	}
	return p, nil
}

func (n *pullNode) pull() model.Pull {
	p := model.Pull{Item: n.item(), BodyHTML: n.BodyHTML, BaseRef: n.BaseRefName, HeadRef: n.HeadRefName, HeadOID: n.HeadRefOid,
		Merged: n.Merged, MergedBy: n.MergedBy.name(), Mergeable: n.Mergeable, MergeState: n.MergeStateStatus,
		ReviewDecision: n.ReviewDecision, Additions: n.Additions, Deletions: n.Deletions, ChangedFiles: n.ChangedFiles,
		Commits: n.Commits.TotalCount, Reactions: reactions(n.ReactionGroups)}
	if n.Milestone != nil {
		p.Milestone = n.Milestone.Title
	}
	if n.HeadRepository != nil {
		p.HeadRepo = n.HeadRepository.NameWithOwner
	}
	if n.MergedAt != nil {
		p.MergedAt = *n.MergedAt
	}
	// The diff is compared with a commit, so it is the same however often
	// it is read: the base branch's, as the pull request knows it. A merge
	// commit's base branch holds the head, and the diff would be empty:
	// the commit's first parent is the base before the merge.
	p.DiffBase = n.BaseRefOid
	if p.DiffBase == "" {
		p.DiffBase = n.BaseRefName
	}
	if m := n.MergeCommit; n.Merged && m != nil && m.Parents.TotalCount == 2 && len(m.Parents.Nodes) == 2 {
		p.DiffBase = m.Parents.Nodes[0].Oid
	}
	if r := n.StatusCheckRollup; r != nil {
		p.Checks = model.Checks{State: r.State, Total: r.Contexts.TotalCount}
		for _, x := range r.Contexts.Nodes {
			ch := model.Check{Required: x.IsRequired}
			if x.Typename == "StatusContext" {
				ch.Name, ch.Conclusion, ch.URL, ch.Description = x.Context, x.State, x.TargetURL, x.Description
			} else {
				ch.Name, ch.Status, ch.Conclusion, ch.URL = x.Name, x.Status, x.Conclusion, x.DetailsURL
				if s := x.CheckSuite; s != nil && s.WorkflowRun != nil {
					ch.Workflow = s.WorkflowRun.Workflow.Name
				}
			}
			p.Checks.Runs = append(p.Checks.Runs, ch)
		}
	}
	seen := map[string]bool{}
	for _, r := range n.LatestOpinionatedReviews.Nodes {
		if l := r.Author.name(); l != "" && !seen[l] {
			seen[l] = true
			p.Reviewers = append(p.Reviewers, model.Reviewer{Login: l, State: r.State, AvatarURL: r.Author.picture()})
		}
	}
	for _, r := range n.ReviewRequests.Nodes {
		l, team := r.RequestedReviewer.name()
		if l == "" {
			continue
		}
		// asked again after a review: the request is what is pending
		if i := indexOf(p.Reviewers, l, team); i >= 0 {
			p.Reviewers[i].State = "REQUESTED"
			continue
		}
		rv := model.Reviewer{Login: l, Team: team, State: "REQUESTED", AvatarURL: r.RequestedReviewer.AvatarURL}
		p.Reviewers = append(p.Reviewers, rv)
	}
	p.Timeline = n.TimelineItems.timeline()
	p.Following = n.following()
	p.Mine = n.ViewerDidAuthor
	p.Can = model.PullCan{Update: n.ViewerCanUpdate, Label: n.ViewerCanLabel, Assign: n.ViewerCanAssign, Close: n.ViewerCanClose,
		Reopen: n.ViewerCanReopen, React: n.ViewerCanReact, EnableAutoMerge: n.ViewerCanEnableAutoMerge,
		DisableAutoMerge: n.ViewerCanDisableAutoMerge}
	if r := n.ViewerLatestReview; r != nil {
		p.ViewerReview = r.State
	}
	if a := n.AutoMergeRequest; a != nil {
		p.AutoMerge = &model.AutoMerge{Method: a.MergeMethod, By: a.EnabledBy.name()}
	}
	return p
}

func indexOf(rs []model.Reviewer, login string, team bool) int {
	for i, r := range rs {
		if r.Login == login && r.Team == team {
			return i
		}
	}
	return -1
}

type threadNode struct {
	ID                                                   string
	Path                                                 string
	DiffSide, StartDiffSide                              string
	ViewerCanReply, ViewerCanResolve, ViewerCanUnresolve bool
	Line                                                 *int
	StartLine                                            *int
	OriginalLine                                         *int
	IsOutdated                                           bool
	IsResolved                                           bool
	ResolvedBy                                           *login
	Comments                                             struct {
		TotalCount int
		Nodes      []struct {
			eventNode
			DiffHunk          string
			PullRequestReview *struct{ ID string }
		}
	}
}

func deref(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

// Threads reads the review threads of a pull request, up to MaxThreads,
// in pages of 100, and the viewer's pending review. Each page costs 1
// point.
func (c *Client) Threads(ctx context.Context, repo string, number int) (model.ReviewThreads, error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok {
		return model.ReviewThreads{}, fmt.Errorf("threads: %q is not owner/name", repo)
	}
	out := model.ReviewThreads{Threads: []model.Thread{}}
	var after any
	for len(out.Threads) < MaxThreads {
		var resp struct {
			Repository *struct {
				PullRequest *struct {
					Reviews struct {
						Nodes []struct {
							ID       string
							Commit   *struct{ Oid string }
							Comments struct{ TotalCount int }
						}
					}
					ReviewThreads struct {
						TotalCount int
						PageInfo   struct {
							HasNextPage bool
							EndCursor   string
						}
						Nodes []threadNode
					}
				}
			}
		}
		vars := map[string]any{"owner": owner, "name": name, "number": number, "after": after, "comments": MaxThreadComments}
		if err := c.query(ctx, threadsQuery, vars, &resp); err != nil {
			return model.ReviewThreads{}, fmt.Errorf("review threads of %s#%d: %w", repo, number, err)
		}
		if resp.Repository == nil || resp.Repository.PullRequest == nil {
			return model.ReviewThreads{}, fmt.Errorf("review threads of %s#%d: %w", repo, number, ErrNotFound)
		}
		pr := resp.Repository.PullRequest
		// only the viewer sees a pending review: it is the viewer's
		if ns := pr.Reviews.Nodes; len(ns) > 0 && out.Pending == nil {
			out.Pending = &model.PendingReview{ID: ns[0].ID, Comments: ns[0].Comments.TotalCount}
			if ns[0].Commit != nil {
				out.Pending.Commit = ns[0].Commit.Oid
			}
		}
		rt := pr.ReviewThreads
		out.Total = rt.TotalCount
		for _, t := range rt.Nodes {
			th := model.Thread{ID: t.ID, Path: t.Path, Side: t.DiffSide, StartSide: t.StartDiffSide, Line: deref(t.Line),
				StartLine: deref(t.StartLine), OriginalLine: deref(t.OriginalLine), Outdated: t.IsOutdated, Resolved: t.IsResolved,
				ResolvedBy: t.ResolvedBy.name(), Total: t.Comments.TotalCount, Comments: []model.Event{},
				CanReply: t.ViewerCanReply, CanResolve: t.ViewerCanResolve, CanUnresolve: t.ViewerCanUnresolve}
			// GitHub gives a thread on one line that line as its start too
			if th.StartLine == th.Line {
				th.StartLine, th.StartSide = 0, ""
			}
			for i, cm := range t.Comments.Nodes {
				cm.Typename = "IssueComment"
				e := cm.event()
				e.Kind = "PullRequestReviewComment"
				if i == 0 {
					th.DiffHunk = cm.DiffHunk
					if cm.PullRequestReview != nil {
						th.Review = cm.PullRequestReview.ID
					}
				}
				th.Comments = append(th.Comments, e)
			}
			out.Threads = append(out.Threads, th)
		}
		if !rt.PageInfo.HasNextPage {
			break
		}
		after = rt.PageInfo.EndCursor
	}
	return out, nil
}

// isRef says whether s may name a commit or a branch in a URL's path: no
// part of it may climb out of the compare.
func isRef(s string) bool {
	if s == "" || len(s) > 255 || strings.HasPrefix(s, "/") {
		return false
	}
	for part := range strings.SplitSeq(s, "/") {
		if part == "" || part == "." || part == ".." || strings.ContainsAny(part, "?#\\") {
			return false
		}
	}
	return true
}

// Diff reads the change of a pull request at head, compared with base (a
// branch or a commit), and cuts it by file. Asked for by the commit, it
// does not change when the pull request is pushed to.
func (c *Client) Diff(ctx context.Context, repo, base, head string) ([]diff.File, error) {
	if !isRef(base) || !isRef(head) {
		return nil, fmt.Errorf("diff of %s: %q...%q are not commits or branches", repo, base, head)
	}
	ref := func(s string) string { return strings.ReplaceAll(url.PathEscape(s), "%2F", "/") }
	u := c.base + "repos/" + repo + "/compare/" + ref(base) + "..." + ref(head)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github.diff")
	resp, err := c.rest.Do(req)
	if err != nil {
		return nil, fmt.Errorf("diff of %s: %w", repo, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		var e struct{ Message string }
		_ = json.Unmarshal(b, &e)
		he := &HTTPError{Status: resp.StatusCode, Message: e.Message}
		// GitHub says a diff is too large or takes too long with these
		if resp.StatusCode == http.StatusNotAcceptable || (resp.StatusCode == http.StatusUnprocessableEntity && strings.Contains(strings.ToLower(e.Message), "diff")) {
			return nil, fmt.Errorf("diff of %s: %w: %w", repo, ErrDiffTooLarge, he)
		}
		return nil, fmt.Errorf("diff of %s: %w", repo, he)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, MaxDiff+1))
	if err != nil {
		return nil, fmt.Errorf("diff of %s: %w", repo, err)
	}
	if len(b) > MaxDiff {
		return nil, fmt.Errorf("diff of %s: %w", repo, ErrDiffTooLarge)
	}
	return diff.Split(b), nil
}

// MaxCommits is how many of a pull request's commits are read: its last.
const MaxCommits = 100

const commitsQuery = `query($owner: String!, $name: String!, $number: Int!, $last: Int!) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) {
      commits(last: $last) { totalCount nodes { commit {
        oid messageHeadline committedDate url
        authors(first: 1) { nodes { name user { login } } }
        statusCheckRollup { state }
      } } }
    }
  }
  ` + rateLimitField + `
}`

// Commits reads the last MaxCommits commits of a pull request.
func (c *Client) Commits(ctx context.Context, repo string, number int) (model.Commits, error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok {
		return model.Commits{}, fmt.Errorf("commits: %q is not owner/name", repo)
	}
	var resp struct {
		Repository *struct {
			PullRequest *struct {
				Commits struct {
					TotalCount int
					Nodes      []struct {
						Commit struct {
							Oid, MessageHeadline, URL string
							CommittedDate             time.Time
							Authors                   struct {
								Nodes []struct {
									Name string
									User *login
								}
							}
							StatusCheckRollup *struct{ State string }
						}
					}
				}
			}
		}
	}
	vars := map[string]any{"owner": owner, "name": name, "number": number, "last": MaxCommits}
	if err := c.query(ctx, commitsQuery, vars, &resp); err != nil {
		return model.Commits{}, fmt.Errorf("commits of %s#%d: %w", repo, number, err)
	}
	if resp.Repository == nil || resp.Repository.PullRequest == nil {
		return model.Commits{}, fmt.Errorf("commits of %s#%d: %w", repo, number, ErrNotFound)
	}
	cs := resp.Repository.PullRequest.Commits
	out := model.Commits{Commits: []model.Commit{}, Total: cs.TotalCount}
	for _, n := range cs.Nodes {
		k := n.Commit
		cm := model.Commit{OID: k.Oid, Headline: k.MessageHeadline, At: k.CommittedDate, URL: k.URL}
		if a := k.Authors.Nodes; len(a) > 0 {
			cm.Author = a[0].User.name()
			if cm.Author == "" {
				cm.Author = a[0].Name
			}
		}
		if s := k.StatusCheckRollup; s != nil {
			cm.Checks = s.State
		}
		out.Commits = append(out.Commits, cm)
	}
	return out, nil
}

// maxViewedPages is how many pages of a pull request's files are read for
// which the viewer has viewed: GitHub gives 100 a page.
const maxViewedPages = 10

const viewedQuery = `query($owner: String!, $name: String!, $number: Int!, $after: String) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) {
      files(first: 100, after: $after) { pageInfo { hasNextPage endCursor } nodes { path viewerViewedState } }
    }
  }
  ` + rateLimitField + `
}`

// Viewed returns the paths of a pull request's files the viewer marked as
// viewed, and not changed since.
func (c *Client) Viewed(ctx context.Context, repo string, number int) ([]string, error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok {
		return nil, fmt.Errorf("viewed: %q is not owner/name", repo)
	}
	out := []string{}
	var after any
	for range maxViewedPages {
		var resp struct {
			Repository *struct {
				PullRequest *struct {
					Files *struct {
						PageInfo struct {
							HasNextPage bool
							EndCursor   string
						}
						Nodes []struct{ Path, ViewerViewedState string }
					}
				}
			}
		}
		vars := map[string]any{"owner": owner, "name": name, "number": number, "after": after}
		if err := c.query(ctx, viewedQuery, vars, &resp); err != nil {
			return nil, fmt.Errorf("viewed files of %s#%d: %w", repo, number, err)
		}
		if resp.Repository == nil || resp.Repository.PullRequest == nil {
			return nil, fmt.Errorf("viewed files of %s#%d: %w", repo, number, ErrNotFound)
		}
		f := resp.Repository.PullRequest.Files
		if f == nil {
			break
		}
		for _, n := range f.Nodes {
			if n.ViewerViewedState == "VIEWED" {
				out = append(out, n.Path)
			}
		}
		if !f.PageInfo.HasNextPage {
			break
		}
		after = f.PageInfo.EndCursor
	}
	return out, nil
}

// SetViewed marks the file at path of the pull request id as viewed by the
// viewer, or not.
func (c *Client) SetViewed(ctx context.Context, id, path string, viewed bool) error {
	f := "unmarkFileAsViewed"
	if viewed {
		f = "markFileAsViewed"
	}
	q := `mutation($id: ID!, $path: String!) { ` + f + `(input: {pullRequestId: $id, path: $path}) ` + done + ` }`
	var resp map[string]json.RawMessage
	if err := c.mutate(ctx, q, map[string]any{"id": id, "path": path}, &resp); err != nil {
		return fmt.Errorf("%s: %w", f, err)
	}
	return nil
}
