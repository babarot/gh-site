package github

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/babarot/gh-site/internal/sched"
)

// A made-up issue, in the shape GitHub answers.
const issueObj = `{"__typename":"Issue","id":"I_1","number":12,"title":"Crash on start",
"state":"CLOSED","stateReason":"COMPLETED","createdAt":"2030-01-01T00:00:00Z","updatedAt":"2030-01-05T00:00:00Z",
"repository":{"nameWithOwner":"octo-org/tool"},"author":{"login":"octocat"},"bodyHTML":"<p>It crashes.</p>",
"labels":{"nodes":[{"name":"bug","color":"d73a4a"}]},"assignees":{"nodes":[{"login":"hubot"}]},"comments":{"totalCount":1},
"milestone":{"title":"v1.0"},"issueType":{"name":"Bug","color":"RED"},
"viewerSubscription":"SUBSCRIBED","viewerCanSubscribe":true,"participants":{"totalCount":3,"nodes":[{"login":"octocat"},{"login":"hubot"}]},
"closedByPullRequestsReferences":{"nodes":[{"__typename":"PullRequest","id":"PR_9","number":9,"title":"Fix the crash","state":"MERGED","repository":{"nameWithOwner":"octo-org/tool"}}]},
"parent":{"number":3,"title":"Stability","state":"OPEN","repository":{"nameWithOwner":"octo-org/tool"}},
"subIssuesSummary":{"total":3,"completed":1},
"subIssues":{"nodes":[{"number":13,"title":"Log the crash","state":"CLOSED","repository":{"nameWithOwner":"octo-org/tool"}}]},
"projectItems":{"nodes":[{"isArchived":false,"project":{"title":"Roadmap","number":1,"url":"https://github.com/orgs/octo-org/projects/1"},
  "fieldValues":{"nodes":[{"__typename":"ProjectV2ItemFieldTextValue","text":"Crash on start","field":{"name":"Title"}},
  {"__typename":"ProjectV2ItemFieldSingleSelectValue","name":"Done","color":"GREEN","field":{"name":"Status"}},
  {"__typename":"ProjectV2ItemFieldNumberValue","number":3,"field":{"name":"Estimate"}},
  {"__typename":"ProjectV2ItemFieldRepositoryValue"}]}},
  {"isArchived":true,"project":{"title":"Old","number":2,"url":""},"fieldValues":{"nodes":[]}}]},
"timelineItems":{"totalCount":60,"pageInfo":{"hasPreviousPage":true,"startCursor":"Y3Vyc29y"},"nodes":[
 {"__typename":"IssueComment","id":"IC_1","createdAt":"2030-01-02T00:00:00Z","author":{"login":"hubot"},"bodyHTML":"<p>Same here.</p>","lastEditedAt":"2030-01-02T01:00:00Z","authorAssociation":"MEMBER"},
 {"__typename":"LabeledEvent","id":"LE_1","createdAt":"2030-01-02T00:00:00Z","actor":{"login":"octocat"},"label":{"name":"bug","color":"d73a4a"}},
 {"__typename":"CrossReferencedEvent","id":"CR_1","createdAt":"2030-01-03T00:00:00Z","actor":{"login":"hubot"},"willCloseTarget":true,
  "source":{"__typename":"PullRequest","number":14,"title":"Fix the crash","state":"MERGED","isDraft":false,"repository":{"nameWithOwner":"octo-org/tool"}}},
 {"__typename":"ClosedEvent","id":"CE_1","createdAt":"2030-01-04T00:00:00Z","actor":{"login":"hubot"},"stateReason":"COMPLETED",
  "closer":{"__typename":"PullRequest","number":14,"title":"Fix the crash","state":"MERGED","repository":{"nameWithOwner":"octo-org/tool"}}},
 {"__typename":"RenamedTitleEvent","id":"RT_1","createdAt":"2030-01-04T00:00:00Z","actor":{"login":"octocat"},"previousTitle":"Crash","currentTitle":"Crash on start"}
]}}`

const issueJSON = `{"data":{"repository":{"issueOrPullRequest":` + issueObj + `},"rateLimit":{"cost":1,"remaining":4999,"limit":5000,"resetAt":"2030-01-01T00:00:00Z"}}}`

func TestIssue(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, _ *http.Request, _ string) {
		_, _ = io.WriteString(w, issueJSON)
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	is, err := c.Issue(context.Background(), "octo-org/tool", 12)
	if err != nil {
		t.Fatal(err)
	}
	if is.Number != 12 || is.PR || is.StateReason != "COMPLETED" || is.Milestone != "v1.0" || is.Type != "Bug" || is.BodyHTML != "<p>It crashes.</p>" {
		t.Errorf("issue %+v", is)
	}
	if f := is.Following; f.Subscription != "SUBSCRIBED" || !f.CanSubscribe || f.ParticipantCount != 3 || len(f.Participants) != 2 ||
		len(f.Linked) != 1 || !f.Linked[0].PR || f.Linked[0].Number != 9 || f.Linked[0].State != "MERGED" {
		t.Errorf("following %+v", f)
	}
	if is.Parent == nil || is.Parent.Number != 3 || len(is.SubIssues) != 1 || is.SubTotal != 3 || is.SubDone != 1 {
		t.Errorf("parent %+v, subs %+v", is.Parent, is.SubIssues)
	}
	// the archived item and the Title field are left out
	if len(is.Projects) != 1 || len(is.Projects[0].Fields) != 2 || is.Projects[0].Fields[0].Value != "Done" || is.Projects[0].Fields[1].Value != "3" || is.ProjectsUnread {
		t.Errorf("projects %+v", is.Projects)
	}
	tl := is.Timeline
	if tl.Total != 60 || tl.Before != "Y3Vyc29y" || len(tl.Events) != 5 {
		t.Fatalf("timeline %+v", tl)
	}
	if e := tl.Events[0]; e.Actor != "hubot" || !e.Edited || e.Association != "MEMBER" || e.BodyHTML == "" {
		t.Errorf("comment %+v", e)
	}
	if e := tl.Events[2]; e.Ref == nil || !e.Ref.PR || e.Ref.Number != 14 || !e.WillClose {
		t.Errorf("reference %+v", e)
	}
	if e := tl.Events[3]; e.Ref == nil || e.Reason != "COMPLETED" {
		t.Errorf("closed %+v", e)
	}
	if e := tl.Events[4]; e.From != "Crash" || e.To != "Crash on start" {
		t.Errorf("renamed %+v", e)
	}
	if !strings.Contains(g.bodies[0], "projectItems") || !strings.Contains(g.bodies[0], "rateLimit") {
		t.Error("asked without the projects or the cost")
	}
}

func TestIssueWithoutTheProjectScope(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, _ *http.Request, body string) {
		if strings.Contains(body, "projectItems") {
			_, _ = io.WriteString(w, `{"data":null,"errors":[{"type":"INSUFFICIENT_SCOPES","message":"Your token has not been granted the required scopes"}]}`)
			return
		}
		_, _ = io.WriteString(w, issueJSON)
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	for range 2 {
		is, err := c.Issue(context.Background(), "octo-org/tool", 12)
		if err != nil || !is.ProjectsUnread || is.Projects != nil {
			t.Fatalf("issue: %v, %+v", err, is.Projects)
		}
	}
	// the second time it did not ask for the projects at all
	if g.count() != 3 {
		t.Errorf("%d requests", g.count())
	}
}

func TestIssueThatIsAPullRequestOrMissing(t *testing.T) {
	g := newGitHub(t, func(n int, w http.ResponseWriter, _ *http.Request, _ string) {
		if n == 1 {
			_, _ = io.WriteString(w, `{"data":{"repository":{"issueOrPullRequest":{"__typename":"PullRequest","id":"PR_1","number":14,"title":"Fix","state":"OPEN","isDraft":true,"repository":{"nameWithOwner":"octo-org/tool"}}}}}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":{"repository":{"issueOrPullRequest":null}},"errors":[{"type":"NOT_FOUND","message":"Could not resolve"}]}`)
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	is, err := c.Issue(context.Background(), "octo-org/tool", 14)
	if err != nil || !is.PR || !is.Draft {
		t.Errorf("pull request %+v, %v", is, err)
	}
	if _, err := c.Issue(context.Background(), "octo-org/tool", 99); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing: %v", err)
	}
}
