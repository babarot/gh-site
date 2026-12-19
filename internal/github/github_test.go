package github

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/sched"
)

// gitHub is a made-up GitHub: handle answers each request, and every
// request is kept.
type gitHub struct {
	t      *testing.T
	srv    *httptest.Server
	mu     sync.Mutex
	seen   []*http.Request
	bodies []string
	handle func(n int, w http.ResponseWriter, r *http.Request, body string)
}

func newGitHub(t *testing.T, handle func(n int, w http.ResponseWriter, r *http.Request, body string)) *gitHub {
	g := &gitHub{t: t, handle: handle}
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		g.mu.Lock()
		g.seen = append(g.seen, r)
		g.bodies = append(g.bodies, string(b))
		n := len(g.seen)
		g.mu.Unlock()
		g.handle(n, w, r, string(b))
	}))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *gitHub) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.seen)
}

// RoundTrip sends what the client addresses to GitHub to the made-up one.
func (g *gitHub) RoundTrip(r *http.Request) (*http.Response, error) {
	u, _ := url.Parse(g.srv.URL)
	r = r.Clone(r.Context())
	if r.Host == "" {
		r.Host = r.URL.Host
	}
	r.URL.Scheme, r.URL.Host = u.Scheme, u.Host
	return http.DefaultTransport.RoundTrip(r)
}

func newClient(t *testing.T, g *gitHub, s *sched.Scheduler, cache Cache, read func() string) *Client {
	t.Helper()
	return newClientTimeout(t, g, s, cache, read, 0)
}

func newClientTimeout(t *testing.T, g *gitHub, s *sched.Scheduler, cache Cache, read func() string, timeout time.Duration) *Client {
	t.Helper()
	if read == nil {
		read = func() string { return "test-token" }
	}
	c, err := New(Options{Host: "github.com", Sched: s, Cache: cache, Log: logging.Discard(), Transport: g, ReadToken: read, SendTimeout: timeout})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func limitHeaders(w http.ResponseWriter, remaining int) {
	w.Header().Set("X-RateLimit-Limit", "5000")
	w.Header().Set("X-RateLimit-Remaining", itoa(remaining))
	w.Header().Set("X-RateLimit-Reset", itoa(int(time.Now().Add(time.Hour).Unix())))
}

func itoa(n int) string { return strconv.Itoa(n) }

const viewerBody = `{"data":{"viewer":{"login":"octocat","name":"The Octocat","avatarUrl":"https://avatars.githubusercontent.com/u/1"},"rateLimit":{"cost":1,"remaining":4321,"limit":5000,"resetAt":"2030-01-01T00:00:00Z"}}}`

func TestEveryRequestGoesThroughTheScheduler(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, r *http.Request, _ string) {
		limitHeaders(w, 4321)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/graphql" {
			_, _ = io.WriteString(w, viewerBody)
			return
		}
		_, _ = io.WriteString(w, `{"resources":{"core":{"limit":5000,"remaining":4999,"reset":1893456000},"graphql":{"limit":5000,"remaining":4321,"reset":1893456000}}}`)
	})
	s := sched.New(sched.Options{})
	c := newClient(t, g, s, nil, nil)
	ctx := context.Background()
	v, err := c.Viewer(ctx)
	if err != nil || v.Login != "octocat" || v.Name != "The Octocat" {
		t.Fatalf("viewer %+v, %v", v, err)
	}
	if err := c.RateLimit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.mutate(ctx, `mutation { x }`, nil, &struct{}{}); err != nil {
		t.Fatal(err)
	}
	st := s.Status()
	if st.Sent != g.count() || st.Sent != 3 {
		t.Errorf("the Scheduler gave %d turns for %d requests", st.Sent, g.count())
	}
	if !st.GraphQL.Known || st.GraphQL.Remaining != 4321 || !st.REST.Known {
		t.Errorf("status %+v", st)
	}
	for _, r := range g.seen {
		if got := r.Header.Get("Authorization"); got != "token test-token" {
			t.Errorf("%s %s sent Authorization %q", r.Method, r.URL.Path, got)
		}
	}
}

func TestSecondaryLimitIsWaitedOut(t *testing.T) {
	g := newGitHub(t, func(n int, w http.ResponseWriter, _ *http.Request, _ string) {
		if n == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"message":"You have exceeded a secondary rate limit."}`)
			return
		}
		_, _ = io.WriteString(w, viewerBody)
	})
	s := sched.New(sched.Options{})
	c := newClient(t, g, s, nil, nil)
	paused := make(chan time.Time, 1)
	s.OnChange(func(st sched.Status) {
		if !st.GraphQL.PausedUntil.IsZero() {
			select {
			case paused <- st.GraphQL.PausedUntil:
			default:
			}
		}
	})
	start := time.Now()
	v, err := c.Viewer(context.Background())
	if err != nil || v.Login != "octocat" {
		t.Fatalf("viewer %+v, %v", v, err)
	}
	if got := time.Since(start); got < 900*time.Millisecond {
		t.Errorf("sent again after %v, want after Retry-After (1s)", got)
	}
	if g.count() != 2 {
		t.Errorf("%d requests, want 2", g.count())
	}
	select {
	case <-paused:
	default:
		t.Error("the Scheduler was not told of the pause")
	}
	// the query was sent again whole
	if g.bodies[0] != g.bodies[1] || !strings.Contains(g.bodies[1], "viewer") {
		t.Errorf("bodies %q", g.bodies)
	}
}

func TestTooManyRequestsBacksOff(t *testing.T) {
	g := newGitHub(t, func(n int, w http.ResponseWriter, _ *http.Request, _ string) {
		if n <= 2 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = io.WriteString(w, `{"resources":{}}`)
	})
	s := sched.New(sched.Options{Backoff: 50 * time.Millisecond})
	c := newClient(t, g, s, nil, nil)
	start := time.Now()
	if err := c.RateLimit(context.Background()); err != nil {
		t.Fatal(err)
	}
	// 50ms, then 100ms
	if got := time.Since(start); got < 140*time.Millisecond {
		t.Errorf("done after %v, want the backoff waited", got)
	}
	if g.count() != 3 {
		t.Errorf("%d requests, want 3", g.count())
	}
}

func TestGivesUpAfterRetries(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, _ *http.Request, _ string) {
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	s := sched.New(sched.Options{Backoff: time.Millisecond})
	c := newClient(t, g, s, nil, nil)
	var he *HTTPError
	if err := c.RateLimit(context.Background()); !errors.As(err, &he) || he.Status != http.StatusTooManyRequests {
		t.Errorf("err %v", err)
	}
	if g.count() != maxRetries+1 {
		t.Errorf("%d requests, want %d", g.count(), maxRetries+1)
	}
}

func TestForbiddenIsNotRetried(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, _ *http.Request, _ string) {
		limitHeaders(w, 4000)
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message":"Resource not accessible by integration"}`)
	})
	s := sched.New(sched.Options{})
	c := newClient(t, g, s, nil, nil)
	var he *HTTPError
	if err := c.RateLimit(context.Background()); !errors.As(err, &he) || !strings.Contains(he.Message, "not accessible") {
		t.Errorf("err %v", err)
	}
	if g.count() != 1 || !s.Status().REST.PausedUntil.IsZero() {
		t.Errorf("%d requests, status %+v", g.count(), s.Status().REST)
	}
}

func TestUnauthorizedReadsTheTokenAgain(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, r *http.Request, _ string) {
		if r.Header.Get("Authorization") != "token new" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, viewerBody)
	})
	var reads atomic.Int32
	read := func() string {
		if reads.Add(1) == 1 {
			return "old"
		}
		return "new"
	}
	c := newClient(t, g, sched.New(sched.Options{}), nil, read)
	if _, err := c.Viewer(context.Background()); err != nil {
		t.Fatal(err)
	}
	if reads.Load() != 2 || g.count() != 2 {
		t.Errorf("read the token %d times for %d requests", reads.Load(), g.count())
	}
}

func TestNotLoggedIn(t *testing.T) {
	g := newGitHub(t, func(int, http.ResponseWriter, *http.Request, string) {})
	c := newClient(t, g, sched.New(sched.Options{}), nil, func() string { return "" })
	if _, err := c.Viewer(context.Background()); !errors.Is(err, ErrNotLoggedIn) {
		t.Errorf("err %v", err)
	}
	if g.count() != 0 {
		t.Error("a request went without a token")
	}
}

func TestTokenIsReadAgainAfterAWhile(t *testing.T) {
	now := time.Now()
	n := 0
	tk := &tokens{read: func() string { n++; return "t" }, now: func() time.Time { return now }}
	_, _ = tk.get()
	_, _ = tk.get()
	now = now.Add(tokenTTL)
	_, _ = tk.get()
	if n != 2 {
		t.Errorf("read %d times, want 2", n)
	}
}

// memCache is a Cache in memory.
type memCache map[string][2]string

func (m memCache) ETag(k string) (string, []byte, bool) {
	v, ok := m[k]
	return v[0], []byte(v[1]), ok
}

func (m memCache) PutETag(k, etag string, body []byte) error {
	m[k] = [2]string{etag, string(body)}
	return nil
}

func TestETag(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, r *http.Request, _ string) {
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		_, _ = io.WriteString(w, `{"resources":{"core":{"limit":5000,"remaining":4990,"reset":1893456000}}}`)
	})
	s := sched.New(sched.Options{})
	cache := memCache{}
	c := newClient(t, g, s, cache, nil)
	ctx := sched.WithPriority(context.Background(), sched.Background)
	for range 2 {
		if err := c.RateLimit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if got := g.seen[1].Header.Get("If-None-Match"); got != `"v1"` {
		t.Errorf("second request sent If-None-Match %q", got)
	}
	// GET /rate_limit spends nothing, nor does a 304
	if st := s.Status(); st.Spent != 0 || st.REST.Remaining != 4990 {
		t.Errorf("status %+v", st)
	}
}

func TestQueryCostCounts(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, _ *http.Request, _ string) {
		_, _ = io.WriteString(w, strings.Replace(viewerBody, `"cost":1`, `"cost":3`, 1))
	})
	s := sched.New(sched.Options{})
	c := newClient(t, g, s, nil, nil)
	if _, err := c.Viewer(sched.WithPriority(context.Background(), sched.Background)); err != nil {
		t.Fatal(err)
	}
	if st := s.Status(); st.Spent != 3 {
		t.Errorf("spent %d, want 3", st.Spent)
	}
}

func TestWritesKeepTheirGap(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, _ *http.Request, _ string) {
		_, _ = io.WriteString(w, `{"data":{}}`)
	})
	gap := 150 * time.Millisecond
	c := newClient(t, g, sched.New(sched.Options{WriteGap: gap}), nil, nil)
	start := time.Now()
	for range 2 {
		if err := c.mutate(context.Background(), `mutation { x }`, nil, &struct{}{}); err != nil {
			t.Fatal(err)
		}
	}
	if got := time.Since(start); got < gap {
		t.Errorf("two writes in %v, want at least %v apart", got, gap)
	}
}

func TestNewNeedsAScheduler(t *testing.T) {
	if _, err := New(Options{Host: "github.com", Log: logging.Discard()}); err == nil {
		t.Error("New made a client that does not go through a Scheduler")
	}
}

func TestWaitIsNotTimedOut(t *testing.T) {
	g := newGitHub(t, func(n int, w http.ResponseWriter, _ *http.Request, _ string) {
		if n == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = io.WriteString(w, viewerBody)
	})
	c := newClientTimeout(t, g, sched.New(sched.Options{}), nil, nil, 300*time.Millisecond)
	if _, err := c.Viewer(context.Background()); err != nil {
		t.Errorf("a wait longer than one request may take failed it: %v", err)
	}
}

func TestSlowResponseTimesOut(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, r *http.Request, _ string) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	})
	c := newClientTimeout(t, g, sched.New(sched.Options{}), nil, nil, 100*time.Millisecond)
	start := time.Now()
	if _, err := c.Viewer(context.Background()); err == nil {
		t.Error("a request with no answer did not fail")
	}
	if time.Since(start) > time.Second {
		t.Errorf("failed after %v", time.Since(start))
	}
}
