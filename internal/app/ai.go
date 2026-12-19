package app

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/babarot/gh-site/internal/agent"
	"github.com/babarot/gh-site/internal/agent/claude"
	"github.com/babarot/gh-site/internal/agent/copilot"
	"github.com/babarot/gh-site/internal/config"
	"github.com/babarot/gh-site/internal/conversation"
	"github.com/babarot/gh-site/internal/github"
	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/mcpserver"
	"github.com/babarot/gh-site/internal/sanitize"
	"github.com/babarot/gh-site/internal/workspace"
)

// agents are the AI CLIs found on PATH, the config's choice first.
func agents(cfg config.Config, log *slog.Logger) []agent.Agent {
	var out []agent.Agent
	for _, id := range config.Agents {
		p, err := exec.LookPath(id)
		if err != nil {
			continue
		}
		switch id {
		case "claude":
			out = append(out, &claude.Agent{Path: p})
		case "copilot":
			out = append(out, &copilot.Agent{Path: p, Home: filepath.Join(logging.StateDir(), "copilot"), Log: log})
		}
	}
	slices.SortStableFunc(out, func(a, b agent.Agent) int {
		switch {
		case a.ID() == cfg.Agent:
			return -1
		case b.ID() == cfg.Agent:
			return 1
		}
		return 0
	})
	return out
}

// clones are the directories the user keeps clones under: the config's,
// else ghq's roots, else ~/src.
func clones(cfg config.Config) []string {
	if len(cfg.Clones) > 0 {
		return cfg.Clones
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "ghq", "root", "--all").Output(); err == nil {
		var roots []string
		for l := range strings.Lines(string(out)) {
			if l = strings.TrimSpace(l); filepath.IsAbs(l) {
				roots = append(roots, l)
			}
		}
		if len(roots) > 0 {
			return roots
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		return []string{filepath.Join(home, "src")}
	}
	return nil
}

// conversations makes the Manager of the conversations with an AI.
func conversations(cfg config.Config, gh *github.Client, tokens conversation.Tokens, st conversation.Store, pub conversation.Publisher, port int, log *slog.Logger) (*conversation.Manager, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	w := &workspace.Workspace{Dir: filepath.Join(logging.StateDir(), "workspaces"), Clones: clones(cfg), Host: gh.Host(), Files: gh, Log: log}
	if cfg.HomeInstructions {
		w.Home, _ = os.UserHomeDir()
	}
	return conversation.New(conversation.Options{
		Agents: agents(cfg, log), Store: st, Tokens: tokens, Work: w, Pub: pub, Log: log,
		MCP:      agent.Command{Path: exe, Args: []string{"mcp", "--port", strconv.Itoa(port)}},
		Dir:      filepath.Join(logging.StateDir(), "conversations"),
		Markdown: sanitize.Options{Host: gh.Host()},
	}), nil
}

// approver asks the user of a conversation, for approve_tool_use.
type approver struct{ m *conversation.Manager }

func (a approver) Approve(ctx context.Context, id string, use mcpserver.ToolUse) (bool, string, error) {
	return a.m.Approve(ctx, id, use.Tool, use.Input)
}
