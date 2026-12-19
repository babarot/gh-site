package server

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/babarot/gh-site/internal/bulk"
)

// BulkRunner runs bulk jobs.
type BulkRunner interface {
	Plan(ctx context.Context, op string, items []bulk.Item, args bulk.Args) ([]bulk.Item, error)
	Start(op string, items []bulk.Item, args bulk.Args) (bulk.Job, error)
	Job(id string) (bulk.Job, error)
	Cancel(id string) (bulk.Job, error)
	Jobs() []bulk.Job
	See()
}

// jobID is a bulk job's ID.
var jobID = regexp.MustCompile(`^[0-9a-z-]{1,40}$`)

// maxBulk is the most bytes of a bulk request: a hundred items and a
// comment.
const maxBulk = 256 << 10

// steps are the names a planned step may have.
var steps = []string{bulk.StepApprove, bulk.StepWait, bulk.StepMerge}

// readBulk reads and checks a bulk request.
func readBulk(w http.ResponseWriter, r *http.Request) (string, []bulk.Item, bulk.Args, bool) {
	var in BulkRequest
	if !readJSONUpTo(w, r, &in, maxBulk) {
		return "", nil, bulk.Args{}, false
	}
	bad := func(why string) (string, []bulk.Item, bulk.Args, bool) {
		fail(w, http.StatusBadRequest, Error{Error: why})
		return "", nil, bulk.Args{}, false
	}
	if !slices.Contains(bulk.Ops, in.Op) {
		return bad("no such op: " + in.Op)
	}
	if len(in.Items) == 0 || len(in.Items) > bulk.MaxItems {
		return bad("a job takes 1 to 100 items")
	}
	if (in.Project != "" && !nodeID.MatchString(in.Project)) || (in.Field != "" && !nodeID.MatchString(in.Field)) ||
		len(in.Option) > 100 || len(in.Label) > 100 {
		return bad("no such Project field or label")
	}
	items := make([]bulk.Item, len(in.Items))
	for i, it := range in.Items {
		switch {
		case it.Thread != "" && !threadID.MatchString(it.Thread):
			return bad("no such notification thread")
		case it.Thread == "" && (!repoName.MatchString(it.Repo) || it.Number < 1 || !nodeID.MatchString(it.ID)):
			return bad("an item is a repository's number and node ID")
		case it.Head != "" && !oid.MatchString(it.Head):
			return bad("a head is a commit")
		case !slices.Contains(methods, it.Method):
			return bad("no such merge method")
		}
		out := bulk.Item{Repo: it.Repo, Number: it.Number, ID: it.ID, PR: it.PR, Head: it.Head, Thread: it.Thread, Method: it.Method}
		for _, s := range it.Steps {
			if !slices.Contains(steps, s.Name) && s.Name != in.Op {
				return bad("no such step: " + s.Name)
			}
			out.Steps = append(out.Steps, bulk.Step{Name: s.Name})
		}
		items[i] = out
	}
	return in.Op, items, bulk.Args{Label: in.Label, Body: in.Body, Project: in.Project, Field: in.Field, Option: in.Option}, true
}

func bulkItems(items []bulk.Item) []BulkItem {
	out := make([]BulkItem, len(items))
	for i, it := range items {
		o := BulkItem{Repo: it.Repo, Number: it.Number, ID: it.ID, PR: it.PR, Head: it.Head, Thread: it.Thread,
			Method: it.Method, Steps: []BulkStep{}, State: it.State, Result: it.Result}
		for _, s := range it.Steps {
			o.Steps = append(o.Steps, BulkStep{Name: s.Name, State: s.State})
		}
		out[i] = o
	}
	return out
}

func bulkJob(j bulk.Job) BulkJob {
	out := BulkJob{ID: j.ID, Op: j.Op, Items: bulkItems(j.Items), State: j.State, StartedAt: j.Started.UTC().Format(time.RFC3339), Seen: j.Seen}
	if !j.Ended.IsZero() {
		out.EndedAt = j.Ended.UTC().Format(time.RFC3339)
	}
	return out
}

// planBulk is POST /api/bulk/plan: what an op would do to each item now,
// for the user to confirm.
func (s *Server) planBulk(w http.ResponseWriter, r *http.Request) {
	op, items, args, ok := readBulk(w, r)
	if !ok {
		return
	}
	planned, err := s.Bulk.Plan(asked(r), op, items, args)
	if err != nil {
		fail(w, writeStatus(err), Error{Error: err.Error()})
		return
	}
	writeJSON(w, BulkPlan{Items: bulkItems(planned)})
}

// startBulk is POST /api/bulk: runs an op on the items as confirmed.
func (s *Server) startBulk(w http.ResponseWriter, r *http.Request) {
	op, items, args, ok := readBulk(w, r)
	if !ok {
		return
	}
	j, err := s.Bulk.Start(op, items, args)
	if err != nil {
		fail(w, http.StatusBadRequest, Error{Error: err.Error()})
		return
	}
	writeJSON(w, bulkJob(j))
}

// bulkJobs is GET /api/bulk: the jobs kept, the newest first, for the
// header's bell.
func (s *Server) bulkJobs(w http.ResponseWriter, r *http.Request) {
	out := BulkJobs{Jobs: []BulkJob{}}
	for _, j := range s.Bulk.Jobs() {
		out.Jobs = append(out.Jobs, bulkJob(j))
	}
	writeJSON(w, out)
}

// seeBulk is POST /api/bulk/seen: the jobs that ended were looked at.
func (s *Server) seeBulk(w http.ResponseWriter, r *http.Request) {
	s.Bulk.See()
	w.WriteHeader(http.StatusNoContent)
}

// bulkJobView is GET /api/bulk/{id}.
func (s *Server) bulkJobView(w http.ResponseWriter, r *http.Request) {
	s.answerJob(w, r, s.Bulk.Job)
}

// cancelBulk is DELETE /api/bulk/{id}: stops what of the job is left.
func (s *Server) cancelBulk(w http.ResponseWriter, r *http.Request) {
	s.answerJob(w, r, s.Bulk.Cancel)
}

func (s *Server) answerJob(w http.ResponseWriter, r *http.Request, f func(string) (bulk.Job, error)) {
	id := r.PathValue("id")
	if !jobID.MatchString(id) {
		fail(w, http.StatusNotFound, Error{Error: bulk.ErrNoJob.Error()})
		return
	}
	j, err := f(id)
	if errors.Is(err, bulk.ErrNoJob) {
		fail(w, http.StatusNotFound, Error{Error: err.Error()})
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, Error{Error: err.Error()})
		return
	}
	writeJSON(w, bulkJob(j))
}
