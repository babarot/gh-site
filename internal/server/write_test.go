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
