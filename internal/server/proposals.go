package server

import (
	"net/http"
	"time"

	"github.com/babarot/gh-site/internal/mcpserver"
)

// mcpPath is where an AI's CLI calls the MCP tools.
const mcpPath = "/mcp"

// ProposalBackend keeps what an AI proposed through MCP.
type ProposalBackend interface {
	Proposals(conversation string) []mcpserver.Proposal
	Dismiss(id string) bool
}

func proposalOf(p mcpserver.Proposal) Proposal {
	out := Proposal{ID: p.ID, Op: p.Op, Label: p.Label, Body: p.Body, Project: p.Project, Field: p.Field, Option: p.Option,
		Summary: p.Summary, Items: []ProposedItem{}, CreatedAt: p.Created.UTC().Format(time.RFC3339)}
	for _, it := range p.Items {
		out.Items = append(out.Items, ProposedItem{Repo: it.Repo, Number: it.Number, ID: it.ID, PR: it.PR, Title: it.Title, Head: it.Head})
	}
	return out
}

// proposals is GET /api/proposals: what an AI outside gh-site proposed,
// newest first.
func (s *Server) proposals(w http.ResponseWriter, _ *http.Request) {
	out := Proposals{Proposals: []Proposal{}}
	if s.Proposals != nil {
		for _, p := range s.Proposals.Proposals("") {
			out.Proposals = append(out.Proposals, proposalOf(p))
		}
	}
	writeJSON(w, out)
}

// dismissProposal is DELETE /api/proposals/{id}.
func (s *Server) dismissProposal(w http.ResponseWriter, r *http.Request) {
	if s.Proposals == nil || !s.Proposals.Dismiss(r.PathValue("id")) {
		fail(w, http.StatusNotFound, Error{Error: "no such proposal"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
