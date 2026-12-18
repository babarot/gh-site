# gh-site

## Language

- This repository will be public. Write everything in it in English: code, comments, UI text, commit messages, docs and ADRs.

## Packages

- Packages are layered, and `arch_test.go` checks every import against the table in `docs/architecture.md`. A new package, outside module, or use of `net`, `net/http`, `os/exec` or `syscall` goes into the table in `arch_test.go` first; then run `go test -run TestArchitectureDoc -update` to rewrite the document
- Define an interface in the package that uses it; `internal/app` passes the concrete type
- No package variables holding state, and no `slog.SetDefault`. Pass the logger, config values and clients down from `internal/app`

## GitHub

- Every request to GitHub goes through `internal/github`, whose transport waits for its turn from `internal/sched`. Never make another HTTP client for GitHub
- Mark what a request is for with `sched.WithPriority`: `User` for what the user did, `Visible` for what an open page shows; anything unmarked goes as `Background`, which is held, waiting or not, when few points are left
- Mutations go through `mutate`, so they run one at a time with a gap between them
- Ask for `rateLimit { cost ... }` in every GraphQL query, so the scheduler counts what it spent

## Logging

- Log through the `*slog.Logger` passed in, with the attribute keys in `internal/logging`
- Never log tokens, issue or pull request bodies, diffs, comments, conversations with an AI, or typed text. Name an issue or pull request as `owner/repo#n`, not by its title

## The server and the UI

- The server answers only its own pages: the Host check, the session cookie and the Origin check in `internal/server` guard every request. A new route goes behind `guard` like the others; never add CORS headers
- The types the server and the UI share are Go types in the files `tygo.yaml` names, holding only what the API answers with. After changing one, `mise run types` regenerates `ui/src/gen`; write a type by hand in the UI only when tygo cannot say it
- The HTTP API is a contract with the UI of other versions: add fields, do not change or remove them

## Checking a change in the browser

Start `mise run dev` in the background (Bash with `run_in_background`) and give the user the UI URL it prints. Never stop or replace the usual gh-site on port 7744: the dev server runs next to it on this worktree's own ports, with its state under `.dev`.

- UI changes reload on save; Go changes rebuild and restart the server on their own
- Stop it when the user is done with it, or asks

## Before committing

- `mise run test`: gofmt, go vet, and the Go and UI tests
- `mise run lint` and `mise run vuln`, which CI runs too
- `mise run types` after changing a type the UI shares

## Test data

- Tests and fixtures must not contain data from any private repository or organization. Use this repository, other public repositories, or made-up data
