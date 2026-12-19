// Package copilot runs Copilot CLI (copilot) over the Agent Client
// Protocol: one process, kept running, holds the sessions of every
// conversation. Starting copilot for each turn costs seconds where a
// running one answers in under one.
//
// Copilot CLI takes no system prompt: a turn's instructions are written to
// AGENTS.md in its working directory, which gh-site made and keeps
// otherwise empty. Its home is a directory of gh-site's own, so none of
// the user's settings, agents or MCP servers is read; the login is kept in
// the system's keychain, which it still finds.
package copilot

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/babarot/gh-site/internal/agent"
)

// Agent is Copilot CLI.
type Agent struct {
	// Path is the copilot executable.
	Path string
	// Home is the COPILOT_HOME it runs with: gh-site's, not the user's.
	Home string
	Log  *slog.Logger

	mu sync.Mutex
	p  *proc
}

func (a *Agent) ID() string   { return "copilot" }
func (a *Agent) Name() string { return "Copilot CLI" }

// Levels: Copilot CLI runs only restricted. Its process is shared by every
// conversation and is started with the tools it may show, and its home is
// gh-site's, so it has none of the user's settings to run as in a
// terminal.
func (a *Agent) Levels() []string { return []string{agent.Restricted} }

// Close stops the process.
func (a *Agent) Close() error {
	a.mu.Lock()
	p := a.p
	a.p = nil
	a.mu.Unlock()
	if p != nil {
		p.stop()
	}
	return nil
}

// Args are the command line of the process. The tools the model sees are
// only gh-site's, listed: turning off the built-in MCP servers leaves the
// built-in tools and the user's MCP servers, and a tool refused when it
// is used ends the turn.
func Args(tools []string) []string {
	avail := make([]string, len(tools))
	for i, t := range tools {
		avail[i] = agent.MCPServer + "/" + t
	}
	return []string{"--acp", "--disable-builtin-mcps", "--available-tools=" + strings.Join(avail, ","), "--no-ask-user", "--no-auto-update"}
}

// Turn sends req.Prompt in the session req.Session, loading it into the
// process or making it first.
func (a *Agent) Turn(ctx context.Context, req agent.Request, emit func(agent.Event)) (string, error) {
	if err := os.WriteFile(filepath.Join(req.Dir, "AGENTS.md"), []byte(req.Instructions), 0o600); err != nil {
		return "", err
	}
	p, err := a.proc(ctx, req.Tools)
	if err != nil {
		return "", err
	}
	session := req.Session
	if !p.has(session) {
		mcp := []map[string]any{{"name": agent.MCPServer, "command": req.MCP.Path, "args": req.MCP.Args, "env": []any{}}}
		if session == "" {
			var r struct {
				SessionID string `json:"sessionId"`
			}
			if err := p.call(ctx, "session/new", map[string]any{"cwd": req.Dir, "mcpServers": mcp}, &r); err != nil {
				return "", fmt.Errorf("copilot: new session: %w", err)
			}
			session = r.SessionID
		} else if err := p.call(ctx, "session/load", map[string]any{"sessionId": session, "cwd": req.Dir, "mcpServers": mcp}, nil); err != nil {
			if re, ok := errors.AsType[*rpcError](err); ok && re.Code == notFound {
				return "", agent.ErrNoSession
			}
			return "", fmt.Errorf("copilot: load session: %w", err)
		}
		p.add(session)
	}
	emit(agent.Event{Kind: agent.Session, Session: session})
	p.listen(session, emit)
	defer p.listen(session, nil)
	done := make(chan error, 1)
	go func() {
		done <- p.call(context.WithoutCancel(ctx), "session/prompt", map[string]any{"sessionId": session, "prompt": []map[string]any{{"type": "text", "text": req.Prompt}}}, nil)
	}()
	select {
	case err := <-done:
		return session, err
	case <-ctx.Done():
		// asked to stop, copilot ends the prompt; one that does not, or
		// does not read what it is sent, is stopped, with the turns of
		// other conversations it runs
		p.notify("session/cancel", map[string]any{"sessionId": session})
		select {
		case err := <-done:
			_ = err // what a stopped prompt answers
		case <-time.After(5 * time.Second):
			a.drop(p)
		}
		return session, ctx.Err()
	}
}

// drop stops p and forgets it, so the next turn starts another.
func (a *Agent) drop(p *proc) {
	a.mu.Lock()
	if a.p == p {
		a.p = nil
	}
	a.mu.Unlock()
	p.stop()
}

// proc is the running process, started if there is none or it was
// started for other tools.
func (a *Agent) proc(ctx context.Context, tools []string) (*proc, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.p != nil && !a.p.dead() && slices.Equal(a.p.tools, tools) {
		return a.p, nil
	}
	if a.p != nil {
		a.p.stop()
		a.p = nil
	}
	if err := os.MkdirAll(a.Home, 0o700); err != nil {
		return nil, err
	}
	cmd := exec.Command(a.Path, Args(tools)...)
	// each session has its own working directory; the process's own is
	// gh-site's too, never where gh-site was started (a clone, often)
	cmd.Dir = a.Home
	agent.Prepare(cmd, "COPILOT_HOME="+a.Home)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start copilot: %w", err)
	}
	p := &proc{cmd: cmd, in: in, tools: slices.Clone(tools), log: a.Log, waiting: map[int]chan reply{}, listeners: map[string]func(agent.Event){}, sessions: map[string]bool{}, exited: make(chan struct{})}
	go p.read(out)
	go func() {
		_ = cmd.Wait()
		close(p.exited)
	}()
	ictx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	err = p.call(ictx, "initialize", map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{"_meta": map[string]any{"github.com/copilot": map[string]any{"interactive": false}}},
		"clientInfo":         map[string]any{"name": "gh-site", "version": "1"},
	}, nil)
	if err != nil {
		p.stop()
		return nil, fmt.Errorf("copilot: initialize: %w", err)
	}
	a.p = p
	return p, nil
}

// proc is copilot --acp, running.
type proc struct {
	cmd   *exec.Cmd
	in    io.WriteCloser
	tools []string
	log   *slog.Logger

	// wmu is held while a message is written; mu while the maps are
	// read or changed
	wmu       sync.Mutex
	mu        sync.Mutex
	next      int
	waiting   map[int]chan reply
	listeners map[string]func(agent.Event)
	sessions  map[string]bool
	// tools are the calls of each session, by ID, so that an update is
	// told with the tool's name.
	calls  map[string]string
	exited chan struct{}
}

type reply struct {
	result json.RawMessage
	err    error
}

// notFound is the error session/load answers for a session it has not.
const notFound = -32002

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return fmt.Sprintf("%s (%d)", e.Message, e.Code) }

func (p *proc) dead() bool {
	select {
	case <-p.exited:
		return true
	default:
		return false
	}
}

func (p *proc) stop() {
	_ = p.in.Close()
	_ = agent.Kill(p.cmd)
}

func (p *proc) has(session string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return session != "" && p.sessions[session]
}

func (p *proc) add(session string) {
	p.mu.Lock()
	p.sessions[session] = true
	p.mu.Unlock()
}

func (p *proc) listen(session string, f func(agent.Event)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if f == nil {
		delete(p.listeners, session)
		return
	}
	p.listeners[session] = f
}

// write sends v, giving up when ctx ends: a copilot that does not read
// what it is sent is stopped then, which ends the write.
func (p *proc) write(ctx context.Context, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() {
		p.wmu.Lock()
		defer p.wmu.Unlock()
		_, err := p.in.Write(append(b, '\n'))
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-p.exited:
		return errors.New("copilot stopped")
	case <-ctx.Done():
		p.stop()
		return ctx.Err()
	}
}

// answer writes v, waiting no longer than a few seconds.
func (p *proc) answer(v any) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = p.write(ctx, v)
}

func (p *proc) notify(method string, params any) {
	p.answer(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

// call sends a request and waits for its reply into out.
func (p *proc) call(ctx context.Context, method string, params, out any) error {
	ch := make(chan reply, 1)
	p.mu.Lock()
	p.next++
	id := p.next
	p.waiting[id] = ch
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.waiting, id)
		p.mu.Unlock()
	}()
	if err := p.write(ctx, map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		return err
	}
	select {
	case r := <-ch:
		if r.err != nil {
			return r.err
		}
		if out != nil {
			return json.Unmarshal(r.result, out)
		}
		return nil
	case <-p.exited:
		return errors.New("copilot stopped")
	case <-ctx.Done():
		return ctx.Err()
	}
}

type message struct {
	ID     *json.RawMessage `json:"id"`
	Method string           `json:"method"`
	Params json.RawMessage  `json:"params"`
	Result json.RawMessage  `json:"result"`
	Error  *rpcError        `json:"error"`
}

func (p *proc) read(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
	for sc.Scan() {
		var m message
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			continue
		}
		switch {
		case m.Method == "" && m.ID != nil:
			var id int
			if json.Unmarshal(*m.ID, &id) != nil {
				continue
			}
			p.mu.Lock()
			ch := p.waiting[id]
			p.mu.Unlock()
			if ch != nil {
				var err error
				if m.Error != nil {
					err = m.Error
				}
				ch <- reply{result: m.Result, err: err}
			}
		case m.Method == "session/update":
			p.update(m.Params)
		case m.Method == "session/request_permission" && m.ID != nil:
			go p.permit(*m.ID, m.Params)
		case m.ID != nil:
			go p.answer(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32601, "message": "not supported"}})
		}
	}
}

type update struct {
	SessionID string `json:"sessionId"`
	Update    struct {
		Kind       string          `json:"sessionUpdate"`
		Content    json.RawMessage `json:"content"`
		ToolCallID string          `json:"toolCallId"`
		Title      string          `json:"title"`
		Status     string          `json:"status"`
		RawInput   json.RawMessage `json:"rawInput"`
		RawOutput  json.RawMessage `json:"rawOutput"`
	} `json:"update"`
}

func (p *proc) update(raw json.RawMessage) {
	var u update
	if json.Unmarshal(raw, &u) != nil {
		return
	}
	p.mu.Lock()
	emit := p.listeners[u.SessionID]
	if p.calls == nil {
		p.calls = map[string]string{}
	}
	p.mu.Unlock()
	if emit == nil {
		return
	}
	switch v := u.Update; v.Kind {
	case "agent_message_chunk":
		var c struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(v.Content, &c) == nil && c.Type == "text" && c.Text != "" {
			emit(agent.Event{Kind: agent.Text, Text: c.Text})
		}
	case "tool_call":
		emit(agent.Event{Kind: agent.ToolUse, Tool: agent.Tool{ID: v.ToolCallID, Name: agent.ToolName(v.Title), Input: v.RawInput}})
		if v.Status == "completed" || v.Status == "failed" {
			emit(agent.Event{Kind: agent.ToolResult, Tool: agent.Tool{ID: v.ToolCallID, Result: toolText(v.Content, v.RawOutput), IsError: v.Status == "failed"}})
		}
	case "tool_call_update":
		if v.Status == "completed" || v.Status == "failed" {
			emit(agent.Event{Kind: agent.ToolResult, Tool: agent.Tool{ID: v.ToolCallID, Result: toolText(v.Content, v.RawOutput), IsError: v.Status == "failed"}})
		}
	}
}

// toolText is what a tool answered: the text of its content, else its raw
// output.
func toolText(content, raw json.RawMessage) string {
	var cs []struct {
		Type    string `json:"type"`
		Content struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	var parts []string
	if json.Unmarshal(content, &cs) == nil {
		for _, c := range cs {
			if c.Content.Type == "text" {
				parts = append(parts, c.Content.Text)
			}
		}
	}
	if len(parts) > 0 {
		return strings.Join(parts, "\n")
	}
	var o struct {
		Content string `json:"content"`
	}
	if json.Unmarshal(raw, &o) == nil && o.Content != "" {
		return o.Content
	}
	return string(raw)
}

// permit answers a question whether a tool may be used: yes once for
// gh-site's own tools, which are all the model is shown, and no for
// anything else. The question names an MCP tool without its server.
func (p *proc) permit(id json.RawMessage, raw json.RawMessage) {
	var q struct {
		ToolCall struct {
			Title string `json:"title"`
			Kind  string `json:"kind"`
		} `json:"toolCall"`
		Options []struct {
			OptionID string `json:"optionId"`
			Kind     string `json:"kind"`
		} `json:"options"`
	}
	_ = json.Unmarshal(raw, &q)
	ours := q.ToolCall.Kind == "other" && slices.Contains(p.tools, agent.ToolName(q.ToolCall.Title))
	want := "reject_once"
	if ours {
		want = "allow_once"
	}
	outcome := map[string]any{"outcome": "cancelled"} //nolint:misspell // the protocol's spelling
	for _, o := range q.Options {
		if o.Kind == want {
			outcome = map[string]any{"outcome": "selected", "optionId": o.OptionID}
		}
	}
	if !ours {
		p.log.Warn("copilot asked to use a tool gh-site does not offer", "tool", q.ToolCall.Kind)
	}
	p.answer(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"outcome": outcome}})
}

var _ agent.Agent = (*Agent)(nil)
