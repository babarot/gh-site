// Package agent runs an AI's CLI the user is logged in to, for one turn of
// a conversation at a time: what every CLI's adapter answers to, and how
// its process is started and stopped.
//
// A CLI runs at a level. Restricted, the default: in an empty working
// directory, with none of the user's settings, no built-in tool (no shell,
// no file reading, no web), and only gh-site's MCP tools, which read GitHub
// and propose changes but make none. Read: in the repository's clone, with
// the file reading tools as well, confined to it. Terminal: in the clone,
// as the user runs it in a terminal, asking the user in the browser before
// each use of a tool their settings do not allow. Whatever the level, the
// environment it gets has no GitHub token.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
)

// Request is one turn: the prompt, and what the CLI runs with.
type Request struct {
	// Session is the CLI's session to go on with; empty starts one.
	Session string
	// Level is how much the CLI may do: Restricted, Read or Terminal.
	Level string
	// Dir is the working directory: empty, made by gh-site, when
	// restricted; else the repository's clone.
	Dir string
	// Temp is the CLI's own temporary directory, empty and gh-site's: a CLI
	// lets its file tools read its temporary directory wherever it is
	// confined, and the one it uses by default holds what other sessions
	// left there.
	Temp string
	// Instructions are added to the CLI's system prompt.
	Instructions string
	// MCP starts gh-site's MCP server on stdio for the CLI.
	MCP Command
	// Tools are the names of gh-site's MCP tools the CLI may call.
	Tools  []string
	Prompt string
}

// Command is a program and its arguments.
type Command struct {
	Path string
	Args []string
}

// The levels a CLI runs at.
const (
	Restricted = "restricted"
	Read       = "read"
	Terminal   = "terminal"
)

// Levels are the levels, the narrowest first.
var Levels = []string{Restricted, Read, Terminal}

// Wider says whether level a lets the CLI do more than b.
func Wider(a, b string) bool {
	return slices.Index(Levels, a) > slices.Index(Levels, b)
}

// ApproveTool is the gh-site tool a CLI at Terminal asks whether it may
// use a tool.
const ApproveTool = "approve_tool_use"

// MCPServer is the name gh-site's MCP server is given in a CLI's config.
const MCPServer = "gh-site"

// Kind is what an Event says.
type Kind int

const (
	// Session is the CLI's session this turn is in, with Session; sent
	// before anything else.
	Session Kind = iota
	// Text is more of the answer, with Text.
	Text
	// ToolUse is a tool the AI called, with Tool (its ID, name and
	// input).
	ToolUse
	// ToolResult is what a tool answered, with Tool (its ID, Result and
	// whether it failed).
	ToolResult
)

// Event is something a CLI said during a turn.
type Event struct {
	Kind    Kind
	Session string
	Text    string
	Tool    Tool
}

// Tool is a call of a tool and what it answered.
type Tool struct {
	ID string
	// Name is the tool's name as gh-site's MCP server has it
	// (search_items), or as the CLI has it for one that is not gh-site's.
	Name    string
	Input   json.RawMessage
	Result  string
	IsError bool
}

// Agent is an AI's CLI.
type Agent interface {
	// ID names it in the API and the config: claude, copilot.
	ID() string
	// Name is what the user sees: Claude Code.
	Name() string
	// Levels are the levels it can run at.
	Levels() []string
	// Turn sends req.Prompt and calls emit with what the CLI says, in
	// order, until the answer ends. It returns the session the turn was
	// in. ErrNoSession means req.Session could not be gone on with.
	Turn(ctx context.Context, req Request, emit func(Event)) (session string, err error)
	// Close stops what the agent keeps running between turns.
	Close() error
}

// ErrNoSession is returned by Turn when the CLI has no session by the
// request's ID any more: the conversation goes on in a new one.
var ErrNoSession = errors.New("the CLI no longer has this conversation's session")
