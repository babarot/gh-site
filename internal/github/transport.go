package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/sched"
)

// sendTimeout is how long one request may take, from sending it to the end
// of its body. It does not count the wait for a turn, which can be minutes
// after a secondary limit.
const sendTimeout = 30 * time.Second

// maxRetries is how many times a request GitHub turned away for its
// secondary limit is sent again, each after the wait the Scheduler sets.
// GitHub did not act on it, so sending a write again does not do it twice.
const maxRetries = 3

// transport is the only way a request reaches GitHub: it waits for its turn
// from the Scheduler, puts the token in, and reports the limits the response
// tells of. A request turned away for the secondary limit is sent again once
// the Scheduler lets it; one turned away for the token (401) is sent again
// once with the token read anew.
type transport struct {
	next   http.RoundTripper
	sched  *sched.Scheduler
	tokens *tokens
	log    *slog.Logger
	// timeout is sendTimeout, or a test's.
	timeout time.Duration
	// scopes is told the token's scopes when a response names them.
	scopes func(string)
}

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	api := sched.REST
	if strings.HasSuffix(req.URL.Path, "/graphql") {
		api = sched.GraphQL
	}
	write := isWrite(ctx) || (api == sched.REST && req.Method != http.MethodGet && req.Method != http.MethodHead && !isRead(ctx))
	prio := sched.PriorityOf(ctx)
	if write {
		prio = sched.User
	}
	r := sched.Request{API: api, Priority: prio, Write: write}
	reread := false
	for attempt := 0; ; attempt++ {
		done, err := t.sched.Wait(ctx, r)
		if err != nil {
			return nil, err
		}
		resp, res, err := t.send(req, api, attempt > 0)
		done(res)
		if err != nil {
			return nil, err
		}
		switch {
		case res.Secondary && attempt < maxRetries:
			t.log.Warn("github secondary rate limit", "api", api.String(), "retry_after_s", res.RetryAfter.Seconds(), "attempt", attempt+1)
			discard(resp)
			continue
		case resp.StatusCode == http.StatusUnauthorized && !reread:
			reread = true
			t.tokens.forget()
			discard(resp)
			continue
		}
		return resp, nil
	}
}

// send sends req once, and reads from the response what the Scheduler is
// to know.
func (t *transport) send(req *http.Request, api sched.API, again bool) (*http.Response, sched.Result, error) {
	ctx, cancel := context.WithTimeout(req.Context(), t.timeout)
	r := req.Clone(ctx)
	if again && req.GetBody != nil {
		b, err := req.GetBody()
		if err != nil {
			cancel()
			return nil, sched.Result{}, err
		}
		r.Body = b
	}
	tok, err := t.tokens.get()
	if err != nil {
		cancel()
		return nil, sched.Result{}, err
	}
	r.Header.Set("Authorization", "token "+tok)
	start := time.Now()
	resp, err := t.next.RoundTrip(r)
	if err != nil {
		cancel()
		t.log.Debug("github request failed", logging.KeyMethod, r.Method, logging.KeyPath, r.URL.Path, logging.KeyErr, err.Error())
		return nil, sched.Result{}, err
	}
	// The timeout runs until the body is read and closed
	resp.Body = cancelOnClose{resp.Body, cancel}
	res := limits(resp.Header)
	if h, ok := resp.Header["X-Oauth-Scopes"]; ok && len(h) > 0 && t.scopes != nil {
		t.scopes(h[0])
	}
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		res.Secondary = true
	case resp.StatusCode == http.StatusForbidden:
		// A 403 is also a repository the token may not touch; only one
		// that says it is the limit is waited out
		body := peek(resp, 64<<10)
		switch {
		case resp.Header.Get("Retry-After") != "":
			res.Secondary = true
		case res.Limit > 0 && res.Remaining == 0:
			// The primary limit: the Scheduler holds the API until the reset
		case bytes.Contains(bytes.ToLower(body), []byte("secondary rate limit")):
			res.Secondary = true
		}
	case resp.StatusCode == http.StatusNotModified:
	case resp.StatusCode < 300 && api == sched.GraphQL:
		res.Cost = queryCost(resp)
	case resp.StatusCode < 300 && !strings.HasSuffix(req.URL.Path, "/rate_limit"):
		// GET /rate_limit is free
		res.Cost = 1
	}
	if res.Secondary {
		res.RetryAfter = retryAfter(resp.Header)
	}
	t.log.Debug("github request", logging.KeyMethod, r.Method, logging.KeyPath, r.URL.Path, logging.KeyStatus, resp.StatusCode,
		logging.KeyDurationMS, time.Since(start).Milliseconds(), logging.KeyGHRequestID, resp.Header.Get("X-GitHub-Request-Id"),
		logging.KeyCost, res.Cost)
	return resp, res, nil
}

// limits reads the primary limit from a response's headers.
func limits(h http.Header) sched.Result {
	limit, err1 := strconv.Atoi(h.Get("X-RateLimit-Limit"))
	remaining, err2 := strconv.Atoi(h.Get("X-RateLimit-Remaining"))
	reset, err3 := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return sched.Result{}
	}
	return sched.Result{Limit: limit, Remaining: remaining, Reset: time.Unix(reset, 0)}
}

// retryAfter is how long Retry-After asks to wait, in seconds or as a date;
// 0 when it does not say.
func retryAfter(h http.Header) time.Duration {
	v := h.Get("Retry-After")
	if v == "" {
		return 0
	}
	if s, err := strconv.Atoi(v); err == nil && s >= 0 {
		return time.Duration(s) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return time.Until(t)
	}
	return 0
}

// queryCost reads the rateLimit cost a query asked for from its response;
// 1, GitHub's least, when the query did not ask.
func queryCost(resp *http.Response) int {
	var v struct {
		Data struct {
			RateLimit *struct{ Cost int } `json:"rateLimit"`
		} `json:"data"`
	}
	if err := json.Unmarshal(peek(resp, 32<<20), &v); err == nil && v.Data.RateLimit != nil {
		return v.Data.RateLimit.Cost
	}
	return 1
}

// peek reads up to n bytes of the body and puts them back for the caller.
func peek(resp *http.Response, n int64) []byte {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, n))
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(b), resp.Body), resp.Body}
	return b
}

// cancelOnClose ends a request's timeout when its body is closed.
type cancelOnClose struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c cancelOnClose) Close() error {
	err := c.ReadCloser.Close()
	c.cancel()
	return err
}

func discard(resp *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
}

type writeKey struct{}

// asWrite marks ctx's GraphQL requests as writes: a mutation is a POST to
// the same path as a query, so the client says which it is.
func asWrite(ctx context.Context) context.Context {
	return context.WithValue(ctx, writeKey{}, true)
}

// asRead marks ctx's REST requests as reads, though they are not GETs:
// POST /markdown only draws text.
func asRead(ctx context.Context) context.Context {
	return context.WithValue(ctx, readKey{}, true)
}

func isRead(ctx context.Context) bool {
	r, _ := ctx.Value(readKey{}).(bool)
	return r
}

type readKey struct{}

func isWrite(ctx context.Context) bool {
	w, _ := ctx.Value(writeKey{}).(bool)
	return w
}

// ErrNotLoggedIn is returned when gh has no token for the host.
var ErrNotLoggedIn = errors.New("gh is not logged in; run gh auth login")

// tokenTTL is how long a token read from gh is used before it is read
// again, so gh auth login or refresh (a new scope) takes effect without a
// restart. Reading runs gh auth token when the token is in the keyring,
// which takes tens of milliseconds: too slow for every request.
const tokenTTL = time.Minute

// tokens is gh's token for the host, read again after tokenTTL or when
// GitHub turns it away.
type tokens struct {
	read func() string
	now  func() time.Time

	mu  sync.Mutex
	tok string
	at  time.Time
}

func (t *tokens) get() (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.tok == "" || t.now().Sub(t.at) >= tokenTTL {
		t.tok, t.at = t.read(), t.now()
	}
	if t.tok == "" {
		return "", ErrNotLoggedIn
	}
	return t.tok, nil
}

func (t *tokens) forget() {
	t.mu.Lock()
	t.tok = ""
	t.mu.Unlock()
}

// HTTPError is a response of GitHub's REST API other than a success or 304.
type HTTPError struct {
	Status  int
	Message string
}

func (e *HTTPError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("GitHub answered %d", e.Status)
	}
	return fmt.Sprintf("GitHub answered %d: %s", e.Status, e.Message)
}
