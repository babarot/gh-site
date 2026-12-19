package server

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeLocal is state.db in memory.
type fakeLocal struct {
	mu     sync.Mutex
	favs   []string
	recent []string
}

func (l *fakeLocal) Favorites() ([]string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string{}, l.favs...), nil
}

func (l *fakeLocal) AddFavorite(r string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !slices.Contains(l.favs, r) {
		l.favs = append(l.favs, r)
	}
	return nil
}

func (l *fakeLocal) RemoveFavorite(r string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.favs = slices.DeleteFunc(l.favs, func(x string) bool { return x == r })
	return nil
}

func (l *fakeLocal) OrderFavorites(order []string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.favs = order
	return nil
}

func (l *fakeLocal) Opened(_, key string, _ time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.recent = append([]string{key}, l.recent...)
	return nil
}

func (l *fakeLocal) Recent(string, int) ([]string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string{}, l.recent...), nil
}

const origin = "http://localhost:7744"

func newRepoServer() (*Server, *fakeLocal) {
	s := newServer(nil)
	l := &fakeLocal{}
	s.Backend, s.Local, s.HomeItems = fakeBackend{}, l, 3
	return s, l
}

func TestFavorites(t *testing.T) {
	s, l := newRepoServer()
	post := func(method, target, body string) (int, []string) {
		w := s.do(t, req{method: method, target: target, body: body, origin: origin, cookie: testToken})
		var f Favorites
		_ = json.Unmarshal(w.Body.Bytes(), &f)
		return w.Code, f.Favorites
	}
	for _, r := range []string{"octo-org/tool", "octocat/hello", "octo-org/web"} {
		if code, _ := post(http.MethodPost, "/api/favorites", `{"repo":"`+r+`"}`); code != 200 {
			t.Fatalf("add %s: %d", r, code)
		}
	}
	if code, got := post(http.MethodPut, "/api/favorites", `{"order":["octo-org/web","octo-org/tool","octocat/hello"]}`); code != 200 || got[0] != "octo-org/web" {
		t.Errorf("order: %d %v", code, got)
	}
	if code, got := post(http.MethodDelete, "/api/favorites?repo=octo-org/tool", ""); code != 200 || slices.Contains(got, "octo-org/tool") {
		t.Errorf("remove: %d %v", code, got)
	}
	for _, bad := range []struct{ method, target, body string }{
		{http.MethodPost, "/api/favorites", `{"repo":"no-slash"}`},
		{http.MethodPost, "/api/favorites", `{"repo":"a/b","x":1}`},
		{http.MethodPut, "/api/favorites", `{"order":["../etc"]}`},
		{http.MethodDelete, "/api/favorites?repo=a", ""},
	} {
		if code, _ := post(bad.method, bad.target, bad.body); code != http.StatusBadRequest {
			t.Errorf("%v: %d", bad, code)
		}
	}
	// from another site, nothing changes
	w := s.do(t, req{method: http.MethodPost, target: "/api/favorites", body: `{"repo":"evil/repo"}`, origin: "https://evil.example", cookie: testToken})
	if w.Code != http.StatusForbidden || slices.Contains(l.favs, "evil/repo") {
		t.Errorf("another origin: %d %v", w.Code, l.favs)
	}
}

func TestHome(t *testing.T) {
	s, l := newRepoServer()
	l.favs = []string{"octo-org/tool", "octo-org/gone"}
	w := s.do(t, req{target: "/api/home", cookie: testToken})
	var h Home
	if err := json.Unmarshal(w.Body.Bytes(), &h); err != nil || w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if len(h.Cards) != 2 || h.Items != 3 || len(h.Cards[0].Items) != 3 || h.Cards[1].Found || h.Cards[0].FetchedAt != "2030-01-03T00:00:00Z" {
		t.Errorf("home %+v", h)
	}
}

func TestRepos(t *testing.T) {
	s, l := newRepoServer()
	l.favs = []string{"octo-org/tool"}
	if w := s.do(t, req{method: http.MethodPost, target: "/api/opened", body: `{"repo":"octocat/hello"}`, origin: origin, cookie: testToken}); w.Code != http.StatusNoContent {
		t.Fatalf("opened: %d", w.Code)
	}
	w := s.do(t, req{target: "/api/repos?q=tool", cookie: testToken})
	var r Repos
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	names := func(rs []Repo) string {
		var out []string
		for _, x := range rs {
			out = append(out, x.Name)
		}
		return strings.Join(out, " ")
	}
	// each one once, in its first group
	if names(r.Favorites) != "octo-org/tool" || names(r.Recent) != "octocat/hello" || names(r.Active) != "octo-org/web" || names(r.Matches) != "octo-org/tool" {
		t.Errorf("repos %+v", r)
	}
	if !r.Favorites[0].Private || r.Favorites[0].PushedAt != "2030-01-01T00:00:00Z" || r.Held != 3 || !r.Reading || r.Total != 250 {
		t.Errorf("repos %+v", r)
	}
}
