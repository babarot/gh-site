package server

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/babarot/gh-site/internal/mcpserver"
)

type fakeProposals struct{ dismissed []string }

func (f *fakeProposals) Proposals(conv string) []mcpserver.Proposal {
	if conv != "" {
		return nil
	}
	return []mcpserver.Proposal{{ID: "p-1", Op: "merge", Summary: "green", Created: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC),
		Items: []mcpserver.ProposedItem{{Repo: "octo-org/tool", Number: 2, ID: "PR_2", PR: true, Title: "Add a timeout", Head: "abc"}}}}
}

func (f *fakeProposals) Dismiss(id string) bool {
	f.dismissed = append(f.dismissed, id)
	return id == "p-1"
}

func TestProposals(t *testing.T) {
	s, _ := newRepoServer()
	f := &fakeProposals{}
	s.Proposals = f
	w := s.do(t, req{target: "/api/proposals", cookie: testToken})
	var got Proposals
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || len(got.Proposals) != 1 || got.Proposals[0].Items[0].Head != "abc" ||
		got.Proposals[0].CreatedAt != "2030-01-01T00:00:00Z" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if w := s.do(t, req{method: http.MethodDelete, target: "/api/proposals/p-1", origin: origin, cookie: testToken}); w.Code != http.StatusNoContent {
		t.Errorf("dismiss: %d", w.Code)
	}
	if w := s.do(t, req{method: http.MethodDelete, target: "/api/proposals/p-2", origin: origin, cookie: testToken}); w.Code != http.StatusNotFound {
		t.Errorf("dismiss of none: %d", w.Code)
	}
}

// /mcp goes to its handler with no cookie and no Origin, as an AI's CLI
// sends it, but only on gh-site's own host.
func TestMCPPath(t *testing.T) {
	s, _ := newRepoServer()
	reached := 0
	s.MCP = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { reached++ })
	if w := s.do(t, req{method: http.MethodPost, target: "/mcp", body: "{}"}); w.Code != 200 || reached != 1 {
		t.Errorf("from a CLI: %d, reached %d", w.Code, reached)
	}
	if w := s.do(t, req{method: http.MethodPost, target: "/mcp", host: "evil.example:7744", body: "{}"}); w.Code != http.StatusForbidden || reached != 1 {
		t.Errorf("from another host: %d", w.Code)
	}
}
