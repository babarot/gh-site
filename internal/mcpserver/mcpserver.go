// Package mcpserver is gh-site's MCP server: tools an AI's CLI calls to
// read what gh-site reads from GitHub, and to propose changes the user
// reviews and runs. No tool writes to GitHub.
//
// It is served at /mcp, behind a token: one for each conversation gh-site
// starts, and one for an AI the user runs themselves, outside gh-site's
// pages. gh site mcp relays a CLI's stdio to it.
package mcpserver

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/babarot/gh-site/internal/inbox"
	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/model"
	"github.com/babarot/gh-site/internal/syncer"
)

// Backend reads issues, pull requests and lists, through the cache and
// the scheduler like the pages do.
type Backend interface {
	Viewer(ctx context.Context) (model.Viewer, error)
	List(ctx context.Context, q string, limit, page int) (syncer.List, error)
	Issue(ctx context.Context, repo string, number int) (syncer.IssueView, error)
	Pull(ctx context.Context, repo string, number int) (syncer.PullView, error)
	Diff(ctx context.Context, repo string, number int, head string) (model.Diff, error)
	DiffFile(ctx context.Context, repo string, number int, base, head string, i int) (model.DiffFile, error)
	Repos() (syncer.Repos, error)
}

// Local is what only this machine keeps: the favorites and what was
// opened lately.
type Local interface {
	Favorites() ([]string, error)
	Recent(kind string, n int) ([]string, error)
}

// Inbox is the user's notifications.
type Inbox interface {
	Get() (inbox.View, error)
}

// Publisher tells the open pages what changed.
type Publisher interface {
	Publish(kind, key string)
}

// ToolUse is what a CLI gh-site started asks to run.
type ToolUse struct {
	Tool  string
	Input map[string]any
}

// Approver asks the user of a conversation whether a tool may be used,
// and waits for the answer.
type Approver interface {
	Approve(ctx context.Context, conversation string, use ToolUse) (allow bool, why string, err error)
}

// ChangedProposals is the event of a proposal made or dismissed, keyed by
// its conversation; empty for the AI outside gh-site.
const ChangedProposals = "proposals"

// Name is the server's name, which a CLI puts before its tools' names.
const Name = "gh-site"

// Server holds the tokens, the proposals made, and what the tools read.
type Server struct {
	b     Backend
	local Local
	in    Inbox
	pub   Publisher
	log   *slog.Logger
	now   func() time.Time
	// version is gh-site's, which the server says it is.
	version string

	mu sync.Mutex
	// external is the hash of the token of an AI outside gh-site.
	external []byte
	// tokens are the conversations of the tokens, by their hash.
	tokens    map[string]string
	approver  Approver
	proposals []Proposal
	seq       int
}

// New makes the server. external is the token of an AI outside gh-site.
func New(b Backend, local Local, in Inbox, pub Publisher, log *slog.Logger, external, version string) *Server {
	h := sha256.Sum256([]byte(external))
	return &Server{b: b, local: local, in: in, pub: pub, log: log, now: time.Now, version: version,
		external: h[:], tokens: map[string]string{}}
}

// NewToken makes a token for the conversation id, to give its CLI.
func NewToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func hash(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// Open makes a token for the conversation id. The calls made with it are
// that conversation's: its proposals, its approvals.
func (s *Server) Open(conversation string) (string, error) {
	if conversation == "" {
		return "", errors.New("a conversation needs an ID")
	}
	t, err := NewToken()
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.tokens[hash(t)] = conversation
	s.mu.Unlock()
	return t, nil
}

// Close takes the conversation's tokens and proposals away.
func (s *Server) Close(conversation string) {
	s.mu.Lock()
	for k, c := range s.tokens {
		if c == conversation {
			delete(s.tokens, k)
		}
	}
	s.proposals = slices.DeleteFunc(s.proposals, func(p Proposal) bool { return p.Conversation == conversation })
	s.mu.Unlock()
}

// SetApprover sets who asks the user of a conversation about a tool use.
func (s *Server) SetApprover(a Approver) {
	s.mu.Lock()
	s.approver = a
	s.mu.Unlock()
}

// caller is who a token is: a conversation, or with external set, the AI
// outside gh-site.
type caller struct {
	conversation string
	external     bool
}

// who is the caller of the token, if it is one.
func (s *Server) who(token string) (caller, bool) {
	if token == "" {
		return caller{}, false
	}
	h := sha256.Sum256([]byte(token))
	s.mu.Lock()
	defer s.mu.Unlock()
	if subtle.ConstantTimeCompare(h[:], s.external) == 1 {
		return caller{external: true}, true
	}
	c, ok := s.tokens[hex.EncodeToString(h[:])]
	return caller{conversation: c}, ok
}

type callerKey struct{}

// Handler serves MCP to a CLI that sends a token as a bearer: no cookie,
// and no Origin, which a browser's page would send.
func (s *Server) Handler() http.Handler {
	h := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		c, _ := r.Context().Value(callerKey{}).(caller)
		return s.server(c)
	}, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		c, known := s.who(strings.TrimSpace(token))
		if !ok || !known {
			w.Header().Set("WWW-Authenticate", `Bearer realm="gh-site"`)
			http.Error(w, "no token, or not one of gh-site's", http.StatusUnauthorized)
			return
		}
		if r.Header.Get("Origin") != "" {
			http.Error(w, "a page in a browser may not call /mcp", http.StatusForbidden)
			return
		}
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), callerKey{}, c)))
	})
}

// server is an MCP server for one caller: the tools, bound to it.
func (s *Server) server(c caller) *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: Name, Version: s.version}, &mcp.ServerOptions{Instructions: instructions})
	s.addTools(srv, c)
	return srv
}

const instructions = `gh-site reads GitHub issues and pull requests for the user, from its cache when it is fresh. Use search_items to find them with GitHub's search syntax, get_item and get_diff to read one, list_repos, list_inbox and viewer for the rest. None of these change anything. To change issues or pull requests, call propose_actions: the user sees the proposal in gh-site, reviews it and runs it there. For a pull request, pass the head_ref_oid you read with get_item, so what runs is what you read. Each result says when its data was read from GitHub.`

// Proposal is a change an AI proposed, for the user to review and run.
type Proposal struct {
	ID string
	// Conversation is the one it was made in; empty for the AI outside
	// gh-site.
	Conversation string
	Op           string
	Label, Body  string
	Project      string
	Field        string
	Option       string
	Summary      string
	Items        []ProposedItem
	Created      time.Time
}

// ProposedItem is an item of a proposal, as the AI read it.
type ProposedItem struct {
	Repo   string
	Number int
	ID     string
	PR     bool
	Title  string
	// Head is the commit of a pull request the AI read.
	Head string
}

// keepProposals is how many proposals are kept for each conversation.
const keepProposals = 50

// Proposals are the proposals made in the conversation, newest first;
// those of the AI outside gh-site for "".
func (s *Server) Proposals(conversation string) []Proposal {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Proposal
	for _, p := range slices.Backward(s.proposals) {
		if p.Conversation == conversation {
			out = append(out, p)
		}
	}
	return out
}

// Dismiss takes the proposal id away.
func (s *Server) Dismiss(id string) bool {
	s.mu.Lock()
	i := slices.IndexFunc(s.proposals, func(p Proposal) bool { return p.ID == id })
	var conv string
	if i >= 0 {
		conv = s.proposals[i].Conversation
		s.proposals = slices.Delete(s.proposals, i, i+1)
	}
	s.mu.Unlock()
	if i >= 0 {
		s.pub.Publish(ChangedProposals, conv)
	}
	return i >= 0
}

func (s *Server) propose(p Proposal) Proposal {
	s.mu.Lock()
	s.seq++
	p.ID = strconv.FormatInt(s.now().UnixMilli(), 36) + "-" + strconv.Itoa(s.seq)
	p.Created = s.now()
	s.proposals = append(s.proposals, p)
	n := 0
	for i, q := range slices.Backward(s.proposals) {
		if q.Conversation == p.Conversation {
			if n++; n > keepProposals {
				s.proposals = slices.Delete(s.proposals, i, i+1)
			}
		}
	}
	s.mu.Unlock()
	s.pub.Publish(ChangedProposals, p.Conversation)
	s.log.Info("action proposed", "proposal", p.ID, "op", p.Op, "items", len(p.Items), "external", p.Conversation == "")
	return p
}

func (s *Server) approverOf() Approver {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.approver
}

// logCall logs a tool's call: its name, not what it was asked. Nor is a
// failure's error logged, which may repeat what the AI passed; a read that
// failed on GitHub's side is logged where it was read.
func (s *Server) logCall(tool string, c caller, start time.Time, err error) {
	attrs := []any{"tool", tool, "external", c.external, logging.KeyDurationMS, time.Since(start).Milliseconds()}
	if err != nil {
		s.log.Info("mcp tool failed", attrs...)
		return
	}
	s.log.Debug("mcp tool", attrs...)
}
