package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestViews(t *testing.T) {
	s := newServer(nil)
	s.Views = []View{{ID: "review-requested", Section: "pulls", Name: "Review requests", Query: "is:open is:pr review-requested:@me", Limit: 100}}
	var v Views
	w := s.do(t, req{target: "/api/views", cookie: testToken})
	if err := json.NewDecoder(w.Body).Decode(&v); err != nil || len(v.Views) != 1 || v.Views[0].ID != "review-requested" {
		t.Errorf("views %+v, %v", v, err)
	}
}

func TestCounts(t *testing.T) {
	s := newServer(nil)
	s.Backend = fakeBackend{}
	s.Views = []View{
		{ID: "review-requested", Query: "is:open is:pr review-requested:@me"},
		{ID: "tool", Query: "is:open repo:octo-org/tool"},
	}
	w := s.do(t, req{target: "/api/counts?scope=me", cookie: testToken})
	var c Counts
	// the fake counts the letters of the query it is asked
	if err := json.Unmarshal(w.Body.Bytes(), &c); err != nil || w.Code != 200 ||
		c.Counts["review-requested"] != len("is:open is:pr review-requested:@me user:octocat") || c.Counts["tool"] != len("is:open repo:octo-org/tool") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	// a list's Open and Closed, as asked
	w = s.do(t, req{target: "/api/counts?scope=org:octo-org&q=is:open+is:pr&q=is:closed+is:pr", cookie: testToken})
	c = Counts{}
	if err := json.Unmarshal(w.Body.Bytes(), &c); err != nil || w.Code != 200 || c.Queries["is:open is:pr"] != len("is:open is:pr org:octo-org") || c.Queries["is:closed is:pr"] != len("is:closed is:pr org:octo-org") {
		t.Errorf("queries: %d %s", w.Code, w.Body)
	}
	if w := s.do(t, req{target: "/api/counts?q=a&q=b&q=c&q=d&q=e", cookie: testToken}); w.Code != http.StatusBadRequest {
		t.Errorf("too many queries: %d", w.Code)
	}
	if w := s.do(t, req{target: "/api/counts?scope=everyone", cookie: testToken}); w.Code != http.StatusBadRequest {
		t.Errorf("a scope not known: %d", w.Code)
	}
}

func TestSearch(t *testing.T) {
	s := newServer(nil)
	var lists []string
	s.Backend = fakeBackend{lists: &lists}
	search := func(params url.Values) (int, SearchResult, string) {
		w := s.do(t, req{target: "/api/search?" + params.Encode(), cookie: testToken})
		var r SearchResult
		_ = json.Unmarshal(w.Body.Bytes(), &r)
		return w.Code, r, w.Body.String()
	}
	code, r, body := search(url.Values{"q": {"is:open is:pr"}, "scope": {"me"}, "limit": {"30"}, "page": {"2"}})
	if code != 200 || r.Query != "is:open is:pr user:octocat" || !r.Scoped || len(r.Rows) != 1 || r.FetchedAt != "2030-01-03T00:00:00Z" {
		t.Fatalf("%d %s", code, body)
	}
	if it := r.Rows[0].Item; it.Number != 7 || !it.PR || it.Labels[0].Color != "d73a4a" || it.Assignees == nil || it.UpdatedAt != "2030-01-02T00:00:00Z" {
		t.Errorf("item %+v", it)
	}
	_, r, _ = search(url.Values{"q": {"is:open repo:octo-org/tool"}, "scope": {"org:octo-org"}})
	if r.Scoped || r.Query != "is:open repo:octo-org/tool" {
		t.Errorf("a query with its own repository: %+v", r)
	}
	if want := []string{"is:open is:pr user:octocat|30|2|visible", "is:open repo:octo-org/tool|100|1|visible"}; !slices.Equal(lists, want) {
		t.Errorf("asked for %q, want %q", lists, want)
	}
	for _, bad := range []url.Values{
		{"q": {" "}},
		{"q": {"is:pr"}, "scope": {"everyone"}},
		{"q": {"is:pr"}, "limit": {"5000"}},
		{"q": {"is:pr"}, "page": {"0"}},
	} {
		if code, _, body := search(bad); code != http.StatusBadRequest {
			t.Errorf("%v: %d %s", bad, code, body)
		}
	}
}

func TestStatuses(t *testing.T) {
	s := newServer(nil)
	s.Backend = fakeBackend{}
	w := s.do(t, req{target: "/api/statuses?ids=PR_1,PR_2,", cookie: testToken})
	var st Statuses
	if err := json.NewDecoder(w.Body).Decode(&st); err != nil || len(st.Statuses) != 2 || st.Statuses["PR_2"].Checks != "FAILURE" {
		t.Errorf("%d %+v %v", w.Code, st, err)
	}
	many := strings.TrimSuffix(strings.Repeat("PR_x,", maxStatuses+1), ",")
	if w := s.do(t, req{target: "/api/statuses?ids=" + many, cookie: testToken}); w.Code != http.StatusBadRequest {
		t.Errorf("too many: %d", w.Code)
	}
}

func TestCommits(t *testing.T) {
	s := newServer(nil)
	s.Backend = fakeBackend{}
	head := strings.Repeat("a", 40)
	w := s.do(t, req{target: "/api/commits?repo=octo-org/tool&number=7&head=" + head, cookie: testToken})
	var c Commits
	if err := json.Unmarshal(w.Body.Bytes(), &c); err != nil || w.Code != 200 || c.Total != 3 || len(c.Commits) != 1 ||
		c.Commits[0].OID != head || c.Commits[0].Checks != "SUCCESS" {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	if w := s.do(t, req{target: "/api/commits?repo=octo-org/tool&number=7&head=main", cookie: testToken}); w.Code != http.StatusBadRequest {
		t.Errorf("a head not a commit: %d", w.Code)
	}
}

func TestViewed(t *testing.T) {
	s := newServer(nil)
	s.Backend = fakeBackend{}
	w := s.do(t, req{target: "/api/viewed?repo=octo-org/tool&number=7", cookie: testToken})
	var v Viewed
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || w.Code != 200 || len(v.Paths) != 1 || v.Paths[0] != "main.go" {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	for body, code := range map[string]int{
		`{"repo":"octo-org/tool","number":7,"id":"PR_1","path":"main.go","viewed":true}`:    http.StatusNoContent,
		`{"repo":"octo-org/tool","number":7,"id":"PR_1","path":"refused.go","viewed":true}`: http.StatusBadGateway,
		`{"repo":"octo-org/tool","number":7,"id":"PR_1","path":""}`:                         http.StatusBadRequest,
		`{"repo":"octo-org/tool","number":7,"id":"a b","path":"main.go"}`:                   http.StatusBadRequest,
	} {
		if w := s.do(t, req{method: http.MethodPost, target: "/api/viewed", body: body, origin: origin, cookie: testToken}); w.Code != code {
			t.Errorf("%s: %d, want %d", body, w.Code, code)
		}
	}
}
