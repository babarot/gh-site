package github

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/babarot/gh-site/internal/model"
	"github.com/babarot/gh-site/internal/sched"
)

// gqlVars are the variables of a GraphQL request's body.
func gqlVars(t *testing.T, body string) (string, map[string]any) {
	t.Helper()
	var b struct {
		Query     string
		Variables map[string]any
	}
	if err := json.Unmarshal([]byte(body), &b); err != nil {
		t.Fatal(err)
	}
	return b.Query, b.Variables
}

func TestWritePullMergesAtTheHeadSeen(t *testing.T) {
	g := newGitHub(t, func(n int, w http.ResponseWriter, _ *http.Request, _ string) {
		if n == 1 {
			_, _ = io.WriteString(w, `{"data":{"m0":{"clientMutationId":null}}}`)
			return
		}
		_, _ = io.WriteString(w, pullJSON)
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	p, err := c.WritePull(context.Background(), "octo-org/tool", 7, model.Write{Op: model.OpMerge, ID: "PR_1", Head: headA, Method: "SQUASH"})
	if err != nil || p.ID != "PR_1" {
		t.Fatalf("%+v %v", p, err)
	}
	q, vars := gqlVars(t, g.bodies[0])
	if !strings.Contains(q, "mergePullRequest") || !strings.Contains(q, "expectedHeadOid: $head") {
		t.Errorf("query %s", q)
	}
	if vars["head"] != headA || vars["method"] != "SQUASH" || vars["id"] != "PR_1" {
		t.Errorf("vars %v", vars)
	}
	if g.count() != 2 {
		t.Errorf("%d requests: the pull request is read after", g.count())
	}
}

func TestWritePullReviewers(t *testing.T) {
	g := newGitHub(t, func(n int, w http.ResponseWriter, r *http.Request, _ string) {
		switch {
		case n == 1:
			_, _ = io.WriteString(w, `{"data":{"m0":{"clientMutationId":null}}}`)
		case r.Method == http.MethodDelete:
			_, _ = io.WriteString(w, `{}`)
		default:
			_, _ = io.WriteString(w, pullJSON)
		}
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	w := model.Write{Op: model.OpReviewers, ID: "PR_1", Add: []string{"hubot", "octo-org/core"}, Remove: []string{"monalisa", "octo-org/docs"}}
	if _, err := c.WritePull(context.Background(), "octo-org/tool", 7, w); err != nil {
		t.Fatal(err)
	}
	q, vars := gqlVars(t, g.bodies[0])
	if !strings.Contains(q, "requestReviewsByLogin") || !strings.Contains(q, "union: true") {
		t.Errorf("query %s", q)
	}
	if u, _ := json.Marshal(vars["users"]); string(u) != `["hubot"]` {
		t.Errorf("users %s", u)
	}
	if tm, _ := json.Marshal(vars["teams"]); string(tm) != `["octo-org/core"]` {
		t.Errorf("teams %s", tm)
	}
	del := g.seen[1]
	if del.Method != http.MethodDelete || del.URL.Path != "/repos/octo-org/tool/pulls/7/requested_reviewers" {
		t.Errorf("%s %s", del.Method, del.URL.Path)
	}
	if g.bodies[1] != `{"reviewers":["monalisa"],"team_reviewers":["docs"]}` {
		t.Errorf("body %s", g.bodies[1])
	}
}

func TestWritePullRefusedSendsNothingMore(t *testing.T) {
	g := newGitHub(t, func(_ int, w http.ResponseWriter, _ *http.Request, _ string) {
		_, _ = io.WriteString(w, `{"data":{"m0":null},"errors":[{"type":"UNPROCESSABLE","path":["m0"],"message":"Head branch was modified"}]}`)
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	_, err := c.WritePull(context.Background(), "octo-org/tool", 7, model.Write{Op: model.OpMerge, ID: "PR_1", Head: headA})
	if err == nil || !Refused(err) {
		t.Fatalf("%v", err)
	}
	if _, ok := errors.AsType[*PartError](err); ok {
		t.Error("nothing was made, yet it says some was")
	}
	if g.count() != 1 {
		t.Errorf("%d requests", g.count())
	}
}

func TestWritePullCloseWithAComment(t *testing.T) {
	g := newGitHub(t, func(n int, w http.ResponseWriter, _ *http.Request, _ string) {
		if n == 1 {
			// the comment was made; the close was refused
			_, _ = io.WriteString(w, `{"data":{"m0":{"clientMutationId":null},"m1":null},"errors":[{"type":"FORBIDDEN","path":["m1"],"message":"no"}]}`)
			return
		}
		_, _ = io.WriteString(w, pullJSON)
	})
	c := newClient(t, g, sched.New(sched.Options{}), nil, nil)
	p, err := c.WritePull(context.Background(), "octo-org/tool", 7, model.Write{Op: model.OpClose, ID: "PR_1", Body: "Not now."})
	part, ok := errors.AsType[*PartError](err)
	if !ok || part.Unread || len(part.Unmade) != 1 || part.Unmade[0] != PartChange || p.ID != "PR_1" {
		t.Fatalf("%+v %v", p, err)
	}
}
