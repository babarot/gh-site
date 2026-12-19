package github

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/babarot/gh-site/internal/model"
)

// MaxNotifications is the most notifications read: two pages of 50.
const MaxNotifications = 100

// DefaultPollInterval is how often notifications are read when GitHub does
// not say.
const DefaultPollInterval = 60 * time.Second

// NotificationsPage is what a read of the notifications gave.
type NotificationsPage struct {
	Inbox model.Inbox
	// NotModified is set when GitHub said nothing changed since the ETag
	// sent: Inbox is empty then.
	NotModified bool
	// PollInterval is how long GitHub asks to wait before reading again.
	PollInterval time.Duration
}

type notificationJSON struct {
	ID        string    `json:"id"`
	Reason    string    `json:"reason"`
	Unread    bool      `json:"unread"`
	UpdatedAt time.Time `json:"updated_at"`
	Subject   struct {
		Title string `json:"title"`
		URL   string `json:"url"`
		Type  string `json:"type"`
	} `json:"subject"`
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
}

// subjectNumber is the number at the end of an issue's or pull request's
// API URL.
var subjectNumber = regexp.MustCompile(`/(?:issues|pulls)/(\d+)$`)

// Notifications reads the user's notifications, read and unread, newest
// first, up to MaxNotifications. With etag, the ETag of the last read,
// GitHub answers 304 when nothing changed, which spends no points. (It does
// not for If-Modified-Since, which its documentation names.)
func (c *Client) Notifications(ctx context.Context, etag string) (NotificationsPage, error) {
	out := NotificationsPage{PollInterval: DefaultPollInterval, Inbox: model.Inbox{Notifications: []model.Notification{}}}
	for page := 1; len(out.Inbox.Notifications) < MaxNotifications; page++ {
		u := fmt.Sprintf("%snotifications?all=true&per_page=50&page=%d", c.base, page)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return NotificationsPage{}, err
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		if page == 1 && etag != "" {
			req.Header.Set("If-None-Match", etag)
		}
		resp, err := c.rest.Do(req)
		if err != nil {
			return NotificationsPage{}, fmt.Errorf("read notifications: %w", err)
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if err != nil {
			return NotificationsPage{}, fmt.Errorf("read notifications: %w", err)
		}
		if page == 1 {
			if n, err := strconv.Atoi(resp.Header.Get("X-Poll-Interval")); err == nil && n > 0 {
				out.PollInterval = time.Duration(n) * time.Second
			}
			out.Inbox.ETag = resp.Header.Get("ETag")
			if resp.StatusCode == http.StatusNotModified {
				out.NotModified = true
				out.Inbox.ETag = etag
				return out, nil
			}
		}
		if resp.StatusCode >= 300 {
			var e struct{ Message string }
			_ = json.Unmarshal(body, &e)
			return NotificationsPage{}, fmt.Errorf("read notifications: %w", &HTTPError{Status: resp.StatusCode, Message: e.Message})
		}
		var ns []notificationJSON
		if err := json.Unmarshal(body, &ns); err != nil {
			return NotificationsPage{}, fmt.Errorf("read notifications: %w", err)
		}
		for _, n := range ns {
			if len(out.Inbox.Notifications) == MaxNotifications {
				out.Inbox.More = true
				break
			}
			m := model.Notification{ID: n.ID, Reason: n.Reason, Unread: n.Unread, UpdatedAt: n.UpdatedAt,
				Repo: n.Repository.FullName, Kind: n.Subject.Type, Title: n.Subject.Title}
			if n.Subject.Type == "Issue" || n.Subject.Type == "PullRequest" {
				if mm := subjectNumber.FindStringSubmatch(n.Subject.URL); mm != nil {
					m.Number, _ = strconv.Atoi(mm[1])
				}
			}
			out.Inbox.Notifications = append(out.Inbox.Notifications, m)
		}
		if !strings.Contains(resp.Header.Get("Link"), `rel="next"`) {
			break
		}
		if len(out.Inbox.Notifications) == MaxNotifications {
			out.Inbox.More = true
		}
	}
	return out, nil
}

// SubjectStates reads the state (OPEN, CLOSED, MERGED) of the issues and
// pull requests named owner/name#number, in one query. One not found is
// left out.
func (c *Client) SubjectStates(ctx context.Context, keys []string) (map[string]string, error) {
	out := map[string]string{}
	if len(keys) == 0 {
		return out, nil
	}
	var b strings.Builder
	b.WriteString("query {")
	for i, k := range keys {
		repo, num, ok := strings.Cut(k, "#")
		owner, name, ok2 := strings.Cut(repo, "/")
		n, err := strconv.Atoi(num)
		if !ok || !ok2 || err != nil {
			return nil, fmt.Errorf("subject states: %q is not owner/name#number", k)
		}
		fmt.Fprintf(&b, ` s%d: repository(owner: %s, name: %s) { issueOrPullRequest(number: %d) { ... on Issue { state } ... on PullRequest { state } } }`,
			i, strconv.Quote(owner), strconv.Quote(name), n)
	}
	b.WriteString(" " + rateLimitField + " }")
	var resp map[string]*struct {
		IssueOrPullRequest *struct{ State string }
	}
	// a repository gone or not readable fails its part only: the rest is
	// still answered
	err := c.query(ctx, b.String(), nil, &resp)
	if err != nil && resp == nil {
		return nil, fmt.Errorf("subject states: %w", err)
	}
	for i, k := range keys {
		if r := resp[fmt.Sprintf("s%d", i)]; r != nil && r.IssueOrPullRequest != nil {
			out[k] = r.IssueOrPullRequest.State
		}
	}
	return out, nil
}

// MarkRead marks the notification thread id read.
func (c *Client) MarkRead(ctx context.Context, id string) error {
	return c.send(ctx, http.MethodPatch, "notifications/threads/"+url.PathEscape(id), nil)
}

// MarkDone marks the notification thread id done: it leaves the inbox.
func (c *Client) MarkDone(ctx context.Context, id string) error {
	return c.send(ctx, http.MethodDelete, "notifications/threads/"+url.PathEscape(id), nil)
}

// MarkAllRead marks every notification updated up to at read.
func (c *Client) MarkAllRead(ctx context.Context, at time.Time) error {
	return c.send(ctx, http.MethodPut, "notifications", map[string]any{"last_read_at": at.UTC().Format(time.RFC3339), "read": true})
}

// send sends a REST request that answers nothing to read, with body as
// JSON when not nil.
func (c *Client) send(ctx context.Context, method, path string, body any) error {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = strings.NewReader(string(b))
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, r)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.rest.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		var e struct{ Message string }
		_ = json.Unmarshal(b, &e)
		return &HTTPError{Status: resp.StatusCode, Message: e.Message}
	}
	return nil
}
