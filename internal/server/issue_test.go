package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/babarot/gh-site/internal/github"
)

func TestIssue(t *testing.T) {
	s, _ := newRepoServer()
	s.GitHubHost = "github.com"
	w := s.do(t, req{target: "/api/issue?repo=octo-org/tool&number=12", cookie: testToken})
	var is Issue
	if err := json.Unmarshal(w.Body.Bytes(), &is); err != nil || w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if strings.Contains(is.BodyHTML, "<script") || !strings.Contains(is.BodyHTML, `href="/github.com/octo-org/tool/issues/3"`) ||
		!strings.Contains(is.BodyHTML, `src="/proxy?u=https%3A%2F%2Fgithub.com%2Fuser-attachments%2Fassets%2F5f3e"`) {
		t.Errorf("body %s", is.BodyHTML)
	}
	if c := is.Timeline.Events[0].BodyHTML; strings.Contains(c, "onclick") || !strings.Contains(c, "Same") {
		t.Errorf("comment %s", c)
	}
	if is.Parent == nil || is.Parent.Number != 3 || len(is.SubIssues) != 1 || is.SubDone != 1 || len(is.Projects) != 1 ||
		is.Projects[0].Fields[0].Value != "Todo" || is.Timeline.Before == "" || !is.Refreshing || is.Timeline.Events[1].Label.Name != "bug" {
		t.Errorf("issue %+v", is)
	}
	if w := s.do(t, req{target: "/api/issue?repo=octo-org/tool&number=14", cookie: testToken}); !strings.Contains(w.Body.String(), `"pr":true`) {
		t.Errorf("pull request %s", w.Body.String())
	}
	for target, code := range map[string]int{
		"/api/issue?repo=octo-org/tool&number=404":  http.StatusNotFound,
		"/api/issue?repo=octo-org&number=1":         http.StatusBadRequest,
		"/api/issue?repo=octo-org/tool&number=x":    http.StatusBadRequest,
		"/api/timeline?repo=octo-org/tool&number=1": http.StatusBadRequest,
	} {
		if w := s.do(t, req{target: target, cookie: testToken}); w.Code != code {
			t.Errorf("%s: %d", target, w.Code)
		}
	}
	w = s.do(t, req{target: "/api/timeline?repo=octo-org/tool&number=12&before=Y3Vyc29y", cookie: testToken})
	var tl Timeline
	if err := json.Unmarshal(w.Body.Bytes(), &tl); err != nil || len(tl.Events) != 1 || tl.Events[0].BodyHTML != "<b>first</b>" {
		t.Errorf("older %s", w.Body.String())
	}
}

func TestProxy(t *testing.T) {
	s, _ := newRepoServer()
	u := "/proxy?u=https%3A%2F%2Fgithub.com%2Fuser-attachments%2Fassets%2F5f3e"
	// the session is needed, as for the API
	if w := s.do(t, req{target: u}); w.Code != http.StatusUnauthorized {
		t.Errorf("without the session: %d", w.Code)
	}
	w := s.do(t, req{target: u, cookie: testToken})
	h := w.Header()
	if w.Code != 200 || h.Get("Content-Type") != "image/png" || !strings.HasPrefix(h.Get("Content-Security-Policy"), "sandbox;") ||
		h.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("%d %v", w.Code, h)
	}
	for q, code := range map[string]int{
		"https%3A%2F%2Fexample.com%2Fx.png":                           http.StatusForbidden,
		"https%3A%2F%2Fgithub.com%2Fuser-attachments%2Fassets%2Fgone": http.StatusNotFound,
	} {
		if w := s.do(t, req{target: "/proxy?u=" + q, cookie: testToken}); w.Code != code {
			t.Errorf("%s: %d", q, w.Code)
		}
	}
}

func TestFileCache(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	c := (&Server{}).files()
	c.max, c.now = 9, func() time.Time { return now }
	f := func(n int) github.File { return github.File{Body: make([]byte, n), Type: "image/png"} }
	c.put("a", f(2))
	c.put("b", f(2))
	c.put("big", f(3)) // over a quarter of the cache: not kept
	if _, ok := c.get("big"); ok {
		t.Error("kept one too big")
	}
	c.get("a")
	c.put("c", f(2))
	c.put("d", f(2))
	c.put("e", f(2)) // past 9 bytes: b, used last longest ago, goes
	if _, ok := c.get("b"); ok || c.size != 8 {
		t.Errorf("b kept, size %d", c.size)
	}
	if _, ok := c.get("a"); !ok {
		t.Error("a went")
	}
	now = now.Add(time.Hour)
	if _, ok := c.get("a"); ok || c.size != 6 {
		t.Errorf("kept past its time, size %d", c.size)
	}
}
