#!/usr/bin/env bash
# Runs gh-site for development: the server, built again and restarted when Go
# code changes, and the UI's dev server with hot reload in front of it.
#
# Each worktree gets its own pair of ports, the same each time, so several
# can run side by side and next to the usual gh-site on 7744. The server
# keeps its state under .dev, never in the usual state directory. Ctrl-C
# stops both.
set -euo pipefail

free() { ! lsof -iTCP:"$1" -sTCP:LISTEN >/dev/null 2>&1; }

# A pair of ports from the worktree's path: the server, then the UI
api=$((30000 + $(printf %s "$PWD" | cksum | cut -d' ' -f1) % 5000 * 2))
while ! free "$api" || ! free $((api + 1)); do api=$((api + 2)); done
ui=$((api + 1))

# The server and the UI dev server share one token: the dev server puts it
# into each API call as the session cookie
token=$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')
export GH_SITE_TOKEN=$token
# Changes come through the dev server's proxy, with its origin
export GH_SITE_DEV_ORIGIN=http://localhost:$ui
export XDG_STATE_HOME=$PWD/.dev/state
export XDG_CACHE_HOME=$PWD/.dev/cache
export GH_SITE_LOG_LEVEL=${GH_SITE_LOG_LEVEL:-debug}

[ -d ui/node_modules ] || (cd ui && npm ci)

# Stop everything this started, however this ends
cleanup() {
  trap - EXIT INT TERM HUP
  kill 0 2>/dev/null || true
}
trap cleanup EXIT INT TERM HUP

# The server, built to a file and run rather than go run, so a restart stops
# the server itself
mkdir -p .dev
watchexec --restart --exts go,mod,sum --watch internal --watch main.go --watch go.mod --debounce 500ms -- \
  "go build -o .dev/gh-site . && exec .dev/gh-site serve --port $api" &

# The UI's types, made again when the Go files tygo.yaml names change
watchexec --exts go,yaml --watch internal --watch tygo.yaml --debounce 500ms -- go tool tygo generate &

(cd ui && GH_SITE_API="http://localhost:$api" exec npx vite --port "$ui" --strictPort --clearScreen false) &

cat <<MSG

  gh-site dev
  UI      http://localhost:$ui/   (hot reload)
  server  http://localhost:$api/  (restarted when Go code changes)
  log     .dev/state/gh-site/logs/gh-site.log

MSG
wait
