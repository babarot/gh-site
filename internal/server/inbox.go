package server

import (
	"context"
	"net/http"
	"regexp"
	"time"

	"github.com/babarot/gh-site/internal/inbox"
)

// InboxBackend is what the inbox is read and marked with.
type InboxBackend interface {
	Get() (inbox.View, error)
	Read(ctx context.Context, ids []string) error
	Done(ctx context.Context, ids []string) error
	ReadAll(ctx context.Context) error
	ReadItem(ctx context.Context, repo string, number int) (int, error)
}

// threadID is a notification thread's ID: a number.
var threadID = regexp.MustCompile(`^[0-9]{1,20}$`)

// maxMarks is the most threads one POST /api/inbox marks.
const maxMarks = 100

// inboxView is GET /api/inbox.
func (s *Server) inboxView(w http.ResponseWriter, _ *http.Request) {
	s.answerInbox(w)
}

func (s *Server) answerInbox(w http.ResponseWriter) {
	v, err := s.Inbox.Get()
	if err != nil {
		fail(w, http.StatusInternalServerError, Error{Error: err.Error()})
		return
	}
	out := Inbox{Notifications: []Notification{}, More: v.More, ReadOnOpen: s.ReadOnOpen}
	if !v.FetchedAt.IsZero() {
		out.FetchedAt = v.FetchedAt.UTC().Format(time.RFC3339)
	}
	for _, n := range v.Notifications {
		o := Notification{ID: n.ID, Reason: n.Reason, Unread: n.Unread, UpdatedAt: n.UpdatedAt.UTC().Format(time.RFC3339),
			Repo: n.Repo, Kind: n.Kind, Number: n.Number, Title: n.Title, State: n.State}
		if n.Number == 0 {
			o.URL = s.subjectURL(n.Repo, n.Kind)
		}
		out.Notifications = append(out.Notifications, o)
	}
	writeJSON(w, out)
}

// subjectURL is where on GitHub a notification of a subject gh-site does not
// show is looked at: the repository's page of that kind.
func (s *Server) subjectURL(repo, kind string) string {
	if !repoName.MatchString(repo) {
		return ""
	}
	u := "https://" + s.GitHubHost + "/" + repo
	switch kind {
	case "Release":
		return u + "/releases"
	case "Discussion":
		return u + "/discussions"
	case "CheckSuite", "WorkflowRun":
		return u + "/actions"
	case "Commit":
		return u + "/commits"
	}
	return u
}

// markInbox is POST /api/inbox.
func (s *Server) markInbox(w http.ResponseWriter, r *http.Request) {
	var in InboxMark
	if !readJSON(w, r, &in) {
		return
	}
	var err error
	switch in.Op {
	case "read", "done":
		if len(in.IDs) == 0 || len(in.IDs) > maxMarks {
			fail(w, http.StatusBadRequest, Error{Error: "ids are 1 to 100 threads"})
			return
		}
		for _, id := range in.IDs {
			if !threadID.MatchString(id) {
				fail(w, http.StatusBadRequest, Error{Error: "an id is a thread's number"})
				return
			}
		}
		if in.Op == "read" {
			err = s.Inbox.Read(asked(r), in.IDs)
		} else {
			err = s.Inbox.Done(asked(r), in.IDs)
		}
	case "readAll":
		err = s.Inbox.ReadAll(asked(r))
	case "readItem":
		if !repoName.MatchString(in.Repo) || in.Number < 1 {
			fail(w, http.StatusBadRequest, Error{Error: "repo is owner/name and number a number from 1"})
			return
		}
		_, err = s.Inbox.ReadItem(asked(r), in.Repo, in.Number)
	default:
		fail(w, http.StatusBadRequest, Error{Error: "op is read, done, readAll or readItem"})
		return
	}
	if err != nil {
		fail(w, writeStatus(err), Error{Error: err.Error()})
		return
	}
	s.answerInbox(w)
}
