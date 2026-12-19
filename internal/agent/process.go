package agent

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"
)

// secrets are the environment variables a CLI is never given: GitHub's
// tokens, which it must not be able to write with, and gh-site's own.
var secrets = []string{"GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"}

// Env is env without the variables a CLI is never given, with set added
// (each as NAME=value, in place of any of that name).
func Env(env []string, set ...string) []string {
	drop := func(name string) bool {
		if strings.HasPrefix(name, "GH_SITE_") {
			return true
		}
		if slices.Contains(secrets, name) {
			return true
		}
		for _, kv := range set {
			if n, _, _ := strings.Cut(kv, "="); n == name {
				return true
			}
		}
		return false
	}
	out := make([]string, 0, len(env)+len(set))
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if !drop(name) {
			out = append(out, kv)
		}
	}
	return append(out, set...)
}

// Prepare makes cmd run in a process group of its own, with the
// environment of this process less the secrets (plus set): stopping it
// stops what it started, such as its MCP servers. A cmd made with
// exec.CommandContext stops its group when the context ends.
func Prepare(cmd *exec.Cmd, set ...string) {
	cmd.Env = Env(os.Environ(), set...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if cmd.Cancel != nil {
		cmd.Cancel = func() error { return Kill(cmd) }
		cmd.WaitDelay = 5 * time.Second
	}
}

// Kill stops cmd's process group: politely, then for good a moment later.
func Kill(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	pg := -cmd.Process.Pid
	err := syscall.Kill(pg, syscall.SIGTERM)
	time.AfterFunc(2*time.Second, func() { _ = syscall.Kill(pg, syscall.SIGKILL) })
	return err
}

// ToolName is a tool's name without a CLI's prefix for gh-site's MCP
// server: mcp__gh-site__search_items (Claude Code) and gh-site-search_items
// (Copilot CLI) are search_items.
func ToolName(name string) string {
	for _, p := range []string{"mcp__" + MCPServer + "__", MCPServer + "-", MCPServer + "/"} {
		if s, ok := strings.CutPrefix(name, p); ok {
			return s
		}
	}
	return name
}
