package server

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/babarot/gh-site/internal/bulk"
)

// fakeBulk plans each pull request with one merge, and keeps the job asked
// for.
type fakeBulk struct {
	started  []bulk.Item
	args     bulk.Args
	canceled string
	seen     bool
}

func (f *fakeBulk) Plan(_ context.Context, op string, items []bulk.Item, _ bulk.Args) ([]bulk.Item, error) {
	for i := range items {
		items[i].Steps, items[i].State, items[i].Method = []bulk.Step{{Name: bulk.StepMerge, State: bulk.Pending}}, bulk.Pending, "SQUASH"
	}
	return items, nil
}

func (f *fakeBulk) Start(op string, items []bulk.Item, args bulk.Args) (bulk.Job, error) {
	f.started, f.args = items, args
	return bulk.Job{ID: "j-1", Op: op, Items: items, State: bulk.Running, Started: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)}, nil
}

func (f *fakeBulk) Job(id string) (bulk.Job, error) {
	if id != "j-1" {
		return bulk.Job{}, bulk.ErrNoJob
	}
	return bulk.Job{ID: id, Op: bulk.OpMerge, State: bulk.Done}, nil
}

func (f *fakeBulk) Jobs() []bulk.Job {
	j, _ := f.Job("j-1")
	return []bulk.Job{j}
}

func (f *fakeBulk) See() { f.seen = true }

func (f *fakeBulk) Cancel(id string) (bulk.Job, error) {
	f.canceled = id
	return f.Job(id)
}

func TestBulk(t *testing.T) {
	s, _ := newRepoServer()
	f := &fakeBulk{}
	s.Bulk = f
	head := "0123456789abcdef0123456789abcdef01234567"
	post := func(target, body string) *jsonAnswer {
		w := s.do(t, req{method: http.MethodPost, target: target, body: body, origin: origin, cookie: testToken})
		return &jsonAnswer{code: w.Code, body: w.Body.Bytes()}
	}
	a := post("/api/bulk/plan", `{"op":"merge","items":[{"repo":"octo-org/tool","number":2,"id":"PR_2","pr":true,"head":"`+head+`","steps":[]}]}`)
	var plan BulkPlan
	if a.code != 200 || json.Unmarshal(a.body, &plan) != nil || len(plan.Items) != 1 || plan.Items[0].Steps[0].Name != "merge" ||
		plan.Items[0].Method != "SQUASH" || plan.Items[0].Head != head {
		t.Fatalf("plan: %d %s", a.code, a.body)
	}
	a = post("/api/bulk", `{"op":"addLabel","label":"bug","items":[{"repo":"octo-org/tool","number":3,"id":"I_3","steps":[{"name":"addLabel","state":""}]}]}`)
	var job BulkJob
	if a.code != 200 || json.Unmarshal(a.body, &job) != nil || job.ID != "j-1" || job.StartedAt != "2030-01-01T00:00:00Z" ||
		f.args.Label != "bug" || f.started[0].ID != "I_3" {
		t.Fatalf("start: %d %s", a.code, a.body)
	}
	for _, body := range []string{
		`{"op":"nuke","items":[{"repo":"octo-org/tool","number":3,"id":"I_3","steps":[]}]}`,
		`{"op":"close","items":[]}`,
		`{"op":"close","items":[{"repo":"x","number":3,"id":"I_3","steps":[]}]}`,
		`{"op":"merge","items":[{"repo":"octo-org/tool","number":2,"id":"PR_2","pr":true,"head":"main","steps":[]}]}`,
		`{"op":"merge","items":[{"repo":"octo-org/tool","number":2,"id":"PR_2","pr":true,"head":"` + head + `","steps":[{"name":"close","state":""}]}]}`,
		`{"op":"read","items":[{"thread":"../1","steps":[]}]}`,
	} {
		if a := post("/api/bulk", body); a.code != http.StatusBadRequest {
			t.Errorf("%s: %d", body, a.code)
		}
	}
	if w := s.do(t, req{method: http.MethodGet, target: "/api/bulk/j-1", cookie: testToken}); w.Code != 200 {
		t.Errorf("get: %d", w.Code)
	}
	if w := s.do(t, req{method: http.MethodGet, target: "/api/bulk/j-2", cookie: testToken}); w.Code != 404 {
		t.Errorf("get of no job: %d", w.Code)
	}
	if w := s.do(t, req{method: http.MethodDelete, target: "/api/bulk/j-1", origin: origin, cookie: testToken}); w.Code != 200 || f.canceled != "j-1" {
		t.Errorf("cancel: %d", w.Code)
	}
	if w := s.do(t, req{method: http.MethodDelete, target: "/api/bulk/j-1", cookie: testToken}); w.Code != http.StatusForbidden {
		t.Errorf("cancel from no origin: %d", w.Code)
	}
	// the bell lists the jobs, and marks those ended as looked at
	w := s.do(t, req{method: http.MethodGet, target: "/api/bulk", cookie: testToken})
	var jobs BulkJobs
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &jobs) != nil || len(jobs.Jobs) != 1 || jobs.Jobs[0].ID != "j-1" || jobs.Jobs[0].Seen {
		t.Errorf("jobs: %d %s", w.Code, w.Body)
	}
	if w := s.do(t, req{method: http.MethodPost, target: "/api/bulk/seen", origin: origin, cookie: testToken}); w.Code != http.StatusNoContent || !f.seen {
		t.Errorf("seen: %d", w.Code)
	}
	if w := s.do(t, req{method: http.MethodGet, target: "/api/bulk"}); w.Code != http.StatusUnauthorized {
		t.Errorf("jobs without the cookie: %d", w.Code)
	}
}

type jsonAnswer struct {
	code int
	body []byte
}
