# gh-site

**`gh`, as a web site on your own machine.**

```sh
gh site          # start gh-site in the background, unless it runs, and open its page
gh site stop     # stop it
```

What `gh` does in a terminal, gh-site does in a page of its own. `gh site` serves a web site from your machine, not github.com in a tab: one page for the GitHub work on your plate, the reviews you owe, your notifications, the pull requests waiting to merge. It reads GitHub with the token `gh` is logged in with, keeps what it reads in a local cache, and serves the page on `localhost`, made to be used from a phone as much as from a desktop. The page has:

- Home: the pull requests waiting for your review, yours, and the repositories you keep there
- Inbox: your GitHub notifications, marked done or read from the page
- lists for any GitHub search query, defined in the config file, with the changes you make often (approve and merge, close, assign yourself) offered for what you pick in them
- an issue or a pull request as on GitHub: its conversation, comments, labels, assignees, Projects, and for a pull request its checks, its diff with review comments on the lines, and the review and merge box
- changes to many issues or pull requests at once, each item planned before anything runs and shown as it goes
- Ask AI: a conversation with Claude Code or Copilot CLI, the one you are logged in to, about what the page shows; what it proposes is a card you review and run, or not

## Install

As a [gh](https://cli.github.com/) extension, run as `gh site`:

```sh
gh extension install babarot/gh-site
```

Or with [Nix](https://nixos.org/), run as `gh-site`:

```sh
nix profile install github:babarot/nur-packages#gh-site
```

gh-site runs on macOS and Linux. It uses the token of `gh auth login`; for Projects, the token also needs the `read:project` scope, and `project` to change them (`gh auth refresh -s project`).

`go install` is not a way to install it: the web page is built and embedded in a release, and a binary built with `go install` has none.

## Verifying a release

Each asset of a release, and its checksums file, comes with a [build provenance attestation](https://docs.github.com/en/actions/security-for-github-actions/using-artifact-attestations/using-artifact-attestations-to-establish-provenance-for-builds) made by the release workflow. Check that an asset you downloaded was built by that workflow from this repository with the [GitHub CLI](https://cli.github.com/manual/gh_attestation_verify):

```sh
gh attestation verify gh-site_darwin-arm64 \
  --repo babarot/gh-site \
  --signer-workflow babarot/gh-site/.github/workflows/release.yaml \
  --source-ref refs/heads/main
```

## Commands

| Command | |
|---|---|
| `gh site` | Start the server in the background, unless it runs, and open its page. `--no-open` prints the URL instead; `--foreground` runs it in the terminal until Ctrl-C |
| `gh site stop` | Stop the server |
| `gh site status` | Say whether it runs; exits with 1 when it does not |
| `gh site mcp` | Serve gh-site's MCP tools on stdio, for an AI's CLI you run yourself |

`--port` (default 7744) chooses the port. `--reset-token` makes a new token, so the URLs given before stop working.

## The page and its token

gh-site listens on loopback only. The URL it opens carries a token, which the page trades for a session cookie; a request without the cookie, from another host name, or a change from a page of another origin, is refused. To use gh-site from a phone, reach the machine over something private to you (an SSH tunnel, Tailscale) and open the URL `gh site --no-open` prints.

## Config

gh-site reads `~/.config/gh-site/config.toml` (`$XDG_CONFIG_HOME/gh-site/config.toml`), and never writes it. Every key is optional:

```toml
port = 7744

# The built-in lists in the sidebar (review requests, created, involved, ...)
default_views = true

# More lists, under Saved
[[views]]
name = "Dependabot"
query = "is:open is:pr author:app/dependabot user:octo-org"
limit = 100                  # at most 1000
action = "approve-and-merge" # or approve, merge, assign-me, close, reopen

[home]
items = 3                    # items each card on Home shows at first, up to 10

[repositories]
# Owners with too many repositories to keep: searched on GitHub instead
search_only = ["octo-org"]

[inbox]
read_on_open = true          # opening an issue or pull request marks its notifications read

[ai]
agent = "claude"             # or copilot: the CLI a new conversation is with
clones = ["~/src"]           # where clones are, as <dir>/<host>/<owner>/<repo>; ghq's roots when not set
home_instructions = true     # whether ~/.claude/CLAUDE.md (or Copilot's) goes into a conversation
```

## Ask AI

Ask AI (the button in the header, or `a`) talks with Claude Code or Copilot CLI, whichever you have on `PATH` and are logged in to. The page tells it what you are looking at, as chips you can take away. A conversation is kept on your machine and goes on in the CLI's session.

What the CLI may do is chosen when a conversation starts, and shown in it:

| Level | Where it runs | What it can do |
|---|---|---|
| Restricted, the default | an empty directory of gh-site's | read GitHub through gh-site, and propose changes, which you review and run as cards in the conversation. None of your settings, no shell, no files, no web |
| Read | the repository's clone | as restricted, and read the files of the clone (Read, Grep, Glob, confined to it) |
| As in a terminal | the repository's clone | what Claude Code does when you run it in a terminal, with your settings, tools and MCP servers. Each use of a tool your settings do not allow shows in the conversation with what it would run, and runs only if you allow it there |

A level past restricted is for a repository you trust with it, set on the repository's page, and which has a clone; a conversation about everything stays restricted. Copilot CLI runs only restricted. Whatever the level, the CLI gets no GitHub token in its environment, and a repository's `CLAUDE.md`, `AGENTS.md` or `.github/copilot-instructions.md` is read following no symbolic link.

At the read level, the AI can read every file of the clone, `.env` among them, as Claude Code in a terminal can. Do not trust a repository with it if it holds what you do not want sent to the AI.

### An AI you run yourself

`gh site mcp` gives an AI's CLI you run in a terminal the same tools, through the running gh-site:

```sh
claude mcp add gh-site -- gh site mcp
```

No tool changes GitHub. What the AI proposes shows on gh-site's Proposals page, for you to review and run.

## Files

| | |
|---|---|
| `~/.config/gh-site/config.toml` | The config, read only |
| `~/.local/state/gh-site/` (`$XDG_STATE_HOME`) | The log, the token, `state.db` (Home, conversations, trusted repositories) and the conversations' working directories |
| `~/.cache/gh-site/` (`$XDG_CACHE_HOME`) | `cache.db`, what was read from GitHub; safe to delete while gh-site is stopped |

## License

MIT
