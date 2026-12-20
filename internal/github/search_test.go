package github

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/babarot/gh-site/internal/sched"
)

// The repositories and people here are made up.
const searchBody = `{"data":{"search":{"issueCount":2,"pageInfo":{"hasNextPage":true,"endCursor":"Y3Vyc29yOjMw"},"nodes":[
{"__typename":"PullRequest","id":"PR_1","number":7,"title":"Add a timeout","state":"OPEN","isDraft":true,"url":"https://github.com/octo-org/tool/pull/7",
 "createdAt":"2030-01-01T00:00:00Z","updatedAt":"2030-01-02T00:00:00Z","repository":{"nameWithOwner":"octo-org/tool"},"author":{"login":"hubot","avatarUrl":"https://avatars.githubusercontent.com/in/1?s=80&v=4"},
 "labels":{"nodes":[{"name":"bug","color":"d73a4a"}]},"assignees":{"nodes":[{"login":"hubot"}]},"comments":{"totalCount":3}},
{"__typename":"Issue","id":"I_2","number":8,"title":"Crash on start","state":"CLOSED","url":"https://github.com/octo-org/tool/issues/8",
 "createdAt":"2030-01-01T00:00:00Z","updatedAt":"2030-01-01T12:00:00Z","repository":{"nameWithOwner":"octo-org/tool"},"author":null,
 "labels":{"nodes":[]},"assignees":{"nodes":[]},"comments":{"totalCount":0}},
{}
]},"rateLimit":{"cost":1,"remaining":4000,"limit":5000,"resetAt":"2030-01-01T00:00:00Z"}}}`

type gqlRequest struct {
	Query     string
	Variables map[string]any
}

func TestSearch(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, _ *http.Request, _ string) {
		_, _ = io.WriteString(w, searchBody)
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	p, err := c.Search(context.Background(), "is:open involves:@me", "")
	if err != nil {
		t.Fatal(err)
	}
	var req gqlRequest
	if err := json.Unmarshal([]byte(g.bodies[0]), &req); err != nil {
		t.Fatal(err)
	}
	if req.Variables["q"] != "is:open involves:@me sort:updated-desc" || req.Variables["after"] != nil || req.Variables["first"] != float64(PageSize) {
		t.Errorf("variables %v", req.Variables)
	}
	if !strings.Contains(req.Query, "rateLimit") {
		t.Error("the search does not ask for its cost")
	}
	if p.Total != 2 || p.Next != "Y3Vyc29yOjMw" || p.Cost != 1 || len(p.Items) != 2 {
		t.Fatalf("page %+v", p)
	}
	pr, issue := p.Items[0], p.Items[1]
	if !pr.PR || !pr.Draft || pr.Repo != "octo-org/tool" || pr.Number != 7 || pr.Author != "hubot" ||
		pr.AuthorAvatarURL != "https://avatars.githubusercontent.com/in/1?s=80&v=4" ||
		len(pr.Labels) != 1 || pr.Labels[0].Color != "d73a4a" || pr.Assignees[0] != "hubot" || pr.Comments != 3 ||
		!pr.UpdatedAt.Equal(time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("pull request %+v", pr)
	}
	if issue.PR || issue.State != "CLOSED" || issue.Author != "" || issue.AuthorAvatarURL != "" {
		t.Errorf("issue %+v", issue)
	}

	if _, err := c.Search(context.Background(), "is:open", "Y3Vyc29yOjMw"); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(g.bodies[1]), &req); err != nil {
		t.Fatal(err)
	}
	if req.Variables["after"] != "Y3Vyc29yOjMw" {
		t.Errorf("the second page went after %v", req.Variables["after"])
	}
}

func TestPRStatuses(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, _ *http.Request, _ string) {
		_, _ = io.WriteString(w, `{"data":{"nodes":[
{"id":"PR_1","headRefOid":"abc","reviewDecision":"APPROVED","mergeable":"MERGEABLE","additions":25,"deletions":1,"commits":{"nodes":[{"commit":{"statusCheckRollup":{"state":"FAILURE"}}}]}},
{"id":"PR_2","headRefOid":"def","reviewDecision":null,"mergeable":"UNKNOWN","commits":{"nodes":[{"commit":{"statusCheckRollup":null}}]}},
null],"rateLimit":{"cost":1,"remaining":4000,"limit":5000,"resetAt":"2030-01-01T00:00:00Z"}}}`)
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	st, err := c.PRStatuses(context.Background(), []string{"PR_1", "PR_2", "PR_gone"})
	if err != nil {
		t.Fatal(err)
	}
	if len(st) != 2 || st[0].Checks != "FAILURE" || st[0].Review != "APPROVED" || st[0].HeadOID != "abc" || st[0].Additions != 25 || st[0].Deletions != 1 || st[1].Checks != "" || st[1].Review != "" {
		t.Errorf("statuses %+v", st)
	}
	if _, err := c.PRStatuses(context.Background(), make([]string, MaxStatuses+1)); err == nil || g.count() != 1 {
		t.Errorf("too many at once: %v, %d requests", err, g.count())
	}
}

func TestCounts(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, _ *http.Request, _ string) {
		_, _ = io.WriteString(w, `{"data":{"c0":{"issueCount":12},"c1":{"issueCount":0},"rateLimit":{"cost":1,"remaining":4000,"limit":5000,"resetAt":"2030-01-01T00:00:00Z"}}}`)
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	n, err := c.Counts(context.Background(), []string{"is:open review-requested:@me", "is:open author:@me"})
	if err != nil {
		t.Fatal(err)
	}
	if len(n) != 2 || n[0] != 12 || n[1] != 0 {
		t.Errorf("counts %v", n)
	}
	var req gqlRequest
	if err := json.Unmarshal([]byte(g.bodies[0]), &req); err != nil {
		t.Fatal(err)
	}
	if req.Variables["q1"] != "is:open author:@me" || !strings.Contains(req.Query, "first: 0") || !strings.Contains(req.Query, "rateLimit") {
		t.Errorf("query %s, variables %v", req.Query, req.Variables)
	}
	if _, err := c.Counts(context.Background(), make([]string, MaxCounts+1)); err == nil || g.count() != 1 {
		t.Errorf("too many at once: %v, %d requests", err, g.count())
	}
}
