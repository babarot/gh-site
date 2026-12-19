# Architecture

gh-site is split into packages by layer. A package imports only packages of lower layers, and only the outside modules listed for it. The table below is what `arch_test.go` checks; `go test -run TestArchitectureDoc -update` rewrites it from the test, and the test fails when the two differ.

<!-- layers:start -->
| Layer | Package | Does | May import | Outside modules |
|---|---|---|---|---|
| 0 | `internal/version` | The release version, which tagpr updates | - | - |
| 0 | `internal/logging` | The slog logger, the log file, and the state directory it is in | - | - |
| 0 | `internal/model` | What is known of GitHub, passed between the packages | - | - |
| 1 | `internal/diff` | Reads git's unified diff: splits it by file, and a file into hunks and lines | `internal/model` | - |
| 1 | `internal/config` | The user's config file, which gh-site reads and never writes | - | `github.com/pelletier/go-toml/v2` |
| 1 | `internal/sched` | When each request to GitHub may go: priorities, how many at once, the gap between writes, and GitHub's rate limits | - | - |
| 1 | `internal/agent` | What an AI CLI's adapter answers to, and how its process is started and stopped: its own process group, no GitHub token | - | - |
| 2 | `internal/agent/claude` | Claude Code for a turn: a process each, going on with the session by --resume, with none of the user's settings or tools | `internal/agent` | - |
| 2 | `internal/agent/copilot` | Copilot CLI over the Agent Client Protocol: one process holds every conversation's session, shown only gh-site's tools | `internal/agent` | - |
| 2 | `internal/github` | The only way to GitHub: GraphQL and REST, every request through the scheduler | `internal/model`, `internal/logging`, `internal/sched`, `internal/diff` | `github.com/cli/go-gh/v2` |
| 2 | `internal/store` | cache.db: what was read from GitHub, made anew when its schema changes | `internal/model` | `modernc.org/sqlite` |
| 2 | `internal/sanitize` | Makes the HTML GitHub draws safe to show: an allow list, images through the proxy, issue links kept in gh-site | - | `github.com/microcosm-cc/bluemonday`, `golang.org/x/net/html`, `github.com/yuin/goldmark` |
| 2 | `internal/state` | state.db: what only this machine knows, the favorites and what was opened, migrated and never made anew | - | `modernc.org/sqlite` |
| 3 | `internal/inbox` | The user's GitHub notifications: read them every so often, and mark them read or done | `internal/model`, `internal/logging`, `internal/sched`, `internal/github`, `internal/store` | - |
| 3 | `internal/syncer` | What to read from GitHub and when: answer from the cache, read again what is missing or old, tell the pages | `internal/model`, `internal/logging`, `internal/sched`, `internal/diff`, `internal/github`, `internal/store`, `internal/sanitize` | - |
| 3 | `internal/workspace` | The empty working directory a restricted AI CLI runs in, a repository's clone, and the instruction files read for a CLI: the user's, and a repository's from its clone (following no link) or from GitHub | `internal/logging`, `internal/github` | `golang.org/x/sys/unix` |
| 4 | `internal/conversation` | Runs the conversations with an AI CLI: the level each runs at and the repositories trusted with it, what a turn runs with, the tool uses it asks the user about, its answer to the pages as it comes, and each turn kept in state.db | `internal/logging`, `internal/sched`, `internal/agent`, `internal/sanitize`, `internal/state`, `internal/workspace` | - |
| 4 | `internal/bulk` | Runs one change on many issues and pull requests in the background: the plan of each item, its steps, and stopping it | `internal/model`, `internal/logging`, `internal/sched`, `internal/github`, `internal/syncer` | - |
| 4 | `internal/mcpserver` | The MCP tools an AI's CLI calls to read what gh-site reads and to propose changes, served at /mcp behind a token, and the stdio relay of gh site mcp | `internal/model`, `internal/logging`, `internal/sched`, `internal/inbox`, `internal/syncer` | `github.com/modelcontextprotocol/go-sdk`, `golang.org/x/net/html` |
| 5 | `internal/webui` | The built web UI, embedded into the binary (its source is ui/) | - | - |
| 5 | `internal/server` | The web server: the UI, the API, the events, and the checks that keep other sites out | `internal/logging`, `internal/model`, `internal/sched`, `internal/github`, `internal/sanitize`, `internal/syncer`, `internal/inbox`, `internal/bulk`, `internal/mcpserver`, `internal/conversation`, `internal/state` | - |
| 6 | `internal/app` | Putting it together: commands and flags, the log, the token, and running the server in the background | `internal/version`, `internal/logging`, `internal/config`, `internal/sched`, `internal/github`, `internal/store`, `internal/state`, `internal/syncer`, `internal/inbox`, `internal/bulk`, `internal/mcpserver`, `internal/webui`, `internal/server`, `internal/agent`, `internal/agent/claude`, `internal/agent/copilot`, `internal/workspace`, `internal/conversation`, `internal/sanitize` | `github.com/spf13/cobra`, `github.com/cli/go-gh/v2` |
| 7 | `main` | Calls app.Run | `internal/app` | - |

Standard library packages that reach outside the process:

| Package | Only in |
|---|---|
| `net` | `internal/app`, `internal/server` |
| `net/http` | `internal/app`, `internal/github`, `internal/mcpserver`, `internal/server` |
| `os/exec` | `internal/app`, `internal/agent`, `internal/agent/claude`, `internal/agent/copilot` |
| `syscall` | `internal/app`, `internal/server`, `internal/agent` |
<!-- layers:end -->

The web UI is in `ui/` (Vite, React and TypeScript). It builds into `internal/webui/dist`, which the binary embeds. Its pages are in `ui/src/pages`, and only `ui/src/App.tsx`, which routes to them, imports one; what more than one file uses lives outside `pages/`. `ui/src/structure.test.ts` checks this. The types the server and the UI share are written in Go and generated into `ui/src/gen` by tygo (`mise run types`).
