package github

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/babarot/gh-site/internal/sched"
)

var pullJSON = `{"data":{"repository":{
  "mergeCommitAllowed":true,"squashMergeAllowed":true,"rebaseMergeAllowed":false,"autoMergeAllowed":true,
  "viewerDefaultMergeMethod":"SQUASH","viewerPermission":"WRITE",
  "pullRequest":{
  "viewerDidAuthor":true,"viewerCanUpdate":true,"viewerCanReact":true,"viewerCanEnableAutoMerge":false,"viewerCanDisableAutoMerge":true,
  "viewerLatestReview":{"state":"COMMENTED"},"viewerSubscription":"UNSUBSCRIBED","viewerCanSubscribe":true,
  "participants":{"totalCount":1,"nodes":[{"login":"octocat"}]},
  "closingIssuesReferences":{"nodes":[{"__typename":"Issue","id":"I_3","number":3,"title":"Stability","state":"OPEN","repository":{"nameWithOwner":"octo-org/tool"}}]},"autoMergeRequest":{"mergeMethod":"SQUASH","enabledBy":{"login":"octocat"}},
  "id":"PR_1","number":7,"title":"Add a timeout","state":"MERGED","isDraft":false,"createdAt":"2030-01-01T00:00:00Z","updatedAt":"2030-01-02T00:00:00Z",
  "repository":{"nameWithOwner":"octo-org/tool"},"author":{"login":"octocat"},"labels":{"nodes":[]},"assignees":{"nodes":[]},"comments":{"totalCount":1},
  "bodyHTML":"<p>Waits.</p>","milestone":null,"baseRefName":"main","baseRefOid":"` + baseB + `","headRefName":"timeout","headRefOid":"` + headA + `",
  "headRepository":{"nameWithOwner":"octocat/tool"},"merged":true,"mergedAt":"2030-01-02T00:00:00Z","mergedBy":{"login":"hubot"},
  "mergeCommit":{"oid":"m","parents":{"totalCount":2,"nodes":[{"oid":"` + baseP + `"},{"oid":"` + headA + `"}]}},
  "mergeable":"UNKNOWN","mergeStateStatus":"UNKNOWN","reviewDecision":"APPROVED","additions":3,"deletions":1,"changedFiles":2,"commits":{"totalCount":2},
  "statusCheckRollup":{"state":"SUCCESS","contexts":{"totalCount":2,"nodes":[
    {"__typename":"CheckRun","name":"test","status":"COMPLETED","conclusion":"SUCCESS","detailsUrl":"https://github.com/x","isRequired":true,"checkSuite":{"workflowRun":{"workflow":{"name":"CI"}}}},
    {"__typename":"StatusContext","context":"ci/legacy","state":"SUCCESS","targetUrl":"https://example.com","description":"ok","isRequired":false}]}},
  "reviewRequests":{"nodes":[{"requestedReviewer":{"__typename":"Team","slug":"core","avatarUrl":"https://avatars.githubusercontent.com/t/1?s=80&v=4"}},{"requestedReviewer":{"__typename":"User","login":"monalisa"}}]},
  "latestOpinionatedReviews":{"nodes":[{"state":"APPROVED","author":{"login":"hubot","avatarUrl":"https://avatars.githubusercontent.com/in/1?s=80&v=4"}},{"state":"CHANGES_REQUESTED","author":{"login":"monalisa"}}]},
  "reactionGroups":[],
  "timelineItems":{"totalCount":3,"pageInfo":{"hasPreviousPage":false,"startCursor":"c"},"nodes":[
    {"__typename":"PullRequestCommit","id":"PRC_1","commit":{"abbreviatedOid":"abc1234","messageHeadline":"Wait less","url":"https://github.com/octo-org/tool/commit/abc1234","committedDate":"2030-01-01T01:00:00Z","author":{"name":"Octo Cat","user":{"login":"octocat"}}}},
    {"__typename":"PullRequestReview","id":"R_1","createdAt":"2030-01-01T02:00:00Z","author":{"login":"hubot","avatarUrl":"https://avatars.githubusercontent.com/in/1?s=80&v=4"},"bodyHTML":"","state":"APPROVED","comments":{"totalCount":2},"reactionGroups":[]},
    {"__typename":"HeadRefForcePushedEvent","id":"F_1","createdAt":"2030-01-01T03:00:00Z","actor":{"login":"octocat"},"beforeCommit":{"abbreviatedOid":"1111111"},"afterCommit":{"abbreviatedOid":"2222222"}}]}
}},"rateLimit":{"cost":1}}}`

var (
	headA = strings.Repeat("a", 40)
	baseP = strings.Repeat("p", 40)
	baseB = strings.Repeat("c", 40)
)

func TestPull(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, _ *http.Request, _ string) { _, _ = io.WriteString(w, pullJSON) })
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	p, err := c.Pull(context.Background(), "octo-org/tool", 7)
	if err != nil {
		t.Fatal(err)
	}
	if f := p.Following; f.Subscription != "UNSUBSCRIBED" || len(f.Linked) != 1 || f.Linked[0].PR || f.Linked[0].Number != 3 {
		t.Errorf("following %+v", f)
	}
	// merged by a merge commit: its first parent is the base to compare
	if p.DiffBase != baseP || p.HeadOID != headA || !p.Merged || p.MergedBy != "hubot" || p.HeadRepo != "octocat/tool" || !p.PR {
		t.Errorf("%+v", p)
	}
	if len(p.Checks.Runs) != 2 || p.Checks.Runs[0].Workflow != "CI" || !p.Checks.Runs[0].Required || p.Checks.Runs[1].Name != "ci/legacy" || p.Checks.Runs[1].Conclusion != "SUCCESS" {
		t.Errorf("checks %+v", p.Checks)
	}
	// monalisa was asked again after reviewing
	// a team's picture comes with it: its slug would name a user; and a
	// bot's, which its login does not find
	want := "[{hubot false APPROVED https://avatars.githubusercontent.com/in/1?s=80&v=4} {monalisa false REQUESTED } {core true REQUESTED https://avatars.githubusercontent.com/t/1?s=80&v=4}]"
	if got := fmt.Sprint(p.Reviewers); got != want {
		t.Errorf("reviewers %s", got)
	}
	ev := p.Timeline.Events
	if len(ev) != 3 || ev[0].Actor != "octocat" || ev[0].Commit != "abc1234" || ev[1].State != "APPROVED" || ev[1].Threads != 2 || ev[2].From != "1111111" || ev[2].To != "2222222" {
		t.Errorf("events %+v", ev)
	}
	if ev[0].CommitURL != "https://github.com/octo-org/tool/commit/abc1234" {
		t.Errorf("commit's page %q", ev[0].CommitURL)
	}
	if ev[1].ActorAvatarURL != "https://avatars.githubusercontent.com/in/1?s=80&v=4" || ev[2].ActorAvatarURL != "" {
		t.Errorf("pictures of the events' actors %q %q", ev[1].ActorAvatarURL, ev[2].ActorAvatarURL)
	}
	if fmt.Sprint(p.MergeMethods) != "[MERGE SQUASH]" || p.DefaultMethod != "SQUASH" || !p.AutoMergeAllowed || !p.Mine ||
		p.ViewerReview != "COMMENTED" || p.AutoMerge == nil || p.AutoMerge.By != "octocat" {
		t.Errorf("merging %+v", p)
	}
	if c := p.Can; !c.Merge || !c.Update || !c.React || c.Close || c.EnableAutoMerge || !c.DisableAutoMerge {
		t.Errorf("can %+v", c)
	}
	if b := g.bodies[0]; !strings.Contains(b, "rateLimit") || strings.Contains(b, "TIMELINE") || !strings.Contains(b, "... on Bot { avatarUrl") {
		t.Errorf("query %s", b)
	}
}

func TestPullDiffBaseWhenSquashed(t *testing.T) {
	body := strings.Replace(pullJSON, `"totalCount":2,"nodes":[{"oid":"`+baseP+`"},{"oid":"`+headA+`"}]`, `"totalCount":1,"nodes":[{"oid":"`+baseP+`"}]`, 1)
	g := newGitHub(t, func(_ int, w http.ResponseWriter, _ *http.Request, _ string) { _, _ = io.WriteString(w, body) })
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	p, err := c.Pull(context.Background(), "octo-org/tool", 7)
	if err != nil || p.DiffBase != baseB {
		t.Errorf("%q %v", p.DiffBase, err)
	}
}

func TestDiffAsksByTheCommit(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, r *http.Request, _ string) {
		_, _ = io.WriteString(w, "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-x\n+y\n")
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	files, err := c.Diff(context.Background(), "octo-org/tool", "release/1.0", headA)
	if err != nil || len(files) != 1 || files[0].Path != "a.go" {
		t.Fatalf("%+v %v", files, err)
	}
	r := g.seen[0]
	if r.URL.Path != "/repos/octo-org/tool/compare/release/1.0..."+headA || r.Header.Get("Accept") != "application/vnd.github.diff" {
		t.Errorf("%s %s", r.URL.Path, r.Header.Get("Accept"))
	}
}

func TestDiffTooLarge(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, _ *http.Request, _ string) {
		w.WriteHeader(http.StatusNotAcceptable)
		_, _ = io.WriteString(w, `{"message":"Sorry, this diff is taking too long to generate."}`)
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	if _, err := c.Diff(context.Background(), "octo-org/tool", "main", headA); !errors.Is(err, ErrDiffTooLarge) {
		t.Errorf("%v", err)
	}
}

func TestThreadsReadEveryPage(t *testing.T) {
	page := func(id, more, cursor string) string {
		return `{"data":{"repository":{"pullRequest":{"reviews":{"nodes":[{"id":"PRR_9","commit":{"oid":"` + headA + `"},"comments":{"totalCount":1}}]},"reviewThreads":{"totalCount":2,"pageInfo":{"hasNextPage":` + more + `,"endCursor":"` + cursor + `"},"nodes":[
		  {"id":"` + id + `","path":"a.go","diffSide":"RIGHT","line":3,"startLine":3,"viewerCanReply":true,"originalLine":3,"isOutdated":false,"isResolved":true,"resolvedBy":{"login":"hubot"},
		   "comments":{"totalCount":1,"nodes":[{"id":"C_` + id + `","createdAt":"2030-01-01T00:00:00Z","author":{"login":"hubot"},"bodyHTML":"<p>Why?</p>","diffHunk":"@@ -1 +1 @@","pullRequestReview":{"id":"R_1"},"reactionGroups":[]}]}}]}}},"rateLimit":{"cost":1}}}`
	}
	g := newGitHub(t, func(n int, w http.ResponseWriter, _ *http.Request, body string) {
		if n == 1 {
			_, _ = io.WriteString(w, page("T_1", "true", "next"))
			return
		}
		if !strings.Contains(body, `"after":"next"`) {
			t.Errorf("second page asked with %s", body)
		}
		_, _ = io.WriteString(w, page("T_2", "false", ""))
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	rt, err := c.Threads(context.Background(), "octo-org/tool", 7)
	ts := rt.Threads
	if err != nil || rt.Total != 2 || len(ts) != 2 || ts[1].ID != "T_2" || ts[0].Review != "R_1" || ts[0].Comments[0].Kind != "PullRequestReviewComment" || !ts[0].Resolved || ts[0].Line != 3 {
		t.Fatalf("%+v %v", rt, err)
	}
	// one line is no range; the pending review is the viewer's
	if ts[0].StartLine != 0 || !ts[0].CanReply || rt.Pending == nil || rt.Pending.ID != "PRR_9" || rt.Pending.Commit != headA {
		t.Errorf("%+v %+v", ts[0], rt.Pending)
	}
}

func TestDiffRefusesAPathOut(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, _ *http.Request, _ string) {})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	for _, base := range []string{"../../user", "main/../x", "", "a?b"} {
		if _, err := c.Diff(context.Background(), "octo-org/tool", base, headA); err == nil {
			t.Errorf("%q was asked for", base)
		}
	}
	if g.count() != 0 {
		t.Errorf("%d requests", g.count())
	}
}

func TestCommits(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, _ *http.Request, _ string) {
		_, _ = io.WriteString(w, `{"data":{"repository":{"pullRequest":{"commits":{"totalCount":120,"nodes":[
{"commit":{"oid":"`+headA+`","messageHeadline":"Add a timeout","committedDate":"2030-01-01T00:00:00Z","url":"https://github.com/octo-org/tool/commit/`+headA+`",
 "authors":{"nodes":[{"name":"Octo Cat","user":{"login":"octocat"}}]},"statusCheckRollup":{"state":"FAILURE"}}},
{"commit":{"oid":"`+baseP+`","messageHeadline":"Fix the test","committedDate":"2030-01-02T00:00:00Z","url":"",
 "authors":{"nodes":[{"name":"Someone","user":null}]},"statusCheckRollup":null}}]}}}}}`)
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	cs, err := c.Commits(context.Background(), "octo-org/tool", 7)
	if err != nil || cs.Total != 120 || len(cs.Commits) != 2 {
		t.Fatalf("%+v %v", cs, err)
	}
	if k := cs.Commits[0]; k.Author != "octocat" || k.Checks != "FAILURE" || k.Headline != "Add a timeout" {
		t.Errorf("%+v", k)
	}
	// no GitHub user: the name in the commit
	if k := cs.Commits[1]; k.Author != "Someone" || k.Checks != "" {
		t.Errorf("%+v", k)
	}
	if r := parse(t, g.bodies[0]); r.Variables["last"] != float64(MaxCommits) || !strings.Contains(r.Query, "rateLimit") {
		t.Errorf("%v", r.Variables)
	}
}

func TestViewed(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, _ *http.Request, body string) {
		switch {
		case strings.Contains(body, "mutation"):
			_, _ = io.WriteString(w, `{"data":{"m":{"clientMutationId":null}}}`)
		case !strings.Contains(body, `"c1"`):
			_, _ = io.WriteString(w, `{"data":{"repository":{"pullRequest":{"files":{"pageInfo":{"hasNextPage":true,"endCursor":"c1"},
"nodes":[{"path":"a.go","viewerViewedState":"VIEWED"},{"path":"b.go","viewerViewedState":"DISMISSED"}]}}}}}`)
		default:
			_, _ = io.WriteString(w, `{"data":{"repository":{"pullRequest":{"files":{"pageInfo":{"hasNextPage":false},
"nodes":[{"path":"c.go","viewerViewedState":"VIEWED"},{"path":"d.go","viewerViewedState":"UNVIEWED"}]}}}}}`)
		}
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	paths, err := c.Viewed(context.Background(), "octo-org/tool", 7)
	if err != nil || !slices.Equal(paths, []string{"a.go", "c.go"}) {
		t.Fatalf("%v %v", paths, err)
	}
	if r := parse(t, g.bodies[1]); r.Variables["after"] != "c1" {
		t.Errorf("second page after %v", r.Variables["after"])
	}
	if err := c.SetViewed(context.Background(), "PR_1", "a.go", false); err != nil {
		t.Fatal(err)
	}
	if r := parse(t, g.bodies[2]); !strings.Contains(r.Query, "unmarkFileAsViewed") || r.Variables["path"] != "a.go" {
		t.Errorf("%s %v", r.Query, r.Variables)
	}
}
