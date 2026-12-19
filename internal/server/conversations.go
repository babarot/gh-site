package server

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/babarot/gh-site/internal/conversation"
	"github.com/babarot/gh-site/internal/mcpserver"
	"github.com/babarot/gh-site/internal/state"
)

// ConversationBackend runs the conversations with an AI.
type ConversationBackend interface {
	Agents() []conversation.Agent
	Start(agent, repo, level string) (conversation.Conversation, error)
	Levels(repo string) (trusted string, clone bool, err error)
	Trusted() ([]state.Trust, error)
	Trust(repo, level string) error
	Answer(id, key string, allow bool) error
	List(n int) ([]state.Conversation, error)
	Get(id string) (conversation.Conversation, error)
	Delete(id string) error
	Stop(id string) bool
	Send(id, prompt string, about []string, told string) (conversation.Turn, error)
	Decide(id, toolID, job string) error
	Watch(id string) (conversation.Turn, <-chan conversation.Delta, func(), bool)
}

// maxPrompt is the longest prompt taken.
const maxPrompt = 32 << 10

var itemRef = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})/[A-Za-z0-9._-]{1,100}#[0-9]{1,9}$`)

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func summaryOf(c state.Conversation) ConversationSummary {
	return ConversationSummary{ID: c.ID, Agent: c.Agent, Repo: c.Repo, Title: c.Title, CreatedAt: stamp(c.Created), UpdatedAt: stamp(c.Updated),
		Level: cmp.Or(c.Level, "restricted")}
}

func partOf(p conversation.Part, at time.Time) Part {
	return Part{Kind: p.Kind, Text: p.Text, HTML: p.HTML, ToolID: p.ToolID, Tool: p.Tool, Input: string(p.Input), Result: p.Result, Done: p.Done,
		IsError: p.IsError, Proposal: proposalIn(p, at), Job: p.Job, Dismissed: p.Dismissed, Approval: p.Approval}
}

// proposalIn is the proposal the part made, if it is a call of
// propose_actions that made one.
func proposalIn(p conversation.Part, at time.Time) *Proposal {
	if p.Tool != "propose_actions" || !p.Done || p.IsError {
		return nil
	}
	var r mcpserver.ProposeResult
	if json.Unmarshal([]byte(p.Result), &r) != nil || r.Proposal.Op == "" || len(r.Proposal.Items) == 0 {
		return nil
	}
	q := r.Proposal
	out := Proposal{ID: r.ID, Op: q.Op, Label: q.Label, Body: q.Body, Project: q.Project, Field: q.Field, Option: q.Option, Summary: q.Summary,
		Items: make([]ProposedItem, 0, len(q.Items)), CreatedAt: at.UTC().Format(time.RFC3339)}
	for _, it := range q.Items {
		out.Items = append(out.Items, ProposedItem{Repo: it.Repo, Number: it.Number, ID: it.ID, PR: it.PR, Title: it.Title, Head: it.Head})
	}
	return &out
}

func turnOf(t conversation.Turn) Turn {
	out := Turn{Seq: t.Seq, Prompt: t.Prompt, Context: t.Context, Parts: make([]Part, len(t.Parts)), State: t.State, Error: t.Error,
		Notes: t.Notes, StartedAt: stamp(t.Started), EndedAt: stamp(t.Ended)}
	for i, p := range t.Parts {
		out.Parts[i] = partOf(p, t.Started)
	}
	return out
}

func conversationOf(c conversation.Conversation) Conversation {
	out := Conversation{ConversationSummary: summaryOf(c.Conversation), Turns: make([]Turn, len(c.Turns))}
	for i, t := range c.Turns {
		out.Turns[i] = turnOf(t)
	}
	return out
}

func (s *Server) noConversations(w http.ResponseWriter) bool {
	if s.Conversations == nil {
		fail(w, http.StatusNotFound, Error{Error: "conversations are not available"})
		return true
	}
	return false
}

func conversationFailed(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, conversation.ErrNotFound):
		fail(w, http.StatusNotFound, Error{Error: err.Error()})
	case errors.Is(err, conversation.ErrBusy):
		fail(w, http.StatusConflict, Error{Error: err.Error()})
	case errors.Is(err, conversation.ErrNoAgent), errors.Is(err, conversation.ErrLevel):
		fail(w, http.StatusBadRequest, Error{Error: err.Error()})
	case errors.Is(err, conversation.ErrNoAsk):
		fail(w, http.StatusNotFound, Error{Error: err.Error()})
	default:
		fail(w, http.StatusInternalServerError, Error{Error: err.Error()})
	}
}

// agents is GET /api/agents.
func (s *Server) agents(w http.ResponseWriter, _ *http.Request) {
	out := Agents{Agents: []Agent{}}
	if s.Conversations != nil {
		for _, a := range s.Conversations.Agents() {
			out.Agents = append(out.Agents, Agent{ID: a.ID, Name: a.Name, Levels: a.Levels})
		}
	}
	writeJSON(w, out)
}

// conversations is GET /api/conversations.
func (s *Server) conversations(w http.ResponseWriter, _ *http.Request) {
	out := Conversations{Conversations: []ConversationSummary{}}
	if s.Conversations != nil {
		cs, err := s.Conversations.List(50)
		if err != nil {
			fail(w, http.StatusInternalServerError, Error{Error: err.Error()})
			return
		}
		for _, c := range cs {
			out.Conversations = append(out.Conversations, summaryOf(c))
		}
	}
	writeJSON(w, out)
}

// startConversation is POST /api/conversations.
func (s *Server) startConversation(w http.ResponseWriter, r *http.Request) {
	if s.noConversations(w) {
		return
	}
	var in StartConversation
	if !readJSON(w, r, &in) || (in.Repo != "" && !validRepo(w, in.Repo)) {
		return
	}
	if in.Agent == "" {
		if as := s.Conversations.Agents(); len(as) > 0 {
			in.Agent = as[0].ID
		}
	}
	c, err := s.Conversations.Start(in.Agent, in.Repo, in.Level)
	if err != nil {
		conversationFailed(w, err)
		return
	}
	writeJSON(w, conversationOf(c))
}

// conversationView is GET /api/conversations/{id}.
func (s *Server) conversationView(w http.ResponseWriter, r *http.Request) {
	if s.noConversations(w) {
		return
	}
	c, err := s.Conversations.Get(r.PathValue("id"))
	if err != nil {
		conversationFailed(w, err)
		return
	}
	writeJSON(w, conversationOf(c))
}

// deleteConversation is DELETE /api/conversations/{id}.
func (s *Server) deleteConversation(w http.ResponseWriter, r *http.Request) {
	if s.noConversations(w) {
		return
	}
	if _, err := s.Conversations.Get(r.PathValue("id")); err != nil {
		conversationFailed(w, err)
		return
	}
	if err := s.Conversations.Delete(r.PathValue("id")); err != nil {
		conversationFailed(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// stopConversation is POST /api/conversations/{id}/stop: stops the turn
// running.
func (s *Server) stopConversation(w http.ResponseWriter, r *http.Request) {
	if s.noConversations(w) {
		return
	}
	s.Conversations.Stop(r.PathValue("id"))
	w.WriteHeader(http.StatusNoContent)
}

// decideProposal is POST /api/conversations/{id}/proposals/{tool}: keeps
// what the user did with the proposal the tool call made, for the
// conversation to show when opened again.
func (s *Server) decideProposal(w http.ResponseWriter, r *http.Request) {
	if s.noConversations(w) {
		return
	}
	var in DecideProposal
	if !readJSON(w, r, &in) {
		return
	}
	if in.Job != "" && !jobID.MatchString(in.Job) {
		fail(w, http.StatusBadRequest, Error{Error: "not a job"})
		return
	}
	err := s.Conversations.Decide(r.PathValue("id"), r.PathValue("tool"), in.Job)
	if errors.Is(err, conversation.ErrNoProposal) {
		fail(w, http.StatusNotFound, Error{Error: err.Error()})
		return
	}
	if err != nil {
		conversationFailed(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// answerToolUse is POST /api/conversations/{id}/approvals/{key}: the
// user's answer to a tool use the CLI asks about. Like every route, it
// takes only the page's session cookie and Origin; an AI's CLI, with its
// MCP token, cannot answer itself.
func (s *Server) answerToolUse(w http.ResponseWriter, r *http.Request) {
	if s.noConversations(w) {
		return
	}
	var in AnswerToolUse
	if !readJSON(w, r, &in) {
		return
	}
	if err := s.Conversations.Answer(r.PathValue("id"), r.PathValue("key"), in.Allow); err != nil {
		conversationFailed(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// trusted is GET /api/trusted.
func (s *Server) trusted(w http.ResponseWriter, _ *http.Request) {
	out := TrustedRepos{Repos: []Trust{}}
	if s.Conversations != nil {
		ts, err := s.Conversations.Trusted()
		if err != nil {
			fail(w, http.StatusInternalServerError, Error{Error: err.Error()})
			return
		}
		for _, t := range ts {
			out.Repos = append(out.Repos, Trust{Repo: t.Repo, Level: t.Level, CreatedAt: stamp(t.Created)})
		}
	}
	writeJSON(w, out)
}

// setTrust is POST /api/trusted: only the user, on the page, trusts a
// repository.
func (s *Server) setTrust(w http.ResponseWriter, r *http.Request) {
	if s.noConversations(w) {
		return
	}
	var in SetTrust
	if !readJSON(w, r, &in) || !validRepo(w, in.Repo) {
		return
	}
	if err := s.Conversations.Trust(in.Repo, in.Level); err != nil {
		conversationFailed(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// repoLevels is GET /api/trusted/{owner}/{name}.
func (s *Server) repoLevels(w http.ResponseWriter, r *http.Request) {
	repo := r.PathValue("owner") + "/" + r.PathValue("name")
	if !validRepo(w, repo) {
		return
	}
	out := RepoLevels{Repo: repo}
	if s.Conversations != nil {
		var err error
		if out.Trusted, out.Clone, err = s.Conversations.Levels(repo); err != nil {
			fail(w, http.StatusInternalServerError, Error{Error: err.Error()})
			return
		}
	}
	writeJSON(w, out)
}

// told is what the AI is told the user is looking at, and how the page
// names it.
func told(a About) (string, []string, error) {
	var lines, names []string
	if a.Repo != "" {
		if !repoName.MatchString(a.Repo) {
			return "", nil, fmt.Errorf("not a repository: %q", a.Repo)
		}
		lines = append(lines, "The user is looking at the repository "+a.Repo+".")
		names = append(names, a.Repo)
	}
	if a.Query != "" {
		if len(a.Query) > 1000 || strings.ContainsAny(a.Query, "\n\r") {
			return "", nil, errors.New("the query is not one line of up to 1000 bytes")
		}
		lines = append(lines, "The user is looking at the list of this GitHub search: "+a.Query)
		names = append(names, a.Query)
	}
	if len(a.Items) > 50 {
		return "", nil, errors.New("more than 50 items")
	}
	for _, it := range a.Items {
		if !itemRef.MatchString(it) {
			return "", nil, fmt.Errorf("not an issue or pull request: %q", it)
		}
	}
	switch len(a.Items) {
	case 0:
	case 1:
		lines = append(lines, "The user is looking at "+a.Items[0]+".")
		names = append(names, a.Items[0])
	default:
		lines = append(lines, "The user has chosen these: "+strings.Join(a.Items, ", ")+".")
		names = append(names, fmt.Sprintf("%d chosen", len(a.Items)))
	}
	if len(lines) == 0 {
		return "", nil, nil
	}
	return strings.Join(lines, "\n") + "\n\n", names, nil
}

// sendPrompt is POST /api/conversations/{id}/messages: starts a turn, and
// answers at once with it; the answer comes on the stream.
func (s *Server) sendPrompt(w http.ResponseWriter, r *http.Request) {
	if s.noConversations(w) {
		return
	}
	var in SendPrompt
	if !readJSONUpTo(w, r, &in, maxPrompt+8<<10) {
		return
	}
	if strings.TrimSpace(in.Prompt) == "" || len(in.Prompt) > maxPrompt {
		fail(w, http.StatusBadRequest, Error{Error: fmt.Sprintf("a prompt is 1 to %d bytes", maxPrompt)})
		return
	}
	text, names, err := told(in.About)
	if err != nil {
		fail(w, http.StatusBadRequest, Error{Error: err.Error()})
		return
	}
	t, err := s.Conversations.Send(r.PathValue("id"), in.Prompt, names, text)
	if err != nil {
		conversationFailed(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(turnOf(t))
}

// turnStream is GET /api/conversations/{id}/stream: the turn running, as
// server-sent events, from how it is now to its end. With none running,
// it ends at once.
func (s *Server) turnStream(w http.ResponseWriter, r *http.Request) {
	if s.noConversations(w) {
		return
	}
	rc := http.NewResponseController(w)
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	t, ch, stop, ok := s.Conversations.Watch(r.PathValue("id"))
	defer stop()
	send := func(d TurnDelta) bool {
		b, err := json.Marshal(d)
		if err != nil {
			return false
		}
		if _, err := io.WriteString(w, "data: "+string(b)+"\n\n"); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	if !ok {
		send(TurnDelta{Type: "idle"})
		return
	}
	tt := turnOf(t)
	if !send(TurnDelta{Type: "turn", Turn: &tt}) {
		return
	}
	ping := time.NewTicker(keepAlive)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case d, open := <-ch:
			if !open {
				return
			}
			out := TurnDelta{Type: d.Type, Index: d.Index, Text: d.Text, Notes: d.Notes}
			if d.Turn != nil {
				t := turnOf(*d.Turn)
				out.Turn = &t
			}
			if d.Part != nil {
				p := partOf(*d.Part, t.Started)
				out.Part = &p
			}
			if !send(out) {
				return
			}
		case <-ping.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil || rc.Flush() != nil {
				return
			}
		}
	}
}
