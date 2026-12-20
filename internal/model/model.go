// Package model holds the types the packages of gh-site pass to each other:
// what is known of GitHub, without how it was fetched or kept.
package model

import (
	"slices"
	"strings"
	"time"
)

// Viewer is the GitHub user gh is logged in as.
type Viewer struct {
	Login string
	Name  string
	// AvatarURL is GitHub's URL of the user's picture. The page shows it
	// through the server, never from GitHub directly.
	AvatarURL string
	// Orgs are the organizations the user is a member of, by login.
	Orgs []string
}

// IsZero is true for the Viewer of no one.
func (v Viewer) IsZero() bool { return v.Login == "" }

// Equal says whether v and w are the same in every field.
func (v Viewer) Equal(w Viewer) bool {
	return v.Login == w.Login && v.Name == w.Name && v.AvatarURL == w.AvatarURL && slices.Equal(v.Orgs, w.Orgs)
}

// Item states, as GitHub names them.
const (
	StateOpen   = "OPEN"
	StateClosed = "CLOSED"
	StateMerged = "MERGED"
)

// Item is one issue or pull request, with the fields a list shows: those a
// search returns cheaply.
type Item struct {
	// ID is GitHub's node ID.
	ID string
	// Repo is owner/name.
	Repo   string
	Number int
	PR     bool
	State  string
	Draft  bool
	Title  string
	Author string
	// AuthorAvatarURL is the author's picture when the author is a bot,
	// which its login does not find; empty for a user.
	AuthorAvatarURL string
	Labels          []Label
	Assignees       []string
	Comments        int
	CreatedAt       time.Time
	// UpdatedAt is GitHub's, which moves with most changes but not with
	// checks, reactions or resolved threads.
	UpdatedAt time.Time
}

// Notification is a GitHub notification: a thread of the user's inbox.
type Notification struct {
	// ID is the thread's.
	ID     string
	Reason string
	Unread bool
	// UpdatedAt is when the thread last had something new.
	UpdatedAt time.Time
	// Repo is owner/name.
	Repo string
	// Kind is the subject's: Issue, PullRequest, Release, Discussion,
	// CheckSuite, Commit and others.
	Kind string
	// Number is the issue's or pull request's; 0 for other subjects.
	Number int
	Title  string
	// State is the issue's or pull request's (OPEN, CLOSED, MERGED), when
	// read; empty for other subjects.
	State string
	// StateAt is the UpdatedAt the State was read for.
	StateAt time.Time
}

// Inbox is the user's notifications, newest first, as read from GitHub.
type Inbox struct {
	Notifications []Notification
	// ETag is GitHub's for the first page, sent back to be told 304 when
	// nothing changed.
	ETag string
	// More is set when GitHub has more than Notifications holds.
	More bool
}

// Label is a label on an item. Color is six hex digits, without #.
type Label struct {
	Name  string
	Color string
}

// PRStatus is what changes on a pull request without its UpdatedAt
// moving: read for the rows on screen only.
type PRStatus struct {
	ID string
	// Checks is the state of the head commit's checks: SUCCESS, FAILURE,
	// PENDING, ERROR, EXPECTED, or empty when it has none.
	Checks string
	// Review is GitHub's review decision: APPROVED, CHANGES_REQUESTED,
	// REVIEW_REQUIRED, or empty.
	Review string
	// Mergeable is MERGEABLE, CONFLICTING or UNKNOWN.
	Mergeable string
	HeadOID   string
	// Additions and Deletions are the lines the pull request changes.
	Additions, Deletions int
}

// Repo is a repository the user can read.
type Repo struct {
	ID string
	// Name is owner/name.
	Name        string
	Description string
	Private     bool
	Archived    bool
	Fork        bool
	// PushedAt is when it was last pushed to; zero for an empty one.
	PushedAt time.Time
}

// Owner is the owner part of an owner/name.
func Owner(repo string) string {
	o, _, _ := strings.Cut(repo, "/")
	return o
}

// Ref is an issue or pull request another one points to.
type Ref struct {
	// ID is GitHub's node ID.
	ID     string
	Repo   string
	Number int
	PR     bool
	Title  string
	// State is OPEN, CLOSED or MERGED.
	State string
	Draft bool
}

// Issue is an issue as its page shows it.
// Following is who follows an issue or a pull request and what it links to:
// whether the viewer gets its notifications, who took part in it, and, for
// an issue, the pull requests that close it, or for a pull request, the
// issues it closes.
type Following struct {
	// Subscription is SUBSCRIBED, UNSUBSCRIBED or IGNORED.
	Subscription string
	CanSubscribe bool
	// NoScope is true when the token may not change subscriptions.
	NoScope bool
	// Participants are some of those who took part; ParticipantCount
	// counts them all.
	Participants     []string
	ParticipantCount int
	Linked           []Ref
}

type Issue struct {
	Item
	Following
	// StateReason is COMPLETED, NOT_PLANNED, DUPLICATE or REOPENED; empty
	// when GitHub gives none.
	StateReason string
	// BodyHTML is the body as GitHub drew it, not yet made safe to show.
	BodyHTML  string
	Milestone string
	// Type is the issue type, with its color name; empty when none.
	Type, TypeColor string
	Parent          *Ref
	SubIssues       []Ref
	// SubTotal and SubDone count every sub-issue, also those not in
	// SubIssues.
	SubTotal, SubDone int
	// Projects are the Projects the issue is in; nil when the token may
	// not read them.
	Projects []ProjectItem
	// ProjectsUnread is true when the token may not read Projects.
	ProjectsUnread bool
	// ProjectsReadOnly is true when the token may read Projects but not
	// change them.
	ProjectsReadOnly bool
	Timeline         Timeline
	Reactions        []Reaction
	Can              Can
}

// Can says what the viewer may change of an issue.
type Can struct {
	Update, Label, Assign, Milestone, Type, Close, Reopen, React bool
}

// Reaction is how many reacted to an issue or comment with Content
// (THUMBS_UP, HEART, ...), and whether the viewer is one of them.
type Reaction struct {
	Content string
	Count   int
	Mine    bool
}

// ProjectItem is an issue's place in a Project.
type ProjectItem struct {
	// ItemID is the issue's item in the Project, ProjectID the Project's.
	ItemID, ProjectID string
	Project           string
	Number            int
	URL               string
	Fields            []FieldValue
}

// FieldValue is the value of a Project's field. Color is set for a single
// select's option.
type FieldValue struct {
	Field, Value, Color string
	// FieldID is the field's ID; OptionID a single select's option's.
	FieldID, OptionID string
}

// Timeline is a page of what happened to an issue, oldest first.
type Timeline struct {
	Events []Event
	// Total counts every event shown, also those not read yet.
	Total int
	// Before is the cursor of the events before these; empty when these
	// are the first.
	Before string
}

// Event is one thing that happened to an issue. Kind is GitHub's type name
// (IssueComment, LabeledEvent, ...); which other fields are set depends on
// it.
type Event struct {
	ID    string
	Kind  string
	Actor string
	// ActorAvatarURL is the actor's picture when the actor is a bot, which
	// its login does not find; empty for a user.
	ActorAvatarURL string
	At             time.Time
	// BodyHTML is a comment's body as GitHub drew it, not yet made safe.
	BodyHTML string
	Edited   bool
	// Association is a comment's author's to the repository: OWNER,
	// MEMBER, CONTRIBUTOR, NONE, ...
	Association string
	Label       *Label
	// Subject is who was assigned, the milestone, the issue type, the lock
	// reason or the repository transferred from.
	Subject string
	// From and To are a renamed title, or a changed issue type.
	From, To string
	// Ref is the issue or pull request that referred to this one, closed
	// it, or was added as its parent or sub-issue.
	Ref *Ref
	// Commit is a referring or closing commit's short ID and headline, and
	// CommitURL its page on GitHub, which may be in another repository.
	Commit, CommitTitle string
	CommitURL           string
	// WillClose is set when the referring pull request closes this one.
	WillClose bool
	// Reason is a close's reason.
	Reason string
	// Reactions, CanEdit and CanDelete are a comment's.
	Reactions          []Reaction
	CanEdit, CanDelete bool
	// State is a review's: APPROVED, CHANGES_REQUESTED, COMMENTED or
	// DISMISSED. Threads counts its comments on lines.
	State   string
	Threads int
}

// Pull is a pull request as its page shows it.
type Pull struct {
	Item
	Following
	BodyHTML  string
	Milestone string
	// BaseRef and HeadRef are the branches; HeadRepo is the head's
	// repository, another one's for a pull request from a fork.
	BaseRef, HeadRef, HeadRepo string
	// HeadOID is the commit the pull request's head was at when read.
	HeadOID string
	// DiffBase is the commit the diff compares HeadOID with: the base
	// branch's, or for one merged by a merge commit, that commit's first
	// parent.
	DiffBase       string
	Merged         bool
	MergedAt       time.Time
	MergedBy       string
	Mergeable      string
	MergeState     string
	ReviewDecision string
	Additions      int
	Deletions      int
	ChangedFiles   int
	Commits        int
	Checks         Checks
	Reviewers      []Reviewer
	Timeline       Timeline
	Reactions      []Reaction
	// Mine is true for the viewer's own pull request.
	Mine bool
	// MergeMethods are the ways the repository lets it be merged (MERGE,
	// SQUASH, REBASE), and DefaultMethod the viewer's last.
	MergeMethods  []string
	DefaultMethod string
	// AutoMergeAllowed is the repository's; AutoMerge is set while it is
	// asked to merge when it may.
	AutoMergeAllowed bool
	AutoMerge        *AutoMerge
	// ViewerReview is the state of the viewer's latest review, if any.
	ViewerReview string
	Can          PullCan
}

// AutoMerge is a pull request's request to merge when it may: how, and by
// whom.
type AutoMerge struct {
	Method, By string
}

// PullCan says what the viewer may change of a pull request. Merge is
// true when it may push to the repository: GitHub may still refuse, by
// its rules for the branch.
type PullCan struct {
	Update, Label, Assign, Close, Reopen, React, Merge, EnableAutoMerge, DisableAutoMerge bool
}

// Checks are the checks of a pull request's head commit. State is their
// rollup: SUCCESS, FAILURE, PENDING, ERROR, EXPECTED, or empty for none.
type Checks struct {
	State string
	// Total counts every check, also those not in Runs.
	Total int
	Runs  []Check
}

// Check is a check run or a commit status. Status is QUEUED, IN_PROGRESS,
// COMPLETED, ...; Conclusion SUCCESS, FAILURE, SKIPPED, ... A commit
// status has only Conclusion, its state.
type Check struct {
	Name, Workflow, Status, Conclusion, URL, Description string
	Required                                             bool
}

// Reviewer is someone asked for a review or who gave one. State is the
// latest review's (APPROVED, CHANGES_REQUESTED, COMMENTED, DISMISSED), or
// REQUESTED when one is asked for.
type Reviewer struct {
	Login string
	Team  bool
	State string
	// AvatarURL is a team's picture, or a bot's; a person's is found by
	// the login
	AvatarURL string
}

// Thread is a conversation on lines of a pull request's diff. Line is the
// line on Side (LEFT, the base; RIGHT, the head) of the diff it was put
// on, StartLine the first of a range; both are 0 when it is outdated.
type Thread struct {
	ID   string
	Path string
	// Side and StartSide are LEFT or RIGHT: the old lines or the new.
	Side, StartSide    string
	Line, StartLine    int
	OriginalLine       int
	Outdated, Resolved bool
	ResolvedBy         string
	// DiffHunk is the diff the first comment was made on, up to its line.
	DiffHunk string
	// Review is the ID of the review the first comment was given in.
	Review   string
	Comments []Event
	// Total counts every comment, also those not in Comments.
	Total int
	// CanReply, CanResolve and CanUnresolve are the viewer's.
	CanReply, CanResolve, CanUnresolve bool
}

// ReviewThreads are the review threads of a pull request, and the
// viewer's pending review, whose comments are in them too.
type ReviewThreads struct {
	Threads []Thread
	// Total counts every thread, also those not in Threads.
	Total   int
	Pending *PendingReview
}

// PendingReview is a review the viewer has begun and not sent: only the
// viewer sees it. Commit is the commit it is of.
type PendingReview struct {
	ID, Commit string
	Comments   int
}

// Diff is the change of a pull request at a head commit, file by file.
type Diff struct {
	Head  string
	Base  string
	Files []DiffFile
}

// DiffFile is one file of a Diff. Status is added, removed, modified,
// renamed or copied; OldPath is set for the last two.
type DiffFile struct {
	Path, OldPath string
	Status        string
	Binary        bool
	Additions     int
	Deletions     int
	// Lines counts the lines of its hunks, to tell a large file before it
	// is read.
	Lines int
	Hunks []Hunk `json:",omitempty"`
}

// Hunk is a part of a file's diff.
type Hunk struct {
	OldStart, OldLines, NewStart, NewLines int
	// Section is the text after the @@ line's ranges: often the function.
	Section string
	Lines   []DiffLine
}

// DiffLine is a line of a hunk. Kind is ' ', '+', '-', or '\\' for a note
// such as "No newline at end of file". Old and New are its line numbers
// in the base and the head; 0 on the side it is not in.
type DiffLine struct {
	Kind     byte
	Old, New int
	Text     string
}

// Write is a change to an issue the user asked for. Op says which; the
// fields it reads are named beside each Op.
type Write struct {
	Op string
	// ID is the issue's node ID; Repo the repository, for OpCreate.
	ID, Repo string
	// Title and Body are the issue's, or a comment's body.
	Title, Body string
	// Add and Remove are label or assignee IDs.
	Add, Remove []string
	// Target is the milestone, issue type, parent, sub-issue, comment,
	// Project or reacted-to subject's ID; empty to clear a milestone or
	// type.
	Target string
	// After and Before place a sub-issue next to another.
	After, Before string
	// Reason is a close's (COMPLETED, NOT_PLANNED, DUPLICATE), Duplicate
	// the issue it duplicates.
	Reason, Duplicate string
	// Item, Field and Option set a Project's single select field; an empty
	// Option clears it.
	Item, Field, Option string
	// Content is a reaction's; Remove takes it back.
	Content string
	Undo    bool
	// Labels, Assignees, Milestone, Type and Parent are a new issue's.
	Labels, Assignees       []string
	Milestone, Type, Parent string
	// Head is the head commit of a pull request as the viewer saw it: a
	// review or merge is made only while the pull request is still there.
	Head string
	// Method is a merge's (MERGE, SQUASH, REBASE), Event a review's
	// (APPROVE, REQUEST_CHANGES, COMMENT).
	Method, Event string
	// Review is the viewer's pending review, to add to or to send.
	Review string
	// Path, Line, Side, StartLine and StartSide place a comment on lines
	// of a diff; StartLine is 0 for one line.
	Path            string
	Line, StartLine int
	Side, StartSide string
}

// Option is one of what a field of an issue may be set to: a label, an
// assignee, a milestone, an issue type, a Project, or an option of a
// Project's single select field (Field and FieldID set).
type Option struct {
	ID, Name, Color, Description string
	Field, FieldID               string
}

// The changes a Write makes.
const (
	OpCreate        = "create"        // Repo, Title, Body, Labels, Assignees, Milestone, Type, Parent
	OpTitle         = "title"         // Title
	OpBody          = "body"          // Body
	OpComment       = "comment"       // Body
	OpEditComment   = "editComment"   // Target, Body
	OpDeleteComment = "deleteComment" // Target
	OpLabels        = "labels"        // Add, Remove
	OpAssignees     = "assignees"     // Add, Remove
	OpMilestone     = "milestone"     // Target
	OpType          = "type"          // Target
	OpClose         = "close"         // Reason, Duplicate, and Body to comment first
	OpReopen        = "reopen"        // Body to comment first
	OpParent        = "parent"        // Target, the new parent; empty with Remove[0] the old to take it away
	OpAddSub        = "addSub"        // Target
	OpRemoveSub     = "removeSub"     // Target
	OpMoveSub       = "moveSub"       // Target, After or Before
	OpAddProject    = "addProject"    // Target
	OpSetField      = "setField"      // Target (the Project), Item, Field, Option
	OpReact         = "react"         // Target, Content, Undo
	OpSubscribe     = "subscribe"     // Undo to unsubscribe

	// Only of a pull request.
	OpReviewers   = "reviewers"   // Add, Remove: logins, or org/team for a team
	OpReady       = "ready"       // ready for review
	OpDraft       = "draft"       // back to a draft
	OpMerge       = "merge"       // Head, Method
	OpAutoMerge   = "autoMerge"   // Head, Method
	OpNoAutoMerge = "noAutoMerge" // turns auto-merge off
	OpReview      = "review"      // Head, Event, Body; Review to send the pending one
	OpThread      = "thread"      // Head, Path, Line, Side, StartLine, StartSide, Body; Review, or none to begin one
	OpReply       = "reply"       // Target (the thread), Body
	OpResolve     = "resolve"     // Target (the thread)
	OpUnresolve   = "unresolve"   // Target (the thread)
	OpDiscard     = "discard"     // Target (the pending review)
)

// Commit is one commit of a pull request: its first line, who wrote it,
// when, and the state of its checks (SUCCESS, FAILURE, PENDING, ...; empty
// when it has none).
type Commit struct {
	OID, Headline string
	Author        string
	At            time.Time
	URL           string
	Checks        string
}

// Commits are the last commits of a pull request, oldest first, and how
// many it has.
type Commits struct {
	Commits []Commit
	Total   int
}
