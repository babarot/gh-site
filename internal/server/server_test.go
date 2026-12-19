package server

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/babarot/gh-site/internal/logging"
)

const testToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func newServer(ui fstest.MapFS) *Server {
	if ui == nil {
		ui = fstest.MapFS{
			"index.html":         {Data: []byte("<!doctype html><title>gh-site</title>")},
			"assets/app-1a2b.js": {Data: []byte("console.log(1)")},
			"favicon.svg":        {Data: []byte("<svg/>")},
		}
	}
	return &Server{Port: 7744, Token: testToken, UI: ui, Version: "1.2.3", Build: "b1",
		Started: time.Date(2026, 12, 19, 20, 15, 0, 0, time.UTC), Log: logging.Discard()}
}

type req struct {
	method, target, host, origin, cookie, body string
}

func (s *Server) do(t *testing.T, q req) *httptest.ResponseRecorder {
	t.Helper()
	if q.method == "" {
		q.method = http.MethodGet
	}
	r := httptest.NewRequest(q.method, q.target, strings.NewReader(q.body))
	r.Host = "localhost:7744"
	if q.host != "" {
		r.Host = q.host
	}
	if q.origin != "" {
		r.Header.Set("Origin", q.origin)
	}
	if q.cookie != "" {
		r.AddCookie(&http.Cookie{Name: s.CookieName(), Value: q.cookie})
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

func TestHostIsChecked(t *testing.T) {
	s := newServer(nil)
	tests := []struct {
		host string
		want int
	}{
		{"localhost:7744", http.StatusOK},
		{"127.0.0.1:7744", http.StatusOK},
		{"evil.example:7744", http.StatusForbidden},
		{"localhost:7745", http.StatusForbidden},
		{"localhost", http.StatusForbidden},
		{"[::1]:7744", http.StatusForbidden},
	}
	for _, tt := range tests {
		if got := s.do(t, req{target: "/api/health", host: tt.host}).Code; got != tt.want {
			t.Errorf("Host %q: status %d, want %d", tt.host, got, tt.want)
		}
	}
}

func TestTokenBecomesCookie(t *testing.T) {
	s := newServer(nil)
	w := s.do(t, req{target: "/github.com/o/r/pull/1?tab=files&token=" + testToken})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("status %d, want 303", w.Code)
	}
	if loc := w.Header().Get("Location"); loc != "/github.com/o/r/pull/1?tab=files" {
		t.Errorf("redirected to %q, want the same page without the token", loc)
	}
	cs := w.Result().Cookies()
	if len(cs) != 1 {
		t.Fatalf("cookies %v", cs)
	}
	c := cs[0]
	if c.Name != "gh_site_7744" || c.Value != testToken || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" {
		t.Errorf("cookie %+v", c)
	}
}

func TestWrongTokenSetsNoCookie(t *testing.T) {
	s := newServer(nil)
	w := s.do(t, req{target: "/?token=nope"})
	if w.Code != http.StatusForbidden {
		t.Errorf("status %d, want 403", w.Code)
	}
	if len(w.Result().Cookies()) != 0 {
		t.Error("a wrong token set a cookie")
	}
}

func TestAPINeedsSession(t *testing.T) {
	s := newServer(nil)
	w := s.do(t, req{target: "/api/session"})
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("without cookie: status %d, want 401", w.Code)
	}
	var e Error
	if err := json.NewDecoder(w.Body).Decode(&e); err != nil || !e.Unauthorized {
		t.Errorf("body %+v, %v", e, err)
	}
	if got := s.do(t, req{target: "/api/session", cookie: "old"}).Code; got != http.StatusUnauthorized {
		t.Errorf("with an old cookie: status %d, want 401", got)
	}
	if got := s.do(t, req{target: "/api/session", cookie: testToken}).Code; got != http.StatusOK {
		t.Errorf("with the cookie: status %d, want 200", got)
	}
	// health answers anyone on the right host: gh site asks it before it has a session
	if got := s.do(t, req{target: "/api/health"}).Code; got != http.StatusOK {
		t.Errorf("health: status %d, want 200", got)
	}
}

func TestChangesNeedOwnOrigin(t *testing.T) {
	s := newServer(nil)
	s.DevOrigin = "http://localhost:20001"
	tests := []struct {
		origin string
		want   int
	}{
		{"", http.StatusForbidden},
		{"https://evil.example", http.StatusForbidden},
		{"http://localhost:7745", http.StatusForbidden},
		{"null", http.StatusForbidden},
		// past the guard, the API has no POST /api/session
		{"http://localhost:7744", http.StatusMethodNotAllowed},
		{"http://127.0.0.1:7744", http.StatusMethodNotAllowed},
		{"http://localhost:20001", http.StatusMethodNotAllowed},
	}
	for _, tt := range tests {
		got := s.do(t, req{method: http.MethodPost, target: "/api/session", origin: tt.origin, cookie: testToken}).Code
		if got != tt.want {
			t.Errorf("Origin %q: status %d, want %d", tt.origin, got, tt.want)
		}
	}
	// the right origin without the session is still turned away
	if got := s.do(t, req{method: http.MethodPost, target: "/api/session", origin: "http://localhost:7744"}).Code; got != http.StatusUnauthorized {
		t.Errorf("no session: status %d, want 401", got)
	}
}

func TestStatic(t *testing.T) {
	s := newServer(nil)
	w := s.do(t, req{target: "/assets/app-1a2b.js"})
	if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("asset: status %d, Cache-Control %q", w.Code, w.Header().Get("Cache-Control"))
	}
	if w := s.do(t, req{target: "/favicon.svg"}); w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "" {
		t.Errorf("favicon: status %d, Cache-Control %q", w.Code, w.Header().Get("Cache-Control"))
	}
	for _, p := range []string{"/", "/github.com/o/r/issues/2", "/index.html", "/assets/missing.js"} {
		w := s.do(t, req{target: p})
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "<title>gh-site</title>") {
			t.Errorf("%s: status %d, body %q", p, w.Code, w.Body.String())
		}
		if w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "script-src 'self'") {
			t.Errorf("%s: headers %v", p, w.Header())
		}
	}
	w = s.do(t, req{target: "/api/nothing", cookie: testToken})
	if w.Code != http.StatusNotFound || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		t.Errorf("unknown API: status %d, type %q", w.Code, w.Header().Get("Content-Type"))
	}
	if h := w.Header().Get("Access-Control-Allow-Origin"); h != "" {
		t.Errorf("CORS header %q", h)
	}
}

func TestNotBuilt(t *testing.T) {
	s := newServer(fstest.MapFS{".gitkeep": {}})
	w := s.do(t, req{target: "/"})
	if w.Code != http.StatusNotFound || strings.TrimSpace(w.Body.String()) != notBuilt {
		t.Errorf("status %d, body %q", w.Code, w.Body.String())
	}
}

func TestServeAndHealth(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := newServer(nil)
	s.Port = portOf(t, l)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, l) }()

	res, err := http.Get("http://" + l.Addr().String() + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	var h Health
	err = json.NewDecoder(res.Body).Decode(&h)
	res.Body.Close()
	if err != nil || h.App != AppName || h.Build != "b1" || h.PID == 0 || h.Started != "2026-12-19T20:15:00Z" {
		t.Errorf("health %+v, %v", h, err)
	}

	if _, err := Listen(s.Port); !errors.Is(err, ErrPortInUse) {
		t.Errorf("Listen on a taken port: %v, want ErrPortInUse", err)
	}
	cancel()
	if err := <-done; err != nil {
		t.Errorf("Serve: %v", err)
	}
}

// portOf is the port a listener of the test listens on.
func portOf(t *testing.T, l net.Listener) int {
	t.Helper()
	a, ok := l.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("listener address %v", l.Addr())
	}
	return a.Port
}

func TestAbout(t *testing.T) {
	s := newServer(nil)
	s.About = AboutInfo{Config: ConfigFile{Path: "/x/config.toml", Found: true, Text: "port = 7745\n"}, Log: "/l"}
	if got := s.do(t, req{target: "/api/about"}).Code; got != http.StatusUnauthorized {
		t.Errorf("without cookie: status %d, want 401", got)
	}
	w := s.do(t, req{target: "/api/about", cookie: testToken})
	var a AboutInfo
	if err := json.NewDecoder(w.Body).Decode(&a); err != nil || a.Version != s.Version || a.Started == "" || a.Config.Text != "port = 7745\n" || a.Log != "/l" {
		t.Errorf("about %+v, %v", a, err)
	}
}
