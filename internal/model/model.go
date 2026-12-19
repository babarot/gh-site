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
	Repo      string
	Number    int
	PR        bool
	State     string
	Draft     bool
	Title     string
	Author    string
	Labels    []Label
	Assignees []string
	Comments  int
	CreatedAt time.Time
	// UpdatedAt is GitHub's, which moves with most changes but not with
	// checks, reactions or resolved threads.
	UpdatedAt time.Time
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
	Repo   string
	Number int
	PR     bool
	Title  string
	// State is OPEN, CLOSED or MERGED.
	State string
	Draft bool
}

// Issue is an issue as its page shows it.
type Issue struct {
	Item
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
	Timeline       Timeline
}

// ProjectItem is an issue's place in a Project.
type ProjectItem struct {
	Project string
	Number  int
	URL     string
	Fields  []FieldValue
}

// FieldValue is the value of a Project's field. Color is set for a single
// select's option.
type FieldValue struct {
	Field, Value, Color string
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
	At    time.Time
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
	// Commit is a referring or closing commit's short ID and headline.
	Commit, CommitTitle string
	// WillClose is set when the referring pull request closes this one.
	WillClose bool
	// Reason is a close's reason.
	Reason string
}
