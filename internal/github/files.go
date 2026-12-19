package github

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/babarot/gh-site/internal/sched"
)

// MaxFile is the largest file File reads.
const MaxFile = 10 << 20

// ErrNotAllowed is returned by File for a URL off GitHub's hosts, or a file
// that is not an image.
var ErrNotAllowed = errors.New("not an image on GitHub's hosts")

// fileHosts are where the images in an issue or pull request are, on
// github.com.
var fileHosts = []string{
	"github.com",
	"private-user-images.githubusercontent.com",
	"user-images.githubusercontent.com",
	"avatars.githubusercontent.com",
	"camo.githubusercontent.com",
	"raw.githubusercontent.com",
	"github.githubassets.com",
}

// redirectHosts are where GitHub sends a request for a file on to, and
// only that way: an attachment at github.com/user-attachments may be
// stored on S3. A URL on them is not fetched by itself.
var redirectHosts = []string{
	"github-production-user-asset-6210df.s3.amazonaws.com",
	"github-production-repository-file-5c1aeb.s3.amazonaws.com",
	"objects.githubusercontent.com",
}

// imageTypes are the types File returns. SVG is among them for the badges
// that come through camo; the server keeps it from running as a page.
var imageTypes = []string{"image/png", "image/jpeg", "image/gif", "image/webp", "image/avif", "image/svg+xml"}

// AllowedFile says whether File would fetch u.
func (c *Client) AllowedFile(u *url.URL) bool {
	if u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	h := strings.ToLower(u.Hostname())
	if h == strings.ToLower(c.host) {
		return true
	}
	return c.host == "github.com" && slices.Contains(fileHosts, h)
}

func (c *Client) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("too many redirects")
	}
	u := req.URL
	if c.AllowedFile(u) {
		return nil
	}
	if c.host == "github.com" && u.Scheme == "https" && u.User == nil && u.Port() == "" && slices.Contains(redirectHosts, strings.ToLower(u.Hostname())) {
		return nil
	}
	return fmt.Errorf("%w: a redirect to %s", ErrNotAllowed, u.Host)
}

// File is an image read from GitHub.
type File struct {
	Body []byte
	// Type is its media type, one of imageTypes.
	Type string
}

// File reads an image from GitHub's hosts, following redirects that stay
// on them. The token goes only to the GitHub host itself: an attachment at
// github.com/user-attachments needs it, and no other host may see it.
func (c *Client) File(ctx context.Context, raw string) (File, error) {
	u, err := url.Parse(raw)
	if err != nil || !c.AllowedFile(u) {
		return File{}, ErrNotAllowed
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return File{}, err
	}
	req.Header.Set("Accept", strings.Join(imageTypes, ", "))
	resp, err := c.files.Do(req)
	if err != nil {
		return File{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return File{}, &HTTPError{Status: resp.StatusCode}
	}
	t, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if !slices.Contains(imageTypes, t) {
		return File{}, fmt.Errorf("%w: %s", ErrNotAllowed, t)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, MaxFile+1))
	if err != nil {
		return File{}, err
	}
	if len(b) > MaxFile {
		return File{}, fmt.Errorf("%w: larger than %d bytes", ErrNotAllowed, MaxFile)
	}
	return File{Body: b, Type: t}, nil
}

// fileTransport sends each hop of a file's request: it waits for a turn
// among the files, and puts the token in only for the GitHub host.
type fileTransport struct {
	next    http.RoundTripper
	sched   *sched.Scheduler
	tokens  *tokens
	host    string
	timeout time.Duration
}

func (t *fileTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	done, err := t.sched.Wait(req.Context(), sched.Request{API: sched.Files, Priority: sched.PriorityOf(req.Context())})
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(req.Context(), t.timeout)
	r := req.Clone(ctx)
	r.Header.Del("Authorization")
	if strings.EqualFold(r.URL.Hostname(), t.host) {
		tok, err := t.tokens.get()
		if err != nil {
			cancel()
			done(sched.Result{})
			return nil, err
		}
		r.Header.Set("Authorization", "token "+tok)
	}
	resp, err := t.next.RoundTrip(r)
	if err != nil {
		cancel()
		done(sched.Result{})
		return nil, err
	}
	res := sched.Result{}
	if resp.StatusCode == http.StatusTooManyRequests {
		res.Secondary, res.RetryAfter = true, retryAfter(resp.Header)
	}
	done(res)
	resp.Body = cancelOnClose{resp.Body, cancel}
	return resp, nil
}
