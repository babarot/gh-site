// Package github is gh-site's only way to GitHub. It reads and writes with
// the token and host gh is logged in with, and every request goes through
// the Scheduler. It returns model types.
package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"
	"github.com/cli/go-gh/v2/pkg/auth"

	"github.com/babarot/gh-site/internal/model"
	"github.com/babarot/gh-site/internal/sched"
)

// Cache keeps REST responses by their ETag, so a GET of something that has
// not changed is answered 304 and spends no points.
type Cache interface {
	ETag(key string) (etag string, body []byte, ok bool)
	PutETag(key, etag string, body []byte) error
}

// Client talks to GitHub.
type Client struct {
	gql   *api.GraphQLClient
	rest  *http.Client
	base  string
	host  string
	sched *sched.Scheduler
	cache Cache
	log   *slog.Logger
	// files fetches images and attachments, beside the API.
	files *http.Client

	mu sync.Mutex
	// scopes are the token's, as the last response that named them said;
	// a fine-grained token's are never named.
	scopes     []string
	scopesSeen bool
	// noProjects is set once GitHub said the token may not read Projects;
	// it is tried again after projectsRetry.
	noProjects time.Time
	now        func() time.Time
}

// Options configure a Client.
type Options struct {
	// Host is the GitHub host; the one gh is logged in to when empty.
	Host string
	// Sched decides when each request goes. Required.
	Sched *sched.Scheduler
	// Cache keeps REST responses by ETag; nil keeps none.
	Cache Cache
	Log   *slog.Logger
	// Transport is for tests: what sends the requests; nil uses the network.
	Transport http.RoundTripper
	// ReadToken is for tests: what reads the token; nil reads gh's.
	ReadToken func() string
	// Now is for tests; time.Now when nil.
	Now func() time.Time
	// SendTimeout is for tests: how long one request may take; 30 seconds
	// when zero.
	SendTimeout time.Duration
}

// DefaultHost is the host gh uses when none is given: GH_HOST, or the one
// gh is logged in to.
func DefaultHost() string {
	h, _ := auth.DefaultHost()
	return h
}

// New returns a client for the host. It reads no token yet: gh-site starts
// without gh being logged in, and says so when a page asks for something.
func New(o Options) (*Client, error) {
	if o.Sched == nil {
		return nil, errors.New("github: no scheduler")
	}
	if o.Log == nil {
		return nil, errors.New("github: no logger")
	}
	if o.Host == "" {
		o.Host = DefaultHost()
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	next := o.Transport
	if next == nil {
		next = http.DefaultTransport
	}
	read := func() string {
		t, _ := auth.TokenForHost(o.Host)
		return t
	}
	if o.ReadToken != nil {
		read = o.ReadToken
	}
	if o.SendTimeout <= 0 {
		o.SendTimeout = sendTimeout
	}
	tr := &transport{next: next, sched: o.Sched, tokens: &tokens{read: read, now: o.Now}, log: o.Log, timeout: o.SendTimeout}
	// The transport puts the token in; go-gh is given a stand-in so it
	// does not look one up itself. No Timeout: it would count the wait for
	// a turn too; the transport times each request out itself.
	// LogIgnoreEnv: GH_DEBUG=api would make go-gh print bodies to stderr.
	opts := api.ClientOptions{Host: o.Host, AuthToken: "set-by-the-transport", Transport: tr, LogIgnoreEnv: true}
	gql, err := api.NewGraphQLClient(opts)
	if err != nil {
		return nil, err
	}
	rest, err := api.NewHTTPClient(opts)
	if err != nil {
		return nil, err
	}
	c := &Client{gql: gql, rest: rest, base: restBase(o.Host), host: o.Host, sched: o.Sched, cache: o.Cache, log: o.Log, now: o.Now}
	tr.scopes = c.setScopes
	c.files = &http.Client{
		Transport:     &fileTransport{next: next, sched: o.Sched, tokens: tr.tokens, host: o.Host, timeout: o.SendTimeout},
		CheckRedirect: c.checkRedirect,
	}
	return c, nil
}

func (c *Client) setScopes(h string) {
	var scopes []string
	for s := range strings.SplitSeq(h, ",") {
		if s = strings.TrimSpace(s); s != "" {
			scopes = append(scopes, s)
		}
	}
	c.mu.Lock()
	c.scopes, c.scopesSeen = scopes, true
	c.mu.Unlock()
}

// projectWritable says whether the token may change Projects: one whose
// scopes are not known is let try.
func (c *Client) projectWritable() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.scopesSeen || slices.Contains(c.scopes, "project")
}

// notificationsWritable says whether the token may change subscriptions.
func (c *Client) notificationsWritable() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.scopesSeen || slices.Contains(c.scopes, "notifications")
}

func restBase(host string) string {
	if host == "github.com" || host == "" {
		return "https://api.github.com/"
	}
	return "https://" + host + "/api/v3/"
}

// Host is the GitHub host the client reads.
func (c *Client) Host() string { return c.host }

// rateLimit is asked for in every query, so the transport learns its cost.
const rateLimitField = `rateLimit { cost remaining limit resetAt }`

func (c *Client) query(ctx context.Context, q string, vars map[string]any, resp any) error {
	return c.gql.DoWithContext(ctx, q, vars, resp)
}

// mutate sends a mutation: one write at a time, the user's.
func (c *Client) mutate(ctx context.Context, q string, vars map[string]any, resp any) error {
	return c.gql.DoWithContext(asWrite(ctx), q, vars, resp)
}

// Viewer returns the user gh is logged in as.
func (c *Client) Viewer(ctx context.Context) (model.Viewer, error) {
	var resp struct {
		Viewer struct {
			Login, Name, AvatarURL string
			Organizations          struct {
				Nodes []struct{ Login string }
			}
		}
	}
	q := `query { viewer { login name avatarUrl organizations(first: 100) { nodes { login } } } ` + rateLimitField + ` }`
	if err := c.query(ctx, q, nil, &resp); err != nil {
		return model.Viewer{}, fmt.Errorf("read the viewer: %w", err)
	}
	v := model.Viewer{Login: resp.Viewer.Login, Name: resp.Viewer.Name, AvatarURL: resp.Viewer.AvatarURL}
	for _, o := range resp.Viewer.Organizations.Nodes {
		v.Orgs = append(v.Orgs, o.Login)
	}
	return v, nil
}

// RateLimit reads both APIs' limits from GET /rate_limit, which spends no
// points, and tells the Scheduler.
func (c *Client) RateLimit(ctx context.Context) error {
	var v struct {
		Resources map[string]struct {
			Limit, Remaining int
			Reset            int64
		}
	}
	if err := c.getJSON(ctx, "rate_limit", &v); err != nil {
		return fmt.Errorf("read the rate limit: %w", err)
	}
	for name, a := range map[string]sched.API{"graphql": sched.GraphQL, "core": sched.REST} {
		if r, ok := v.Resources[name]; ok && r.Limit > 0 {
			c.sched.Observe(a, r.Limit, r.Remaining, time.Unix(r.Reset, 0))
		}
	}
	return nil
}

// getJSON GETs path of the REST API into v. With a cache, it sends the
// ETag it has and takes a 304 as the body it kept.
func (c *Client) getJSON(ctx context.Context, path string, v any) error {
	u := c.base + strings.TrimPrefix(path, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	var kept []byte
	if c.cache != nil {
		if etag, body, ok := c.cache.ETag(u); ok {
			req.Header.Set("If-None-Match", etag)
			kept = body
		}
	}
	resp, err := c.rest.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var body []byte
	switch {
	case resp.StatusCode == http.StatusNotModified && kept != nil:
		body = kept
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		body, err = io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		if err != nil {
			return err
		}
		if etag := resp.Header.Get("ETag"); etag != "" && c.cache != nil {
			if err := c.cache.PutETag(u, etag, body); err != nil {
				c.log.Warn("keep a response by its ETag", "err", err.Error())
			}
		}
	default:
		var e struct{ Message string }
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		_ = json.Unmarshal(b, &e)
		return &HTTPError{Status: resp.StatusCode, Message: e.Message}
	}
	return json.Unmarshal(body, v)
}
