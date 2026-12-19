// Package server is the web server of gh-site: it serves the UI and the API
// the UI reads, on loopback only.
//
// gh-site acts on GitHub with the user's gh token, so the server answers only
// the user's own pages:
//
//   - It answers only requests addressed to localhost or 127.0.0.1 at its
//     port, so a page elsewhere cannot reach it by DNS rebinding.
//   - The URL gh site opens carries a token, which the server moves into an
//     HttpOnly, SameSite=Strict cookie and takes out of the URL. Every API
//     but /api/health needs that cookie.
//   - A request that changes something must also come from the server's own
//     origin, as its Origin header says.
//   - It sends no CORS headers, and the page has a Content Security Policy.
package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/babarot/gh-site/internal/github"
	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/model"
	"github.com/babarot/gh-site/internal/sched"
	"github.com/babarot/gh-site/internal/syncer"
)

// Backend is what the API answers from.
type Backend interface {
	Viewer(ctx context.Context) (model.Viewer, error)
	RateLimit(ctx context.Context) (sched.Status, error)
	List(ctx context.Context, q string, limit, page int) (syncer.List, error)
	Statuses(ctx context.Context, ids []string) (map[string]model.PRStatus, error)
	Counts(ctx context.Context, queries []string) (map[string]int, error)
	Home(ctx context.Context, favorites []string, n int) (syncer.Home, error)
	Repos() (syncer.Repos, error)
	Active(n int) ([]string, error)
	FindRepos(ctx context.Context, q string, n int) ([]model.Repo, error)
	Issue(ctx context.Context, repo string, number int) (syncer.IssueView, error)
	OlderEvents(ctx context.Context, repo string, number int, before string) (model.Timeline, error)
	File(ctx context.Context, url string) (github.File, error)
	Write(ctx context.Context, repo string, number int, w model.Write) (syncer.IssueView, error)
	WritePull(ctx context.Context, repo string, number int, w model.Write) (syncer.PullView, error)
	Options(ctx context.Context, repo, kind, q string) ([]model.Option, error)
	FindIssues(ctx context.Context, repo, q string) ([]model.Ref, error)
	Source(ctx context.Context, id string) (string, error)
	Markdown(ctx context.Context, repo, text string) (string, error)
	Pull(ctx context.Context, repo string, number int) (syncer.PullView, error)
	Threads(ctx context.Context, repo string, number int) (syncer.ThreadsView, error)
	Commits(ctx context.Context, repo string, number int, head string) (model.Commits, error)
	Viewed(ctx context.Context, repo string, number int) ([]string, error)
	SetViewed(ctx context.Context, id, path string, viewed bool) error
	Diff(ctx context.Context, repo string, number int, head string) (model.Diff, error)
	DiffFile(ctx context.Context, repo string, number int, base, head string, i int) (model.DiffFile, error)
}

// Local is what only this machine keeps: the favorites and what was opened.
type Local interface {
	Favorites() ([]string, error)
	AddFavorite(repo string) error
	RemoveFavorite(repo string) error
	OrderFavorites(order []string) error
	Opened(kind, key string, at time.Time) error
	Recent(kind string, n int) ([]string, error)
}

// AppName is what /api/health answers as App, to tell gh-site from another
// program on the port.
const AppName = "gh-site"

// TokenParam is the query parameter of the URL gh site opens that carries
// the token.
const TokenParam = "token"

// csp is the Content Security Policy of the page: its scripts and styles
// come from the server only, and so do images (GitHub's go through the
// server's proxy).
const csp = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; " +
	"connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// Server serves the UI and the API on one port.
type Server struct {
	Port int
	// Token is what the URL carries and the session cookie holds.
	Token string
	// UI is the built UI, with index.html at its root.
	UI      fs.FS
	Version string
	// Build tells one build of the binary from another (Health.Build).
	Build   string
	Started time.Time
	// DevOrigin is one more origin allowed to make changes, besides the
	// server's own: the UI's dev server of mise run dev, which forwards the
	// API to this one. Empty in every other run.
	DevOrigin string
	Log       *slog.Logger
	// Backend answers the API that reads GitHub.
	Backend Backend
	// Views are the lists in the sidebar.
	Views []View
	// Local keeps the favorites and what was opened.
	Local Local
	// HomeItems is how many items a home card shows at first.
	HomeItems int
	// GitHubHost is the host whose issue links open in gh-site.
	GitHubHost string
	// Inbox is the user's GitHub notifications.
	Inbox InboxBackend
	// Bulk runs the changes made to many items at once.
	Bulk BulkRunner
	// MCP serves the MCP tools at /mcp; it checks the token it is sent.
	MCP http.Handler
	// Proposals are the changes an AI proposed through MCP.
	Proposals ProposalBackend
	// Conversations are the conversations with an AI's CLI.
	Conversations ConversationBackend
	// ReadOnOpen is whether opening an issue or pull request marks its
	// notifications read.
	ReadOnOpen bool
	// About is what the About pane shows of the files; the server fills
	// in the rest.
	About AboutInfo

	hubOnce sync.Once
	hubv    *hub

	filesOnce sync.Once
	filesv    *fileCache
}

// CookieName is the session cookie's name. It names the port: a browser
// sends a cookie of localhost to every port, so servers on two ports (the
// usual one and one of mise run dev) would otherwise take each other's.
func (s *Server) CookieName() string {
	return "gh_site_" + strconv.Itoa(s.Port)
}

// Handler is everything the server answers.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("GET /api/session", s.session)
	mux.HandleFunc("GET /api/about", s.about)
	mux.HandleFunc("GET /api/events", s.stream)
	mux.HandleFunc("GET /api/viewer", s.viewer)
	mux.HandleFunc("GET /api/ratelimit", s.rateLimit)
	mux.HandleFunc("GET /api/views", s.views)
	mux.HandleFunc("GET /api/search", s.search)
	mux.HandleFunc("GET /api/statuses", s.statuses)
	mux.HandleFunc("GET /api/counts", s.counts)
	mux.HandleFunc("GET /api/home", s.home)
	mux.HandleFunc("GET /api/repos", s.repos)
	mux.HandleFunc("GET /api/favorites", s.favorites)
	mux.HandleFunc("POST /api/favorites", s.addFavorite)
	mux.HandleFunc("DELETE /api/favorites", s.removeFavorite)
	mux.HandleFunc("PUT /api/favorites", s.orderFavorites)
	mux.HandleFunc("POST /api/opened", s.opened)
	mux.HandleFunc("GET /api/inbox", s.inboxView)
	mux.HandleFunc("POST /api/inbox", s.markInbox)
	mux.HandleFunc("POST /api/bulk/plan", s.planBulk)
	mux.HandleFunc("POST /api/bulk", s.startBulk)
	mux.HandleFunc("GET /api/bulk", s.bulkJobs)
	mux.HandleFunc("POST /api/bulk/seen", s.seeBulk)
	mux.HandleFunc("GET /api/bulk/{id}", s.bulkJobView)
	mux.HandleFunc("DELETE /api/bulk/{id}", s.cancelBulk)
	mux.HandleFunc("GET /api/proposals", s.proposals)
	mux.HandleFunc("DELETE /api/proposals/{id}", s.dismissProposal)
	mux.HandleFunc("GET /api/agents", s.agents)
	mux.HandleFunc("GET /api/conversations", s.conversations)
	mux.HandleFunc("POST /api/conversations", s.startConversation)
	mux.HandleFunc("GET /api/conversations/{id}", s.conversationView)
	mux.HandleFunc("DELETE /api/conversations/{id}", s.deleteConversation)
	mux.HandleFunc("POST /api/conversations/{id}/messages", s.sendPrompt)
	mux.HandleFunc("POST /api/conversations/{id}/stop", s.stopConversation)
	mux.HandleFunc("POST /api/conversations/{id}/proposals/{tool}", s.decideProposal)
	mux.HandleFunc("POST /api/conversations/{id}/approvals/{key}", s.answerToolUse)
	mux.HandleFunc("GET /api/trusted", s.trusted)
	mux.HandleFunc("POST /api/trusted", s.setTrust)
	mux.HandleFunc("GET /api/trusted/{owner}/{name}", s.repoLevels)
	mux.HandleFunc("GET /api/conversations/{id}/stream", s.turnStream)
	mux.HandleFunc("GET /api/issue", s.issue)
	mux.HandleFunc("GET /api/timeline", s.timeline)
	mux.HandleFunc("GET /api/pull", s.pull)
	mux.HandleFunc("GET /api/threads", s.threads)
	mux.HandleFunc("GET /api/commits", s.commits)
	mux.HandleFunc("GET /api/viewed", s.viewed)
	mux.HandleFunc("POST /api/viewed", s.setViewed)
	mux.HandleFunc("GET /api/diff", s.diff)
	mux.HandleFunc("GET /api/diff/file", s.diffFile)
	mux.HandleFunc("POST /api/write", s.write)
	mux.HandleFunc("POST /api/pull/write", s.writePull)
	mux.HandleFunc("GET /api/options", s.options)
	mux.HandleFunc("GET /api/find", s.find)
	mux.HandleFunc("GET /api/source", s.source)
	mux.HandleFunc("POST /api/markdown", s.markdown)
	mux.HandleFunc("GET "+proxyPath, s.proxy)
	mux.HandleFunc("GET /", s.static)
	return s.guard(s.timed(mux))
}

// guard turns away requests to another host name, API requests without the
// session, and changes from another origin; and it moves the token of the
// URL gh site opens into the session cookie.
func (s *Server) guard(next http.Handler) http.Handler {
	port := strconv.Itoa(s.Port)
	hosts := map[string]bool{"localhost:" + port: true, "127.0.0.1:" + port: true}
	origins := map[string]bool{"http://localhost:" + port: true, "http://127.0.0.1:" + port: true}
	if s.DevOrigin != "" {
		origins[s.DevOrigin] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hosts[r.Host] {
			http.Error(w, "unknown host", http.StatusForbidden)
			return
		}
		if r.URL.Path == mcpPath {
			// an AI's CLI, with a token of its own instead of the cookie;
			// the handler checks it, and turns away a browser's page
			if s.MCP == nil {
				http.NotFound(w, r)
				return
			}
			s.MCP.ServeHTTP(w, r)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !origins[r.Header.Get("Origin")] {
			fail(w, http.StatusForbidden, Error{Error: "the request does not come from gh-site's own page"})
			return
		}
		api := strings.HasPrefix(r.URL.Path, "/api/")
		if (api && r.URL.Path != "/api/health" || r.URL.Path == proxyPath) && !s.hasSession(r) {
			fail(w, http.StatusUnauthorized, Error{Error: "no session; open the URL gh site prints", Unauthorized: true})
			return
		}
		if !api && r.Method == http.MethodGet && r.URL.Query().Has(TokenParam) {
			s.startSession(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) hasSession(r *http.Request) bool {
	c, err := r.Cookie(s.CookieName())
	return err == nil && s.tokenMatches(c.Value)
}

func (s *Server) tokenMatches(got string) bool {
	return s.Token != "" && subtle.ConstantTimeCompare([]byte(got), []byte(s.Token)) == 1
}

// startSession puts the URL's token into the session cookie, when it is the
// server's, and sends the browser to the same page without it, so the token
// stays out of the history and of what the page can read.
func (s *Server) startSession(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if !s.tokenMatches(q.Get(TokenParam)) {
		http.Error(w, "This link's token is not the current one. Open the URL that gh site prints.", http.StatusForbidden)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     s.CookieName(),
		Value:    s.Token,
		Path:     "/",
		MaxAge:   int((365 * 24 * time.Hour).Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	q.Del(TokenParam)
	to := url.URL{Path: r.URL.Path, RawQuery: q.Encode()}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, to.String(), http.StatusSeeOther)
}

// timed logs how long each API request took, at debug. Event streams are
// left out: they last as long as the page. The query is left out too, as it
// may hold what the user typed.
func (s *Server) timed(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		if strings.HasPrefix(sw.Header().Get("Content-Type"), "text/event-stream") {
			return
		}
		s.Log.Debug("api", logging.KeyMethod, r.Method, logging.KeyPath, r.URL.Path,
			logging.KeyStatus, sw.status, logging.KeyDurationMS, time.Since(start).Milliseconds())
	})
}

// statusWriter remembers the status a handler wrote.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController reach the writer underneath, for flushing.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, Health{App: AppName, Version: s.Version, Build: s.Build, PID: os.Getpid(),
		Started: s.Started.Format(time.RFC3339)})
}

func (s *Server) session(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, Session{Version: s.Version})
}

func (s *Server) about(w http.ResponseWriter, _ *http.Request) {
	a := s.About
	a.Version = s.Version
	a.Started = s.Started.Format(time.RFC3339)
	writeJSON(w, a)
}

// visible marks the reads of a request a page made as what the page shows.
// A request with ahead=1 is the page reading ahead what it may show next:
// its reads go as Background, so they are held when few points are left.
func visible(r *http.Request) context.Context {
	if r.URL.Query().Get("ahead") == "1" {
		return sched.WithPriority(r.Context(), sched.Background)
	}
	return sched.WithPriority(r.Context(), sched.Visible)
}

// asked marks r's reads as the user's: they were asked for by a click.
func asked(r *http.Request) context.Context {
	return sched.WithPriority(r.Context(), sched.User)
}

func (s *Server) viewer(w http.ResponseWriter, r *http.Request) {
	v, err := s.Backend.Viewer(visible(r))
	if err != nil {
		fail(w, http.StatusBadGateway, Error{Error: err.Error()})
		return
	}
	writeJSON(w, Viewer{Login: v.Login, Name: v.Name, Orgs: nonNil(v.Orgs)})
}

func (s *Server) rateLimit(w http.ResponseWriter, r *http.Request) {
	st, err := s.Backend.RateLimit(visible(r))
	if err != nil && !st.GraphQL.Known && !st.REST.Known {
		fail(w, http.StatusBadGateway, Error{Error: err.Error()})
		return
	}
	writeJSON(w, rateLimit(st))
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, e Error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(e)
}

// notBuilt is the page served when the binary has no UI in it: a go build
// without mise run ui first.
const notBuilt = "The web UI is not built into this binary. Build it with mise run build."

// static serves the UI. Paths the UI routes itself fall back to index.html.
func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	// An API this server does not have is no page of the UI: a UI of another
	// version asking for one gets a JSON error, not index.html
	if strings.HasPrefix(r.URL.Path, "/api/") {
		fail(w, http.StatusNotFound, Error{Error: fmt.Sprintf("no API %s %s", r.Method, r.URL.Path)})
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/")
	if name != "" && name != "index.html" && fs.ValidPath(name) {
		if st, err := fs.Stat(s.UI, name); err == nil && !st.IsDir() {
			// Vite names the files under assets/ by their content
			if strings.HasPrefix(name, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			http.ServeFileFS(w, r, s.UI, name)
			return
		}
	}
	b, err := fs.ReadFile(s.UI, "index.html")
	if err != nil {
		http.Error(w, notBuilt, http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", csp)
	_, _ = w.Write(b)
}

// ErrPortInUse is returned by Listen when another process has the port.
var ErrPortInUse = errors.New("the port is in use")

// Listen opens the port on 127.0.0.1, and on ::1 too, where localhost goes
// first: left free, another process could take ::1 at the port and answer
// in gh-site's place. A machine without ::1 gets 127.0.0.1 alone.
func Listen(port int) ([]net.Listener, error) {
	l4, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if errors.Is(err, syscall.EADDRINUSE) {
		return nil, fmt.Errorf("127.0.0.1:%d: %w", port, ErrPortInUse)
	}
	if err != nil {
		return nil, err
	}
	l6, err := net.Listen("tcp", net.JoinHostPort("::1", strconv.Itoa(port)))
	if errors.Is(err, syscall.EADDRINUSE) {
		l4.Close()
		return nil, fmt.Errorf("[::1]:%d: %w", port, ErrPortInUse)
	}
	if err != nil {
		return []net.Listener{l4}, nil
	}
	return []net.Listener{l4, l6}, nil
}

// stopWait is how long Serve waits, once stopping, for requests to end.
const stopWait = 10 * time.Second

// Serve runs until ctx is done or a listener fails. The requests' contexts
// come from ctx, so an event stream ends when the server stops rather than
// hold Shutdown up.
func (s *Server) Serve(ctx context.Context, ls ...net.Listener) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	srv := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	errc := make(chan error, len(ls))
	for _, l := range ls {
		go func() { errc <- srv.Serve(l) }()
	}
	var err error
	select {
	case err = <-errc:
	case <-ctx.Done():
	}
	cancel()
	stop, done := context.WithTimeout(context.Background(), stopWait)
	defer done()
	_ = srv.Shutdown(stop) // past stopWait, Close ends what is left
	srv.Close()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
