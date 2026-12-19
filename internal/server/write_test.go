package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/babarot/gh-site/internal/model"
)

func TestWrite(t *testing.T) {
	s, _ := newRepoServer()
	var writes []model.Write
	s.Backend = fakeBackend{writes: &writes}
	post := func(body string) *httptest.ResponseRecorder {
		return s.do(t, req{method: http.MethodPost, target: "/api/write", body: body, origin: origin, cookie: testToken})
	}
	w := post(`{"repo":"octo-org/tool","number":12,"op":"title","id":"I_1","title":"Crash on start"}`)
	var is Issue
	if err := json.Unmarshal(w.Body.Bytes(), &is); err != nil || w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if is.Item.Title != "Crash on start" || len(is.Reactions) != 1 || !is.Reactions[0].Mine || strings.Contains(is.BodyHTML, "<script") {
		t.Errorf("issue %+v", is)
	}
	if len(writes) != 1 || !reflect.DeepEqual(writes[0], model.Write{Op: "title", ID: "I_1", Repo: "octo-org/tool", Title: "Crash on start"}) {
		t.Errorf("writes %+v", writes)
	}
	// a new issue has no number yet
	if w := post(`{"repo":"octo-org/tool","op":"create","title":"New","labels":["LA_1"]}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"number":99`) {
		t.Errorf("create: %d %s", w.Code, w.Body.String())
	}
	if w := post(`{"repo":"octo-org/tool","number":12,"op":"addProject","id":"I_1","target":"PVT_1"}`); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "gh auth refresh -s project") {
		t.Errorf("project: %d %s", w.Code, w.Body.String())
	}
	n := len(writes)
	for _, body := range []string{
		`{"repo":"octo-org/tool","number":12,"op":"merge","id":"I_1"}`,
		`{"repo":"octo-org/tool","number":12,"op":"title","id":"I_1"}`,
		`{"repo":"octo-org/tool","op":"title","id":"I_1","title":"x"}`,
		`{"repo":"octo-org/tool","number":12,"op":"comment","id":"I_1"}`,
		`{"repo":"octo-org/tool","number":12,"op":"react","id":"I_1","target":"I_1","content":"CLAP"}`,
		`{"repo":"octo-org/tool","number":12,"op":"close","id":"I_1","reason":"WONTFIX"}`,
		`{"repo":"octo-org/tool","number":12,"op":"labels","id":"I_1","add":["a b"]}`,
		`{"repo":"octo-org/tool","number":12,"op":"title","id":"I_1","title":"x","extra":1}`,
	} {
		if w := post(body); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", body, w.Code)
		}
	}
	if len(writes) != n {
		t.Error("a bad write was sent")
	}
	// a write is a change: the Origin check guards it
	if w := s.do(t, req{method: http.MethodPost, target: "/api/write", body: `{}`, cookie: testToken, origin: "https://evil.example"}); w.Code != http.StatusForbidden {
		t.Errorf("other origin: %d", w.Code)
	}
}

func TestPickers(t *testing.T) {
	s, _ := newRepoServer()
	get := func(target string) (int, string) {
		w := s.do(t, req{target: target, cookie: testToken})
		return w.Code, w.Body.String()
	}
	if code, body := get("/api/options?repo=octo-org/tool&kind=labels&q=bu"); code != 200 || !strings.Contains(body, `"name":"labelsbu"`) {
		t.Errorf("labels: %d %s", code, body)
	}
	for _, target := range []string{"/api/options?repo=octo-org/tool&kind=users", "/api/options?repo=octo-org/tool&kind=fields&q=a%20b", "/api/source?id=", "/api/find?repo=x"} {
		if code, _ := get(target); code != http.StatusBadRequest {
			t.Errorf("%s: %d", target, code)
		}
	}
	if code, body := get("/api/find?repo=octo-org/tool&q=3"); code != 200 || !strings.Contains(body, `"id":"I_3"`) {
		t.Errorf("find: %d %s", code, body)
	}
	if code, body := get("/api/source?id=I_1"); code != 200 || !strings.Contains(body, `crashes`) {
		t.Errorf("source: %d %s", code, body)
	}
	w := s.do(t, req{method: http.MethodPost, target: "/api/markdown", body: `{"repo":"octo-org/tool","text":"hi"}`, origin: origin, cookie: testToken})
	var md Markdown
	if err := json.Unmarshal(w.Body.Bytes(), &md); err != nil || strings.Contains(md.HTML, "onerror") || !strings.Contains(md.HTML, "/proxy?u=") {
		t.Errorf("markdown: %d %s", w.Code, w.Body.String())
	}
}

func TestPullAPI(t *testing.T) {
	s, _ := newRepoServer()
	s.Backend = fakeBackend{}
	get := func(path string, v any) int {
		t.Helper()
		w := s.do(t, req{method: http.MethodGet, target: path, cookie: testToken})
		if v != nil && w.Code == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
				t.Fatalf("%s: %v", path, err)
			}
		}
		return w.Code
	}
	var p Pull
	if code := get("/api/pull?repo=octo-org/tool&number=7", &p); code != 200 || strings.Contains(p.BodyHTML, "script") || p.HeadOID != strings.Repeat("a", 40) {
		t.Fatalf("%d %+v", code, p)
	}
	if ev := p.Timeline.Events[0]; ev.State != "APPROVED" || ev.Threads != 1 {
		t.Errorf("event %+v", ev)
	}
	var th Threads
	if code := get("/api/threads?repo=octo-org/tool&number=7", &th); code != 200 || len(th.Threads) != 1 || th.Threads[0].Review != "R_1" {
		t.Errorf("%d %+v", code, th)
	}
	head := strings.Repeat("b", 40)
	var d Diff
	if code := get("/api/diff?repo=octo-org/tool&number=7&head="+head, &d); code != 200 || d.Head != head || len(d.Files) != 1 {
		t.Errorf("%d %+v", code, d)
	}
	var large Diff
	if code := get("/api/diff?repo=octo-org/tool&number=9", &large); code != 200 || !large.TooLarge {
		t.Errorf("%d %+v", code, large)
	}
	var f DiffFile
	if code := get("/api/diff/file?repo=octo-org/tool&number=7&base=main&index=0&head="+head, &f); code != 200 || len(f.Hunks) != 1 {
		t.Fatalf("%d %+v", code, f)
	}
	if l := f.Hunks[0].Lines[1]; l.Kind != "+" || l.New != 2 {
		t.Errorf("line %+v", l)
	}
	// a page that sends no base gets the pull request's
	if code := get("/api/diff/file?repo=octo-org/tool&number=7&index=0&head="+head, nil); code != 200 {
		t.Errorf("without a base: %d", code)
	}
	for _, path := range []string{
		"/api/diff?repo=octo-org/tool&number=7&head=main",
		"/api/diff/file?repo=octo-org/tool&number=7&base=main&index=0",
		"/api/diff/file?repo=octo-org/tool&number=7&base=main&index=x&head=" + head,
	} {
		if code := get(path, nil); code != http.StatusBadRequest {
			t.Errorf("%s: %d", path, code)
		}
	}
	if code := get("/api/diff/file?repo=octo-org/tool&number=7&base=main&index=5&head="+head, nil); code != http.StatusNotFound {
		t.Errorf("%d", code)
	}
}

func TestPullWrite(t *testing.T) {
	s, _ := newRepoServer()
	var writes []model.Write
	s.Backend = fakeBackend{writes: &writes}
	post := func(body string) *httptest.ResponseRecorder {
		return s.do(t, req{method: http.MethodPost, target: "/api/pull/write", body: body, origin: origin, cookie: testToken})
	}
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	w := post(`{"repo":"octo-org/tool","number":7,"op":"merge","id":"PR_1","head":"` + a + `","method":"SQUASH"}`)
	var p Pull
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || w.Code != 200 || p.HeadOID != a {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if !reflect.DeepEqual(writes, []model.Write{{Op: "merge", ID: "PR_1", Head: a, Method: "SQUASH"}}) {
		t.Errorf("writes %+v", writes)
	}
	// pushed since the page read it: not sent, and the page is told why
	w = post(`{"repo":"octo-org/tool","number":7,"op":"review","id":"PR_1","head":"` + b + `","event":"APPROVE"}`)
	var e Error
	if err := json.Unmarshal(w.Body.Bytes(), &e); err != nil || w.Code != http.StatusConflict || !e.HeadMoved {
		t.Errorf("%d %s", w.Code, w.Body.String())
	}
	writes = writes[:0]
	for _, body := range []string{
		`{"repo":"octo-org/tool","number":7,"op":"merge","id":"PR_1"}`,
		`{"repo":"octo-org/tool","number":7,"op":"review","id":"PR_1","head":"` + a + `","event":"REQUEST_CHANGES"}`,
		`{"repo":"octo-org/tool","number":7,"op":"review","id":"PR_1","head":"` + a + `","event":"DISMISS"}`,
		`{"repo":"octo-org/tool","number":7,"op":"merge","id":"PR_1","head":"` + a + `","method":"FAST"}`,
		`{"repo":"octo-org/tool","number":7,"op":"reviewers","id":"PR_1","add":["../x"]}`,
		`{"repo":"octo-org/tool","number":7,"op":"labels","id":"PR_1","add":["a b"]}`,
		`{"repo":"octo-org/tool","number":7,"op":"type","id":"PR_1"}`,
		`{"repo":"octo-org/tool","number":7,"op":"title","id":"PR_1"}`,
	} {
		if w := post(body); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", body, w.Code)
		}
	}
	if len(writes) != 0 {
		t.Errorf("sent %+v", writes)
	}
	if w := post(`{"repo":"octo-org/tool","number":7,"op":"reviewers","id":"PR_1","add":["hubot","octo-org/core"],"remove":["monalisa"]}`); w.Code != 200 {
		t.Errorf("%d %s", w.Code, w.Body.String())
	}
}

func TestPullWriteOnLines(t *testing.T) {
	s, _ := newRepoServer()
	var writes []model.Write
	s.Backend = fakeBackend{writes: &writes}
	post := func(body string) *httptest.ResponseRecorder {
		return s.do(t, req{method: http.MethodPost, target: "/api/pull/write", body: body, origin: origin, cookie: testToken})
	}
	a := strings.Repeat("a", 40)
	pr := `"repo":"octo-org/tool","number":7,"id":"PR_1",`
	for _, body := range []string{
		`{` + pr + `"op":"thread","head":"` + a + `","path":"main.go","line":5,"side":"RIGHT","startLine":3,"startSide":"RIGHT","body":"Why?"}`,
		`{` + pr + `"op":"thread","review":"PRR_1","head":"` + a + `","path":"main.go","line":2,"side":"LEFT","body":"Gone?"}`,
		`{` + pr + `"op":"reply","target":"PRRT_1","body":"Because."}`,
		`{` + pr + `"op":"resolve","target":"PRRT_1"}`,
		`{` + pr + `"op":"unresolve","target":"PRRT_1"}`,
		`{` + pr + `"op":"discard","target":"PRR_1"}`,
		`{` + pr + `"op":"review","review":"PRR_1","head":"` + a + `","event":"COMMENT"}`,
	} {
		if w := post(body); w.Code != 200 {
			t.Errorf("%s: %d %s", body, w.Code, w.Body.String())
		}
	}
	want := model.Write{Op: "thread", ID: "PR_1", Head: a, Path: "main.go", Line: 5, Side: "RIGHT", StartLine: 3, StartSide: "RIGHT", Body: "Why?"}
	if len(writes) != 7 || !reflect.DeepEqual(writes[0], want) {
		t.Errorf("writes %+v", writes)
	}
	writes = writes[:0]
	for _, body := range []string{
		`{` + pr + `"op":"thread","path":"main.go","line":5,"side":"RIGHT","body":"no head nor review"}`,
		`{` + pr + `"op":"thread","review":"PRR_1","head":"` + a + `","line":5,"side":"RIGHT","body":"no path"}`,
		`{` + pr + `"op":"thread","review":"PRR_1","head":"` + a + `","path":"main.go","line":5,"side":"UP","body":"x"}`,
		`{` + pr + `"op":"thread","review":"PRR_1","head":"` + a + `","path":"main.go","line":5,"side":"RIGHT","startLine":7,"startSide":"RIGHT","body":"backwards"}`,
		`{` + pr + `"op":"thread","review":"PRR_1","head":"` + a + `","path":"main.go","line":5,"side":"RIGHT"}`,
		`{` + pr + `"op":"reply","body":"to nothing"}`,
		`{` + pr + `"op":"discard"}`,
		`{` + pr + `"op":"review","review":"a b","head":"` + a + `","event":"COMMENT"}`,
	} {
		if w := post(body); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", body, w.Code)
		}
	}
	if len(writes) != 0 {
		t.Errorf("sent %+v", writes)
	}
	// a comment goes on the head's lines: none other is commented on
	b := strings.Repeat("b", 40)
	if w := post(`{` + pr + `"op":"thread","review":"PRR_1","head":"` + b + `","path":"main.go","line":5,"side":"RIGHT","body":"x"}`); w.Code != http.StatusConflict {
		t.Errorf("moved: %d", w.Code)
	}
}
