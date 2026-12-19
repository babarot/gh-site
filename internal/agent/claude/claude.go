// Package claude runs Claude Code (claude) for a turn: a process for each,
// going on with the session by --resume. Starting one takes a few tenths of
// a second, less than the API's own wait varies, and a process that ends
// with its turn needs no looking after between turns.
package claude

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/babarot/gh-site/internal/agent"
)

// Agent is Claude Code.
type Agent struct {
	// Path is the claude executable.
	Path string
}

func (a *Agent) ID() string   { return "claude" }
func (a *Agent) Name() string { return "Claude Code" }

// Levels are every level.
func (a *Agent) Levels() []string { return agent.Levels }
func (a *Agent) Close() error     { return nil }

// Args are the command line of a turn, the prompt aside, which is sent on
// stdin. Restricted and at Read, each flag keeps the user's own setup out:
// their settings and hooks, their MCP servers, the memory it keeps, the
// built-in tools but the file reading ones at Read. At Terminal, the
// user's setup is used, as in a terminal, with gh-site's MCP server added.
// The permission mode is always given: left out, the user's default mode
// would decide, which may allow anything.
func Args(req agent.Request) ([]string, error) {
	mcp, err := json.Marshal(map[string]any{"mcpServers": map[string]any{
		agent.MCPServer: map[string]any{"type": "stdio", "command": req.MCP.Path, "args": req.MCP.Args},
	}})
	if err != nil {
		return nil, err
	}
	allowed := make([]string, len(req.Tools))
	for i, t := range req.Tools {
		allowed[i] = "mcp__" + agent.MCPServer + "__" + t
	}
	args := []string{"-p", "--output-format", "stream-json", "--verbose", "--include-partial-messages"}
	switch req.Level {
	case agent.Restricted, "":
		args = append(args,
			"--setting-sources=", "--settings", `{"autoMemoryEnabled":false}`,
			"--tools=", "--strict-mcp-config", "--mcp-config", string(mcp),
			"--permission-mode", "dontAsk", "--allowedTools", strings.Join(allowed, ","))
	case agent.Read:
		// --restricted confines the file tools to the working directory,
		// the clone; dontAsk refuses anything not allowed
		if !filepath.IsAbs(req.Dir) {
			return nil, fmt.Errorf("no clone to read: %q", req.Dir)
		}
		args = append(args,
			"--restricted", "--setting-sources=", "--settings", `{"autoMemoryEnabled":false}`,
			"--tools=Read,Grep,Glob", "--strict-mcp-config", "--mcp-config", string(mcp),
			"--permission-mode", "dontAsk", "--allowedTools", strings.Join(append(allowed, "Read(/"+filepath.ToSlash(req.Dir)+"/**)"), ","))
	case agent.Terminal:
		// the user's settings, tools and MCP servers, with gh-site's added;
		// manual, whatever the user's default mode is, so that what their
		// settings do not allow is asked in the browser
		args = append(args,
			"--mcp-config", string(mcp),
			"--permission-mode", "manual", "--permission-prompt-tool", "mcp__"+agent.MCPServer+"__"+agent.ApproveTool,
			"--allowedTools", strings.Join(allowed, ","))
	default:
		return nil, fmt.Errorf("no such level %q", req.Level)
	}
	args = append(args, "--disable-slash-commands")
	if req.Instructions != "" {
		args = append(args, "--append-system-prompt", req.Instructions)
	}
	if req.Session != "" {
		args = append(args, "--resume", req.Session)
	}
	return args, nil
}

// Turn runs claude for req.
func (a *Agent) Turn(ctx context.Context, req agent.Request, emit func(agent.Event)) (string, error) {
	args, err := Args(req)
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, a.Path, args...)
	cmd.Dir = req.Dir
	var env []string
	if req.Temp != "" {
		env = append(env, "CLAUDE_CODE_TMPDIR="+req.Temp)
	}
	agent.Prepare(cmd, env...)
	cmd.Stdin = strings.NewReader(req.Prompt)
	var stderr bytes.Buffer
	cmd.Stderr = &limited{w: &stderr, n: 8 << 10}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("start claude: %w", err)
	}
	session, res, rerr := Read(out, emit)
	werr := cmd.Wait()
	switch {
	case ctx.Err() != nil:
		return session, ctx.Err()
	case res != nil && res.StartupFailure == "resume_target_not_found":
		return session, agent.ErrNoSession
	case rerr != nil:
		return session, rerr
	case res == nil:
		return session, fmt.Errorf("claude ended with no answer: %w: %s", werr, firstLine(stderr.String()))
	case res.IsError:
		return session, fmt.Errorf("claude: %s", res.message())
	}
	return session, nil
}

// Result is the last line of claude's stream.
type Result struct {
	Subtype        string   `json:"subtype"`
	IsError        bool     `json:"is_error"`
	Result         string   `json:"result"`
	Errors         []string `json:"errors"`
	StartupFailure string   `json:"startup_failure_reason"`
}

func (r *Result) message() string {
	if len(r.Errors) > 0 {
		return strings.Join(r.Errors, "; ")
	}
	if r.Result != "" {
		return firstLine(r.Result)
	}
	return r.Subtype
}

type line struct {
	Type      string          `json:"type"`
	Subtype   string          `json:"subtype"`
	SessionID string          `json:"session_id"`
	Event     json.RawMessage `json:"event"`
	Message   struct {
		Content []block `json:"content"`
	} `json:"message"`
}

type block struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

type streamEvent struct {
	Type  string `json:"type"`
	Delta struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"delta"`
}

// Read reads claude's stream-json from r, calling emit for what it says,
// and returns its session and the result it ended with (nil if none).
func Read(r io.Reader, emit func(agent.Event)) (string, *Result, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
	var session string
	var res *Result
	for sc.Scan() {
		b := sc.Bytes()
		var l line
		if err := json.Unmarshal(b, &l); err != nil {
			continue
		}
		if session == "" && l.SessionID != "" && l.Type == "system" {
			session = l.SessionID
			emit(agent.Event{Kind: agent.Session, Session: session})
		}
		switch l.Type {
		case "stream_event":
			var e streamEvent
			if json.Unmarshal(l.Event, &e) == nil && e.Type == "content_block_delta" && e.Delta.Type == "text_delta" && e.Delta.Text != "" {
				emit(agent.Event{Kind: agent.Text, Text: e.Delta.Text})
			}
		case "assistant":
			for _, c := range l.Message.Content {
				if c.Type == "tool_use" {
					emit(agent.Event{Kind: agent.ToolUse, Tool: agent.Tool{ID: c.ID, Name: agent.ToolName(c.Name), Input: c.Input}})
				}
			}
		case "user":
			for _, c := range l.Message.Content {
				if c.Type == "tool_result" {
					emit(agent.Event{Kind: agent.ToolResult, Tool: agent.Tool{ID: c.ToolUseID, Result: content(c.Content), IsError: c.IsError}})
				}
			}
		case "result":
			res = &Result{}
			if err := json.Unmarshal(b, res); err != nil {
				return session, nil, err
			}
			if session == "" {
				var s struct {
					SessionID string `json:"session_id"`
				}
				_ = json.Unmarshal(b, &s)
				session = s.SessionID
			}
		}
	}
	if err := sc.Err(); err != nil {
		return session, res, err
	}
	return session, res, nil
}

// content is a tool result's text: a string, or the text of its blocks.
func content(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var bs []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &bs) != nil {
		return ""
	}
	var parts []string
	for _, b := range bs {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return s
}

// limited writes no more than n bytes to w.
type limited struct {
	w io.Writer
	n int
}

func (l *limited) Write(p []byte) (int, error) {
	if l.n > 0 {
		k := min(len(p), l.n)
		_, _ = l.w.Write(p[:k])
		l.n -= k
	}
	return len(p), nil
}

var _ agent.Agent = (*Agent)(nil)
