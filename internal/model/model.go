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
