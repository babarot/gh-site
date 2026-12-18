# Architecture

gh-site is split into packages by layer. A package imports only packages of lower layers, and only the outside modules listed for it. The table below is what `arch_test.go` checks; `go test -run TestArchitectureDoc -update` rewrites it from the test, and the test fails when the two differ.

<!-- layers:start -->
| Layer | Package | Does | May import | Outside modules |
|---|---|---|---|---|
| 0 | `internal/version` | The release version, which tagpr updates | - | - |
| 0 | `internal/logging` | The slog logger, the log file, and the state directory it is in | - | - |
| 5 | `internal/webui` | The built web UI, embedded into the binary (its source is ui/) | - | - |
| 5 | `internal/server` | The web server: the UI, the API, and the checks that keep other sites out | `internal/logging` | - |
| 6 | `internal/app` | Putting it together: commands and flags, the log, the token, and running the server in the background | `internal/version`, `internal/logging`, `internal/webui`, `internal/server` | `github.com/spf13/cobra`, `github.com/cli/go-gh/v2` |
| 7 | `main` | Calls app.Run | `internal/app` | - |

Standard library packages that reach outside the process:

| Package | Only in |
|---|---|
| `net` | `internal/app`, `internal/server` |
| `net/http` | `internal/app`, `internal/server` |
| `os/exec` | `internal/app` |
| `syscall` | `internal/app`, `internal/server` |
<!-- layers:end -->

The web UI is in `ui/` (Vite, React and TypeScript). It builds into `internal/webui/dist`, which the binary embeds. The types the server and the UI share are written in Go and generated into `ui/src/gen` by tygo (`mise run types`).
