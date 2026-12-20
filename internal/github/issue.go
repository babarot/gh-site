package github

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/babarot/gh-site/internal/model"
)

// TimelinePage is how many events of an issue's timeline are read at once,
// the latest first.
const TimelinePage = 50

// projectsRetry is how long after GitHub said the token may not read
// Projects they are left out of the issue query, before it is tried again:
// gh auth refresh -s read:project takes effect without a restart.
const projectsRetry = 10 * time.Minute

// ErrNotFound is returned for an issue that does not exist, or that the
// token may not read.
var ErrNotFound = errors.New("not found, or the token cannot read it")

// timelineTypes are the events the issue page shows. Others, such as
// subscribing or being mentioned, would fill the pages with nothing to read.
const timelineTypes = `[ISSUE_COMMENT, LABELED_EVENT, UNLABELED_EVENT, ASSIGNED_EVENT, UNASSIGNED_EVENT,
  CLOSED_EVENT, REOPENED_EVENT, RENAMED_TITLE_EVENT, MILESTONED_EVENT, DEMILESTONED_EVENT,
  CROSS_REFERENCED_EVENT, REFERENCED_EVENT, SUB_ISSUE_ADDED_EVENT, SUB_ISSUE_REMOVED_EVENT,
  PARENT_ISSUE_ADDED_EVENT, PARENT_ISSUE_REMOVED_EVENT, ISSUE_TYPE_ADDED_EVENT, ISSUE_TYPE_CHANGED_EVENT,
  ISSUE_TYPE_REMOVED_EVENT, LOCKED_EVENT, UNLOCKED_EVENT, PINNED_EVENT, MARKED_AS_DUPLICATE_EVENT, TRANSFERRED_EVENT]`

const refFields = `id number title state url repository { nameWithOwner }`

// followFields are what Following holds of an issue or a pull request, but
// what it links to.
const followFields = `viewerSubscription viewerCanSubscribe participants(first: 20) { totalCount nodes { login } }`

// followNode is what followFields read, with what an issue or a pull
// request links to.
type followNode struct {
	ViewerSubscription string
	ViewerCanSubscribe bool
	Participants       struct {
		TotalCount int
		Nodes      []login
	}
	ClosedBy struct{ Nodes []refNode } `json:"closedByPullRequestsReferences"`
	Closing  struct{ Nodes []refNode } `json:"closingIssuesReferences"`
}

func (n followNode) following() model.Following {
	t := model.Following{Subscription: n.ViewerSubscription, CanSubscribe: n.ViewerCanSubscribe, ParticipantCount: n.Participants.TotalCount}
	for _, p := range n.Participants.Nodes {
		t.Participants = append(t.Participants, p.Login)
	}
	for _, r := range append(n.ClosedBy.Nodes, n.Closing.Nodes...) {
		if ref := r.ref(); ref != nil {
			t.Linked = append(t.Linked, *ref)
		}
	}
	return t
}

// reactionFields are the reactions to an issue or comment, by content.
const reactionFields = `reactionGroups { content viewerHasReacted reactors { totalCount } }`

const timelineFields = `totalCount
  pageInfo { hasPreviousPage startCursor }
  nodes {
    __typename
    ... on IssueComment { id createdAt author { login ... on Bot { avatarUrl(size: 80) } } bodyHTML lastEditedAt authorAssociation viewerCanUpdate viewerCanDelete ` + reactionFields + ` }
    ... on LabeledEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } label { name color } }
    ... on UnlabeledEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } label { name color } }
    ... on AssignedEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } assignee { ... on User { login } ... on Bot { login } ... on Mannequin { login } } }
    ... on UnassignedEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } assignee { ... on User { login } ... on Bot { login } ... on Mannequin { login } } }
    ... on ClosedEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } stateReason closer { __typename ... on PullRequest { ` + refFields + ` } ... on Commit { abbreviatedOid messageHeadline url } } }
    ... on ReopenedEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } }
    ... on RenamedTitleEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } previousTitle currentTitle }
    ... on MilestonedEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } milestoneTitle }
    ... on DemilestonedEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } milestoneTitle }
    ... on CrossReferencedEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } willCloseTarget source { __typename ... on Issue { ` + refFields + ` } ... on PullRequest { isDraft ` + refFields + ` } } }
    ... on ReferencedEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } commit { abbreviatedOid messageHeadline url } }
    ... on SubIssueAddedEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } subIssue { ` + refFields + ` } }
    ... on SubIssueRemovedEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } subIssue { ` + refFields + ` } }
    ... on ParentIssueAddedEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } parent { ` + refFields + ` } }
    ... on ParentIssueRemovedEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } parent { ` + refFields + ` } }
    ... on IssueTypeAddedEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } issueType { name } }
    ... on IssueTypeChangedEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } issueType { name } prevIssueType { name } }
    ... on IssueTypeRemovedEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } issueType { name } }
    ... on LockedEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } lockReason }
    ... on UnlockedEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } }
    ... on PinnedEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } }
    ... on MarkedAsDuplicateEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } canonical { __typename ... on Issue { ` + refFields + ` } ... on PullRequest { ` + refFields + ` } } }
    ... on TransferredEvent { id createdAt actor { login ... on Bot { avatarUrl(size: 80) } } fromRepository { nameWithOwner } }
  }`

const fieldName = `field { ... on ProjectV2FieldCommon { id name } }`

const projectFields = `projectItems(first: 10) { nodes { id isArchived project { id title number url }
  fieldValues(first: 30) { nodes { __typename
    ... on ProjectV2ItemFieldSingleSelectValue { name color optionId ` + fieldName + ` }
    ... on ProjectV2ItemFieldTextValue { text ` + fieldName + ` }
    ... on ProjectV2ItemFieldNumberValue { number ` + fieldName + ` }
    ... on ProjectV2ItemFieldDateValue { date ` + fieldName + ` }
    ... on ProjectV2ItemFieldIterationValue { title ` + fieldName + ` }
  } } } }`

// detailFragment is what the issue page shows of an issue, read by the
// query and given back by every write, so the page is drawn from the
// write's answer. It needs $last.
func detailFragment(projects bool) string {
	p := ""
	if projects {
		p = projectFields
	}
	return `fragment Detail on Issue {
  ` + itemFields + `
  stateReason bodyHTML
  milestone { title }
  issueType { name color }
  parent { ` + refFields + ` }
  subIssuesSummary { total completed }
  subIssues(first: 50) { nodes { ` + refFields + ` } }
  viewerCanUpdate viewerCanLabel viewerCanAssign viewerCanSetMilestone viewerCanType viewerCanClose viewerCanReopen viewerCanReact
  ` + followFields + `
  closedByPullRequestsReferences(first: 10, includeClosedPrs: true) { nodes { __typename isDraft ` + refFields + ` } }
  ` + reactionFields + `
  ` + p + `
  timelineItems(last: $last, itemTypes: ` + timelineTypes + `) { ` + timelineFields + ` }
}`
}

func issueQuery(projects bool) string {
	return `query($owner: String!, $name: String!, $number: Int!, $last: Int!) {
  repository(owner: $owner, name: $name) {
    issueOrPullRequest(number: $number) {
      __typename
      ... on PullRequest { id number title state isDraft repository { nameWithOwner } }
      ... on Issue { ...Detail }
    }
  }
  ` + rateLimitField + `
}
` + detailFragment(projects)
}

// olderQuery reads the events of an issue or a pull request before a
// cursor.
var olderQuery = `query($owner: String!, $name: String!, $number: Int!, $last: Int!, $before: String!) {
  repository(owner: $owner, name: $name) {
    issueOrPullRequest(number: $number) {
      ... on Issue { timelineItems(last: $last, before: $before, itemTypes: ` + timelineTypes + `) { ` + timelineFields + ` } }
      ... on PullRequest { timelineItems(last: $last, before: $before, itemTypes: ` + pullTimelineTypes + `) { ` + pullTimelineFields + ` } }
    }
  }
  ` + rateLimitField + `
}`

type refNode struct {
	Typename   string `json:"__typename"`
	ID         string
	Number     int
	Title      string
	State      string
	IsDraft    bool
	Repository struct{ NameWithOwner string }
}

func (r *refNode) ref() *model.Ref {
	if r == nil || r.Number == 0 {
		return nil
	}
	return &model.Ref{ID: r.ID, Repo: r.Repository.NameWithOwner, Number: r.Number, PR: r.Typename == "PullRequest", Title: r.Title, State: r.State, Draft: r.IsDraft}
}

// login is someone GitHub names: a user, or a bot with its picture,
// which its login does not find as a user's does.
type login struct {
	Login     string
	AvatarURL string `json:"avatarUrl"`
}

func (l *login) name() string {
	if l == nil {
		return ""
	}
	return l.Login
}

// picture is a bot's picture; empty for a user, found by the login.
func (l *login) picture() string {
	if l == nil {
		return ""
	}
	return l.AvatarURL
}

type eventNode struct {
	Typename          string `json:"__typename"`
	ID                string
	CreatedAt         time.Time
	Author, Actor     *login
	BodyHTML          string
	LastEditedAt      *time.Time
	AuthorAssociation string
	Label             *struct{ Name, Color string }
	Assignee          *login
	StateReason       string
	Closer            *struct {
		refNode
		AbbreviatedOid  string
		MessageHeadline string
		URL             string
	}
	PreviousTitle, CurrentTitle string
	MilestoneTitle              string
	WillCloseTarget             bool
	Source                      *refNode
	Commit                      *struct {
		AbbreviatedOid, MessageHeadline string
		URL                             string
		CommittedDate                   time.Time
		Author                          *struct {
			Name string
			User *login
		}
	}
	State                       string
	Comments                    *struct{ TotalCount int }
	MergeRefName                string
	RequestedReviewer           *reviewerNode
	Review                      *struct{ Author *login }
	BeforeCommit, AfterCommit   *struct{ AbbreviatedOid string }
	HeadRefName                 string
	PreviousRefName             string
	CurrentRefName              string
	SubIssue, Parent, Canonical *refNode
	IssueType, PrevIssueType    *struct{ Name string }
	LockReason                  string
	FromRepository              *struct{ NameWithOwner string }
	ViewerCanUpdate             bool
	ViewerCanDelete             bool
	ReactionGroups              []reactionGroup
}

type reactionGroup struct {
	Content          string
	ViewerHasReacted bool
	Reactors         struct{ TotalCount int }
}

// reactions are the contents someone reacted with.
func reactions(gs []reactionGroup) []model.Reaction {
	var out []model.Reaction
	for _, g := range gs {
		if g.Reactors.TotalCount > 0 {
			out = append(out, model.Reaction{Content: g.Content, Count: g.Reactors.TotalCount, Mine: g.ViewerHasReacted})
		}
	}
	return out
}

func (n eventNode) event() model.Event {
	e := model.Event{ID: n.ID, Kind: n.Typename, At: n.CreatedAt, Actor: n.Actor.name(), ActorAvatarURL: n.Actor.picture()}
	switch n.Typename {
	case "IssueComment":
		e.Actor, e.ActorAvatarURL, e.BodyHTML, e.Edited, e.Association = n.Author.name(), n.Author.picture(), n.BodyHTML, n.LastEditedAt != nil, n.AuthorAssociation
		e.Reactions, e.CanEdit, e.CanDelete = reactions(n.ReactionGroups), n.ViewerCanUpdate, n.ViewerCanDelete
	case "LabeledEvent", "UnlabeledEvent":
		if n.Label != nil {
			e.Label = &model.Label{Name: n.Label.Name, Color: n.Label.Color}
		}
	case "AssignedEvent", "UnassignedEvent":
		e.Subject = n.Assignee.name()
	case "ClosedEvent":
		e.Reason = n.StateReason
		if c := n.Closer; c != nil {
			if c.Typename == "Commit" {
				e.Commit, e.CommitTitle, e.CommitURL = c.AbbreviatedOid, c.MessageHeadline, c.URL
			} else {
				e.Ref = c.ref()
			}
		}
	case "RenamedTitleEvent":
		e.From, e.To = n.PreviousTitle, n.CurrentTitle
	case "MilestonedEvent", "DemilestonedEvent":
		e.Subject = n.MilestoneTitle
	case "CrossReferencedEvent":
		e.Ref, e.WillClose = n.Source.ref(), n.WillCloseTarget
	case "ReferencedEvent":
		if n.Commit != nil {
			e.Commit, e.CommitTitle, e.CommitURL = n.Commit.AbbreviatedOid, n.Commit.MessageHeadline, n.Commit.URL
		}
	case "SubIssueAddedEvent", "SubIssueRemovedEvent":
		e.Ref = n.SubIssue.ref()
	case "ParentIssueAddedEvent", "ParentIssueRemovedEvent":
		e.Ref = n.Parent.ref()
	case "MarkedAsDuplicateEvent":
		e.Ref = n.Canonical.ref()
	case "IssueTypeAddedEvent", "IssueTypeRemovedEvent", "IssueTypeChangedEvent":
		if n.IssueType != nil {
			e.Subject, e.To = n.IssueType.Name, n.IssueType.Name
		}
		if n.PrevIssueType != nil {
			e.From = n.PrevIssueType.Name
		}
	case "LockedEvent":
		e.Subject = n.LockReason
	case "PullRequestReview":
		e.Actor, e.ActorAvatarURL, e.BodyHTML, e.Edited, e.Association = n.Author.name(), n.Author.picture(), n.BodyHTML, n.LastEditedAt != nil, n.AuthorAssociation
		e.Reactions, e.CanEdit, e.CanDelete, e.State = reactions(n.ReactionGroups), n.ViewerCanUpdate, n.ViewerCanDelete, n.State
		if n.Comments != nil {
			e.Threads = n.Comments.TotalCount
		}
	case "PullRequestCommit":
		if c := n.Commit; c != nil {
			e.Commit, e.CommitTitle, e.CommitURL, e.At = c.AbbreviatedOid, c.MessageHeadline, c.URL, c.CommittedDate
			if c.Author != nil {
				e.Actor = c.Author.User.name()
				if e.Actor == "" {
					e.Actor = c.Author.Name
				}
			}
		}
	case "MergedEvent":
		e.Subject = n.MergeRefName
		if n.Commit != nil {
			e.Commit, e.CommitURL = n.Commit.AbbreviatedOid, n.Commit.URL
		}
	case "ReviewRequestedEvent", "ReviewRequestRemovedEvent":
		e.Subject, _ = n.RequestedReviewer.name()
	case "ReviewDismissedEvent":
		if n.Review != nil {
			e.Subject = n.Review.Author.name()
		}
	case "HeadRefForcePushedEvent":
		if n.BeforeCommit != nil {
			e.From = n.BeforeCommit.AbbreviatedOid
		}
		if n.AfterCommit != nil {
			e.To = n.AfterCommit.AbbreviatedOid
		}
	case "HeadRefDeletedEvent":
		e.Subject = n.HeadRefName
	case "BaseRefChangedEvent":
		e.From, e.To = n.PreviousRefName, n.CurrentRefName
	case "TransferredEvent":
		if n.FromRepository != nil {
			e.Subject = n.FromRepository.NameWithOwner
		}
	}
	return e
}

type timelineNode struct {
	TotalCount int
	PageInfo   struct {
		HasPreviousPage bool
		StartCursor     string
	}
	Nodes []eventNode
}

func (t timelineNode) timeline() model.Timeline {
	out := model.Timeline{Total: t.TotalCount, Events: []model.Event{}}
	if t.PageInfo.HasPreviousPage {
		out.Before = t.PageInfo.StartCursor
	}
	for _, n := range t.Nodes {
		if n.ID != "" {
			out.Events = append(out.Events, n.event())
		}
	}
	return out
}

type fieldValueNode struct {
	Typename string `json:"__typename"`
	Name     string
	Color    string
	OptionID string
	Text     string
	Number   *float64
	Date     string
	Title    string
	Field    *struct{ ID, Name string }
}

func (f fieldValueNode) value() (model.FieldValue, bool) {
	if f.Field == nil || f.Field.Name == "" {
		return model.FieldValue{}, false
	}
	v := model.FieldValue{Field: f.Field.Name, FieldID: f.Field.ID}
	switch f.Typename {
	case "ProjectV2ItemFieldSingleSelectValue":
		v.Value, v.Color, v.OptionID = f.Name, f.Color, f.OptionID
	case "ProjectV2ItemFieldTextValue":
		// The Title field is the issue's own title
		if f.Field.Name == "Title" {
			return v, false
		}
		v.Value = f.Text
	case "ProjectV2ItemFieldNumberValue":
		if f.Number != nil {
			v.Value = strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%f", *f.Number), "0"), ".")
		}
	case "ProjectV2ItemFieldDateValue":
		v.Value = f.Date
	case "ProjectV2ItemFieldIterationValue":
		v.Value = f.Title
	default:
		return v, false
	}
	return v, v.Value != ""
}

type issueNode struct {
	itemNode
	followNode
	StateReason                                                             string
	BodyHTML                                                                string
	Milestone                                                               *struct{ Title string }
	IssueType                                                               *struct{ Name, Color string }
	Parent                                                                  *refNode
	Summary                                                                 struct{ Total, Completed int } `json:"subIssuesSummary"`
	SubIssues                                                               struct{ Nodes []refNode }
	ViewerCanUpdate, ViewerCanLabel, ViewerCanAssign, ViewerCanSetMilestone bool
	ViewerCanType, ViewerCanClose, ViewerCanReopen, ViewerCanReact          bool
	ReactionGroups                                                          []reactionGroup
	Projects                                                                *struct {
		Nodes []struct {
			ID         string
			IsArchived bool
			Project    struct {
				ID     string
				Title  string
				Number int
				URL    string
			}
			FieldValues struct{ Nodes []fieldValueNode }
		}
	} `json:"projectItems"`
	TimelineItems timelineNode
}

// Issue reads an issue: its body, the latest TimelinePage events, its
// parent and sub-issues, and, when the token may, its Projects. It costs 1
// point and takes about a second; one with many references takes a few. A
// pull request comes back with only its Item, PR set.
func (c *Client) Issue(ctx context.Context, repo string, number int) (model.Issue, error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok {
		return model.Issue{}, fmt.Errorf("issue: %q is not owner/name", repo)
	}
	c.mu.Lock()
	projects := c.noProjects.IsZero() || c.now().Sub(c.noProjects) >= projectsRetry
	c.mu.Unlock()
	vars := map[string]any{"owner": owner, "name": name, "number": number, "last": TimelinePage}
	var resp struct {
		Repository *struct {
			IssueOrPullRequest *issueNode
		}
	}
	err := c.query(ctx, issueQuery(projects), vars, &resp)
	if err != nil && projects && scopesShort(err) {
		c.mu.Lock()
		c.noProjects = c.now()
		c.mu.Unlock()
		projects = false
		err = c.query(ctx, issueQuery(false), vars, &resp)
	}
	if err != nil {
		if notFound(err) {
			return model.Issue{}, fmt.Errorf("issue %s#%d: %w", repo, number, ErrNotFound)
		}
		return model.Issue{}, fmt.Errorf("issue %s#%d: %w", repo, number, err)
	}
	if resp.Repository == nil || resp.Repository.IssueOrPullRequest == nil {
		return model.Issue{}, fmt.Errorf("issue %s#%d: %w", repo, number, ErrNotFound)
	}
	n := resp.Repository.IssueOrPullRequest
	if n.Typename == "PullRequest" {
		return model.Issue{Item: n.item()}, nil
	}
	return c.issue(n, projects), nil
}

// issue is what the issue page shows of n, read with projects or without.
func (c *Client) issue(n *issueNode, projects bool) model.Issue {
	is := model.Issue{Item: n.item()}
	is.StateReason, is.BodyHTML = n.StateReason, n.BodyHTML
	if n.Milestone != nil {
		is.Milestone = n.Milestone.Title
	}
	if n.IssueType != nil {
		is.Type, is.TypeColor = n.IssueType.Name, n.IssueType.Color
	}
	is.Parent = n.Parent.ref()
	is.SubTotal, is.SubDone = n.Summary.Total, n.Summary.Completed
	for _, s := range n.SubIssues.Nodes {
		if r := s.ref(); r != nil {
			is.SubIssues = append(is.SubIssues, *r)
		}
	}
	is.ProjectsUnread = !projects
	if projects {
		is.Projects = []model.ProjectItem{}
		if n.Projects != nil {
			for _, p := range n.Projects.Nodes {
				if p.IsArchived {
					continue
				}
				pi := model.ProjectItem{ItemID: p.ID, ProjectID: p.Project.ID, Project: p.Project.Title, Number: p.Project.Number, URL: p.Project.URL}
				for _, f := range p.FieldValues.Nodes {
					if v, ok := f.value(); ok {
						pi.Fields = append(pi.Fields, v)
					}
				}
				is.Projects = append(is.Projects, pi)
			}
		}
	}
	is.Timeline = n.TimelineItems.timeline()
	is.Following = n.following()
	is.NoScope = !c.notificationsWritable()
	is.Reactions = reactions(n.ReactionGroups)
	is.Can = model.Can{Update: n.ViewerCanUpdate, Label: n.ViewerCanLabel, Assign: n.ViewerCanAssign, Milestone: n.ViewerCanSetMilestone,
		Type: n.ViewerCanType, Close: n.ViewerCanClose, Reopen: n.ViewerCanReopen, React: n.ViewerCanReact}
	is.ProjectsReadOnly = projects && !c.projectWritable()
	return is
}

// OlderEvents reads the TimelinePage events of an issue or a pull request
// before the cursor.
func (c *Client) OlderEvents(ctx context.Context, repo string, number int, before string) (model.Timeline, error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok || before == "" {
		return model.Timeline{}, fmt.Errorf("timeline: %q #%d before %q", repo, number, before)
	}
	var resp struct {
		Repository *struct {
			IssueOrPullRequest *struct{ TimelineItems timelineNode }
		}
	}
	vars := map[string]any{"owner": owner, "name": name, "number": number, "last": TimelinePage, "before": before}
	if err := c.query(ctx, olderQuery, vars, &resp); err != nil {
		return model.Timeline{}, fmt.Errorf("timeline of %s#%d: %w", repo, number, err)
	}
	if resp.Repository == nil || resp.Repository.IssueOrPullRequest == nil {
		return model.Timeline{}, fmt.Errorf("timeline of %s#%d: %w", repo, number, ErrNotFound)
	}
	return resp.Repository.IssueOrPullRequest.TimelineItems.timeline(), nil
}

// scopesShort says whether GitHub refused a query for the token's scopes.
func scopesShort(err error) bool {
	ge, ok := errors.AsType[*api.GraphQLError](err)
	if !ok {
		return false
	}
	for _, e := range ge.Errors {
		if e.Type == "INSUFFICIENT_SCOPES" {
			return true
		}
	}
	return false
}

// notFound says whether every error GitHub gave is something not found.
func notFound(err error) bool {
	ge, ok := errors.AsType[*api.GraphQLError](err)
	if !ok || len(ge.Errors) == 0 {
		return false
	}
	for _, e := range ge.Errors {
		if e.Type != "NOT_FOUND" {
			return false
		}
	}
	return true
}
