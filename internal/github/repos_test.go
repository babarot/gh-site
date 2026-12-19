package github

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/babarot/gh-site/internal/sched"
)

// The repositories and people here are made up.
func TestCards(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, _ *http.Request, _ string) {
		_, _ = io.WriteString(w, `{"data":{
"c0":{"issues":{"totalCount":4},"pullRequests":{"totalCount":2}},
"s0":{"nodes":[{"__typename":"PullRequest","id":"PR_1","number":7,"title":"Add a timeout","state":"OPEN","isDraft":false,
  "createdAt":"2030-01-01T00:00:00Z","updatedAt":"2030-01-02T00:00:00Z","repository":{"nameWithOwner":"octo-org/tool"},"author":{"login":"octocat"},
  "labels":{"nodes":[]},"assignees":{"nodes":[]},"comments":{"totalCount":0}}]},
"c1":null,"s1":{"nodes":[]},
"rateLimit":{"cost":1,"remaining":4000,"limit":5000,"resetAt":"2030-01-01T00:00:00Z"}},
"errors":[{"type":"NOT_FOUND","path":["c1"],"message":"Could not resolve to a Repository with the name 'octo-org/gone'."}]}`)
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	cards, cost, err := c.Cards(context.Background(), []string{"octo-org/tool", "octo-org/gone"}, 3)
	if err != nil {
		t.Fatal(err)
	}
	if cost != 1 || len(cards) != 2 {
		t.Fatalf("cost %d, %d cards", cost, len(cards))
	}
	if c0 := cards[0]; !c0.Found || c0.Issues != 4 || c0.PRs != 2 || len(c0.Items) != 1 || c0.Items[0].Number != 7 {
		t.Errorf("card 0 %+v", c0)
	}
	if c1 := cards[1]; c1.Found || c1.Repo != "octo-org/gone" {
		t.Errorf("card 1 %+v", c1)
	}
	var req gqlRequest
	if err := json.Unmarshal([]byte(g.bodies[0]), &req); err != nil {
		t.Fatal(err)
	}
	if req.Variables["o1"] != "octo-org" || req.Variables["r1"] != "gone" || req.Variables["q0"] != "repo:octo-org/tool is:open sort:updated-desc" || req.Variables["n"] != float64(3) {
		t.Errorf("variables %v", req.Variables)
	}
	// One query for every card
	if g.count() != 1 || !strings.Contains(req.Query, "c1: repository") {
		t.Errorf("%d requests: %s", g.count(), req.Query)
	}
	if _, _, err := c.Cards(context.Background(), []string{"no-slash"}, 3); err == nil {
		t.Error("a name without owner")
	}
}

func TestCardsFailOnOtherErrors(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, _ *http.Request, _ string) {
		_, _ = io.WriteString(w, `{"data":null,"errors":[{"type":"INTERNAL","message":"Something went wrong"}]}`)
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	if _, _, err := c.Cards(context.Background(), []string{"octo-org/tool"}, 3); err == nil {
		t.Error("no error")
	}
}

func TestReposAndContributed(t *testing.T) {
	g := newGitHub(t, func(n int, w http.ResponseWriter, _ *http.Request, body string) {
		if strings.Contains(body, "contributionsCollection") {
			_, _ = io.WriteString(w, `{"data":{"viewer":{"contributionsCollection":{"commitContributionsByRepository":[{"repository":{"nameWithOwner":"octo-org/tool"}}]}}}}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":{"viewer":{"repositories":{"totalCount":101,"pageInfo":{"hasNextPage":true,"endCursor":"Y3Vyc29yOjEwMA=="},
"nodes":[{"id":"R_1","nameWithOwner":"octo-org/tool","description":"A tool","isPrivate":true,"isArchived":false,"isFork":false,"pushedAt":"2030-01-01T00:00:00Z"},
{"id":"R_2","nameWithOwner":"octocat/empty","description":"","isPrivate":false,"isArchived":true,"isFork":true,"pushedAt":null}]}}}}`)
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	p, err := c.Repos(context.Background(), "")
	if err != nil || p.Total != 101 || p.Next == "" || len(p.Repos) != 2 || !p.Repos[0].Private || !p.Repos[1].Archived || !p.Repos[1].PushedAt.IsZero() {
		t.Errorf("page %+v, %v", p, err)
	}
	got, err := c.Contributed(context.Background())
	if err != nil || len(got) != 1 || got[0] != "octo-org/tool" {
		t.Errorf("contributed %v, %v", got, err)
	}
}
