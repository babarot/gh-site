package github

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/babarot/gh-site/internal/model"
	"github.com/babarot/gh-site/internal/sched"
)

// request is a GraphQL request as the made-up GitHub reads it.
type request struct {
	Query     string
	Variables map[string]any
}

func parse(t *testing.T, body string) request {
	t.Helper()
	var r request
	if err := json.Unmarshal([]byte(body), &r); err != nil {
		t.Fatal(err)
	}
	return r
}

// unused are the variables a query declares and does not use: GitHub
// refuses the query.
func unused(q string) []string {
	head, body, _ := strings.Cut(q, "{")
	var out []string
	for _, m := range regexp.MustCompile(`\$(\w+):`).FindAllStringSubmatch(head, -1) {
		if !regexp.MustCompile(`\$` + m[1] + `\b`).MatchString(body) {
			out = append(out, m[1])
		}
	}
	return out
}

func TestWriteAnswersWithTheIssue(t *testing.T) {
	for _, tc := range []struct {
		name   string
		w      model.Write
		answer string
		want   []string
	}{
		{"labels", model.Write{Op: model.OpLabels, Add: []string{"LA_1"}, Remove: []string{"LA_2"}},
			`{"m0":{"clientMutationId":null},"m1":{"labelable":` + issueObj + `}}`, []string{"addLabelsToLabelable", "removeLabelsFromLabelable"}},
		{"close with a comment", model.Write{Op: model.OpClose, Reason: "NOT_PLANNED", Body: "Stale."},
			`{"m0":{"clientMutationId":null},"m1":{"issue":` + issueObj + `}}`, []string{"addComment", "closeIssue", "stateReason: $reason"}},
		{"reaction to a comment", model.Write{Op: model.OpReact, Target: "IC_1", Content: "HEART"},
			`{"m0":{"subject":{"issue":` + issueObj + `}}}`, []string{"addReaction"}},
		{"unsubscribe", model.Write{Op: model.OpSubscribe, Undo: true},
			`{"m0":{"subscribable":` + issueObj + `}}`, []string{"updateSubscription", "state: UNSUBSCRIBED"}},
		{"comment edited", model.Write{Op: model.OpEditComment, Target: "IC_1", Body: "Fixed."},
			`{"m0":{"issueComment":{"issue":` + issueObj + `}}}`, []string{"updateIssueComment"}},
		{"parent", model.Write{Op: model.OpParent, Target: "I_3"},
			`{"m0":{"subIssue":` + issueObj + `}}`, []string{"addSubIssue", "subIssueId: $id", "replaceParent: true"}},
		{"field", model.Write{Op: model.OpSetField, Target: "PVT_1", Item: "PVTI_1", Field: "F_1", Option: "o1"},
			`{"m0":{"projectV2Item":{"content":` + issueObj + `}}}`, []string{"updateProjectV2ItemFieldValue", "singleSelectOptionId"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newGitHub(t, func(_ int, w http.ResponseWriter, _ *http.Request, _ string) {
				_, _ = io.WriteString(w, `{"data":`+tc.answer+`}`)
			})
			c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
			tc.w.ID = "I_1"
			is, err := c.Write(context.Background(), "octo-org/tool", 12, tc.w)
			if err != nil {
				t.Fatal(err)
			}
			if is.ID != "I_1" || is.Number != 12 || len(is.Timeline.Events) != 5 {
				t.Errorf("issue %+v", is.Item)
			}
			if g.count() != 1 {
				t.Errorf("%d requests, want the write only", g.count())
			}
			r := parse(t, g.bodies[0])
			if !strings.HasPrefix(r.Query, "mutation(") || !strings.Contains(r.Query, "fragment Detail on Issue") || len(unused(r.Query)) > 0 {
				t.Errorf("unused %v in %s", unused(r.Query), r.Query)
			}
			for _, w := range tc.want {
				if !strings.Contains(r.Query, w) {
					t.Errorf("no %q in %s", w, r.Query)
				}
			}
		})
	}
}

func TestWriteClearsWithNull(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, _ *http.Request, _ string) {
		_, _ = io.WriteString(w, `{"data":{"m0":{"issue":`+issueObj+`}}}`)
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	if _, err := c.Write(context.Background(), "octo-org/tool", 12, model.Write{Op: model.OpMilestone, ID: "I_1"}); err != nil {
		t.Fatal(err)
	}
	r := parse(t, g.bodies[0])
	if v, ok := r.Variables["target"]; !ok || v != nil {
		t.Errorf("target %v, want null", r.Variables)
	}
}

func TestWriteReadsAgainWhatItsAnswerLacks(t *testing.T) {
	// A deleted comment answers with nothing of the issue
	g := newGitHub(t, func(n int, w http.ResponseWriter, _ *http.Request, _ string) {
		if n == 1 {
			_, _ = io.WriteString(w, `{"data":{"m0":{"clientMutationId":null}}}`)
			return
		}
		_, _ = io.WriteString(w, issueJSON)
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	is, err := c.Write(context.Background(), "octo-org/tool", 12, model.Write{Op: model.OpDeleteComment, ID: "I_1", Target: "IC_1"})
	if err != nil || is.Number != 12 || g.count() != 2 {
		t.Fatalf("%+v %v after %d requests", is.Item, err, g.count())
	}
	if !strings.HasPrefix(parse(t, g.bodies[1]).Query, "query(") {
		t.Error("not read again")
	}
	if q := parse(t, g.bodies[0]).Query; len(unused(q)) > 0 || strings.Contains(q, "fragment") {
		t.Errorf("unused %v in %s", unused(q), q)
	}
}

func TestWriteMadeThoughItsProjectsWereRefused(t *testing.T) {
	g := newGitHub(t, func(n int, w http.ResponseWriter, _ *http.Request, _ string) {
		if n == 1 {
			_, _ = io.WriteString(w, `{"data":{"m0":{"issue":null}},"errors":[{"type":"INSUFFICIENT_SCOPES","path":["m0","issue","projectItems"],"message":"no"}]}`)
			return
		}
		_, _ = io.WriteString(w, issueJSON)
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	is, err := c.Write(context.Background(), "octo-org/tool", 12, model.Write{Op: model.OpTitle, ID: "I_1", Title: "Crash on start"})
	if err != nil || g.count() != 2 {
		t.Fatalf("%v after %d requests", err, g.count())
	}
	if strings.Contains(g.bodies[1], "projectItems") || !is.ProjectsUnread {
		t.Error("read again with the Projects")
	}
	if strings.Count(strings.Join(g.bodies, ""), "updateIssue") != 1 {
		t.Error("the write was sent again")
	}
}

func TestProjectsNeedTheProjectScope(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, _ *http.Request, _ string) {
		w.Header().Set("X-OAuth-Scopes", "repo, read:org, read:project")
		_, _ = io.WriteString(w, issueJSON)
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	is, err := c.Issue(context.Background(), "octo-org/tool", 12)
	if err != nil || !is.ProjectsReadOnly {
		t.Fatalf("read-only %v, %v", is.ProjectsReadOnly, err)
	}
	_, err = c.Write(context.Background(), "octo-org/tool", 12, model.Write{Op: model.OpAddProject, ID: "I_1", Target: "PVT_1"})
	if !errors.Is(err, ErrNoProjectScope) || g.count() != 1 {
		t.Errorf("%v after %d requests", err, g.count())
	}
	c.setScopes("repo, project")
	if _, _ = c.Write(context.Background(), "octo-org/tool", 12, model.Write{Op: model.OpAddProject, ID: "I_1", Target: "PVT_1"}); g.count() != 2 {
		t.Error("not let write with the scope")
	}
}

func TestSubscribingNeedsTheNotificationsScope(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, _ *http.Request, body string) {
		w.Header().Set("X-OAuth-Scopes", "repo, read:org")
		if !strings.Contains(body, "mutation") {
			_, _ = io.WriteString(w, issueJSON)
			return
		}
		_, _ = io.WriteString(w, `{"data":{"m0":null},"errors":[{"type":"INSUFFICIENT_SCOPES","message":"needs notifications"}]}`)
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	is, err := c.Issue(context.Background(), "octo-org/tool", 12)
	if err != nil || !is.NoScope {
		t.Fatalf("no scope %v, %v", is.NoScope, err)
	}
	_, err = c.Write(context.Background(), "octo-org/tool", 12, model.Write{Op: model.OpSubscribe, ID: "I_1"})
	if !errors.Is(err, ErrNoNotificationsScope) {
		t.Errorf("%v", err)
	}
	_, err = c.WritePull(context.Background(), "octo-org/tool", 7, model.Write{Op: model.OpSubscribe, ID: "PR_1", Undo: true})
	if !errors.Is(err, ErrNoNotificationsScope) {
		t.Errorf("pull: %v", err)
	}
}

func TestFindIssuesByNumber(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, _ *http.Request, _ string) {
		_, _ = io.WriteString(w, `{"data":{"search":{"nodes":[{"id":"I_4","number":4,"title":"Crash when 3 tabs","state":"OPEN","repository":{"nameWithOwner":"octo-org/tool"}},{}]},
"repository":{"issue":{"id":"I_3","number":3,"title":"Stability","state":"OPEN","repository":{"nameWithOwner":"octo-org/tool"}}}}}`)
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	refs, err := c.FindIssues(context.Background(), "octo-org/tool", "#3")
	if err != nil || len(refs) != 2 || refs[0].Number != 3 || refs[0].ID != "I_3" || refs[1].Number != 4 {
		t.Fatalf("%+v %v", refs, err)
	}
	if r := parse(t, g.bodies[0]); r.Variables["n"] != float64(3) || r.Variables["q"] != "repo:octo-org/tool is:issue 3" {
		t.Errorf("variables %v", r.Variables)
	}
	// words alone do not declare the number
	_, _ = c.FindIssues(context.Background(), "octo-org/tool", "crash")
	if r := parse(t, g.bodies[1]); strings.Contains(r.Query, "$n") {
		t.Errorf("query %s", r.Query)
	}
}

func TestOptions(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, _ *http.Request, _ string) {
		_, _ = io.WriteString(w, `{"data":{"repository":{"projectsV2":{"nodes":[{"id":"PVT_1","title":"Roadmap"},{"id":"PVT_2","title":"Old","closed":true}]},
"owner":{"projectsV2":{"nodes":[{"id":"PVT_1","title":"Roadmap"},{"id":"PVT_3","title":"Team"}]}}}}}`)
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	opts, err := c.Options(context.Background(), "octo-org/tool", OptProjects, "")
	if err != nil || len(opts) != 2 || opts[0].Name != "Roadmap" || opts[1].ID != "PVT_3" {
		t.Errorf("%+v %v", opts, err)
	}
}

func TestWriteMadeInPart(t *testing.T) {
	// the comment was made, the close refused: asking again would comment
	// twice, so the write is told as made in part
	g := newGitHub(t, func(n int, w http.ResponseWriter, _ *http.Request, _ string) {
		if n == 1 {
			_, _ = io.WriteString(w, `{"data":{"m0":{"clientMutationId":null},"m1":null},"errors":[{"type":"FORBIDDEN","path":["m1"],"message":"no"}]}`)
			return
		}
		_, _ = io.WriteString(w, issueJSON)
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	is, err := c.Write(context.Background(), "octo-org/tool", 12, model.Write{Op: model.OpClose, ID: "I_1", Body: "Stale.", Reason: "COMPLETED"})
	part, ok := errors.AsType[*PartError](err)
	if !ok || part.Unread || is.Number != 12 || g.count() != 2 || len(part.Unmade) != 1 || part.Unmade[0] != PartChange {
		t.Fatalf("%v, issue %d, after %d requests", err, is.Number, g.count())
	}
}

func TestWriteRefusedBeforeItRan(t *testing.T) {
	// GitHub checks the scopes before it runs anything: no answer, no write
	g := newGitHub(t, func(_ int, w http.ResponseWriter, _ *http.Request, _ string) {
		_, _ = io.WriteString(w, `{"data":null,"errors":[{"type":"INSUFFICIENT_SCOPES","path":["m0","issue","projectItems"],"message":"no"}]}`)
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	_, err := c.Write(context.Background(), "octo-org/tool", 12, model.Write{Op: model.OpComment, ID: "I_1", Body: "Hi."})
	if err == nil || g.count() != 1 {
		t.Fatalf("%v after %d requests", err, g.count())
	}
	if _, ok := errors.AsType[*PartError](err); ok {
		t.Error("told as made in part")
	}
}

func TestCreatedThoughItCouldNotBeRead(t *testing.T) {
	g := newGitHub(t, func(n int, w http.ResponseWriter, _ *http.Request, _ string) {
		switch n {
		case 1:
			_, _ = io.WriteString(w, `{"data":{"repository":{"id":"R_1"}}}`)
		case 2:
			_, _ = io.WriteString(w, `{"data":{"m0":{"issue":{"id":"I_40","number":40,"title":"New","repository":{"nameWithOwner":"octo-org/tool"}}}}}`)
		default:
			w.WriteHeader(http.StatusBadGateway)
		}
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	is, err := c.Write(context.Background(), "octo-org/tool", 0, model.Write{Op: model.OpCreate, Repo: "octo-org/tool", Title: "New"})
	part, ok := errors.AsType[*PartError](err)
	if !ok || !part.Unread || is.Number != 40 || is.ID != "I_40" {
		t.Fatalf("%+v %v", is.Item, err)
	}
	if n := strings.Count(strings.Join(g.bodies, ""), "createIssue"); n != 1 {
		t.Errorf("created %d times", n)
	}
}

func TestWriteNamesThePartNotMade(t *testing.T) {
	// the comment refused, the close made
	g := newGitHub(t, func(n int, w http.ResponseWriter, _ *http.Request, _ string) {
		if n == 1 {
			_, _ = io.WriteString(w, `{"data":{"m0":null,"m1":{"issue":`+issueObj+`}},"errors":[{"type":"UNPROCESSABLE","path":["m0"],"message":"Body is too long"}]}`)
			return
		}
		_, _ = io.WriteString(w, issueJSON)
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	_, err := c.Write(context.Background(), "octo-org/tool", 12, model.Write{Op: model.OpClose, ID: "I_1", Body: "Long.", Reason: "COMPLETED"})
	part, ok := errors.AsType[*PartError](err)
	if !ok || len(part.Unmade) != 1 || part.Unmade[0] != PartComment {
		t.Fatalf("%v %+v", err, part)
	}
}
