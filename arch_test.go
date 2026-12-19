package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// The packages and what each may import, from the bottom layer up. A
// package imports only from lower layers and only the outside modules
// listed for it; the parts of the standard library that reach outside the
// process belong to one package each. docs/architecture.md shows this
// table, and TestArchitectureDoc keeps the two the same. Test files are
// not checked: a test may import what helps it.
//
// A package not in the table fails the test, so a new one is placed here
// on purpose.
var layers = []layer{
	{"internal/version", 0, nil, nil, "The release version, which tagpr updates"},
	{"internal/logging", 0, nil, nil, "The slog logger, the log file, and the state directory it is in"},
	{"internal/model", 0, nil, nil, "What is known of GitHub, passed between the packages"},
	{"internal/diff", 1, []string{"internal/model"}, nil, "Reads git's unified diff: splits it by file, and a file into hunks and lines"},
	{"internal/config", 1, nil, []string{"github.com/pelletier/go-toml/v2"}, "The user's config file, which gh-site reads and never writes"},
	{"internal/sched", 1, nil, nil, "When each request to GitHub may go: priorities, how many at once, the gap between writes, and GitHub's rate limits"},
	{"internal/agent", 1, nil, nil, "What an AI CLI's adapter answers to, and how its process is started and stopped: its own process group, no GitHub token"},
	{"internal/agent/claude", 2, []string{"internal/agent"}, nil, "Claude Code for a turn: a process each, going on with the session by --resume, with none of the user's settings or tools"},
	{"internal/agent/copilot", 2, []string{"internal/agent"}, nil, "Copilot CLI over the Agent Client Protocol: one process holds every conversation's session, shown only gh-site's tools"},
	{"internal/github", 2, []string{"internal/model", "internal/logging", "internal/sched", "internal/diff"}, []string{"github.com/cli/go-gh/v2"}, "The only way to GitHub: GraphQL and REST, every request through the scheduler"},
	{"internal/store", 2, []string{"internal/model"}, []string{"modernc.org/sqlite"}, "cache.db: what was read from GitHub, made anew when its schema changes"},
	{"internal/sanitize", 2, nil, []string{"github.com/microcosm-cc/bluemonday", "golang.org/x/net/html", "github.com/yuin/goldmark"}, "Makes the HTML GitHub draws safe to show: an allow list, images through the proxy, issue links kept in gh-site"},
	{"internal/state", 2, nil, []string{"modernc.org/sqlite"}, "state.db: what only this machine knows, the favorites and what was opened, migrated and never made anew"},
	{"internal/inbox", 3, []string{"internal/model", "internal/logging", "internal/sched", "internal/github", "internal/store"}, nil, "The user's GitHub notifications: read them every so often, and mark them read or done"},
	{"internal/syncer", 3, []string{"internal/model", "internal/logging", "internal/sched", "internal/diff", "internal/github", "internal/store", "internal/sanitize"}, nil, "What to read from GitHub and when: answer from the cache, read again what is missing or old, tell the pages"},
	{"internal/workspace", 3, []string{"internal/logging", "internal/github"}, []string{"golang.org/x/sys/unix"}, "The empty working directory a restricted AI CLI runs in, a repository's clone, and the instruction files read for a CLI: the user's, and a repository's from its clone (following no link) or from GitHub"},
	{"internal/conversation", 4, []string{"internal/logging", "internal/sched", "internal/agent", "internal/sanitize", "internal/state", "internal/workspace"}, nil, "Runs the conversations with an AI CLI: the level each runs at and the repositories trusted with it, what a turn runs with, the tool uses it asks the user about, its answer to the pages as it comes, and each turn kept in state.db"},
	{"internal/bulk", 4, []string{"internal/model", "internal/logging", "internal/sched", "internal/github", "internal/syncer"}, nil, "Runs one change on many issues and pull requests in the background: the plan of each item, its steps, and stopping it"},
	{"internal/mcpserver", 4, []string{"internal/model", "internal/logging", "internal/sched", "internal/inbox", "internal/syncer"}, []string{"github.com/modelcontextprotocol/go-sdk", "golang.org/x/net/html"}, "The MCP tools an AI's CLI calls to read what gh-site reads and to propose changes, served at /mcp behind a token, and the stdio relay of gh site mcp"},
	{"internal/webui", 5, nil, nil, "The built web UI, embedded into the binary (its source is ui/)"},
	{"internal/server", 5, []string{"internal/logging", "internal/model", "internal/sched", "internal/github", "internal/sanitize", "internal/syncer", "internal/inbox", "internal/bulk", "internal/mcpserver", "internal/conversation", "internal/state"}, nil, "The web server: the UI, the API, the events, and the checks that keep other sites out"},
	{"internal/app", 6, []string{"internal/version", "internal/logging", "internal/config", "internal/sched", "internal/github", "internal/store", "internal/state", "internal/syncer", "internal/inbox", "internal/bulk", "internal/mcpserver", "internal/webui", "internal/server",
		"internal/agent", "internal/agent/claude", "internal/agent/copilot", "internal/workspace", "internal/conversation", "internal/sanitize"},
		[]string{"github.com/spf13/cobra", "github.com/cli/go-gh/v2"}, "Putting it together: commands and flags, the log, the token, and running the server in the background"},
	{"", 7, []string{"internal/app"}, nil, "Calls app.Run"},
}

// layer is a package's place: its layer, the packages of this module
// (named by their path in it) and outside modules it may import, and what
// it does.
type layer struct {
	pkg      string
	layer    int
	local    []string
	external []string
	does     string
}

// reach are the parts of the standard library that reach outside the
// process, and the packages allowed to use each.
var reach = map[string][]string{
	"net":      {"internal/app", "internal/server"},
	"net/http": {"internal/app", "internal/github", "internal/mcpserver", "internal/server"},
	"os/exec":  {"internal/app", "internal/agent", "internal/agent/claude", "internal/agent/copilot"},
	"syscall":  {"internal/app", "internal/server", "internal/agent"},
}

const module = "github.com/babarot/gh-site"

type goPackage struct {
	ImportPath string
	Imports    []string
}

func listPackages(t *testing.T) []goPackage {
	t.Helper()
	out, err := exec.Command("go", "list", "-json", "./...").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	var pkgs []goPackage
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p goPackage
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		pkgs = append(pkgs, p)
	}
	return pkgs
}

func TestArchitecture(t *testing.T) {
	for _, p := range listPackages(t) {
		rel := strings.TrimPrefix(strings.TrimPrefix(p.ImportPath, module), "/")
		i := slices.IndexFunc(layers, func(l layer) bool { return l.pkg == rel })
		if i < 0 {
			t.Errorf("%s is not in the layer table in arch_test.go and docs/architecture.md", p.ImportPath)
			continue
		}
		l := layers[i]
		for _, imp := range p.Imports {
			switch {
			case strings.HasPrefix(imp, module+"/"):
				dep := strings.TrimPrefix(imp, module+"/")
				if !slices.Contains(l.local, dep) {
					t.Errorf("%s imports %s, which is not in its allowed imports", p.ImportPath, imp)
				}
			case strings.Contains(strings.SplitN(imp, "/", 2)[0], "."):
				if !slices.ContainsFunc(l.external, func(m string) bool { return imp == m || strings.HasPrefix(imp, m+"/") }) {
					t.Errorf("%s imports %s, an outside module not allowed for it", p.ImportPath, imp)
				}
			default:
				if who, ok := reach[imp]; ok && !slices.Contains(who, rel) {
					t.Errorf("%s imports %s, which only %s may use", p.ImportPath, imp, strings.Join(who, ", "))
				}
			}
		}
	}
}

// TestLayersGoDownward checks the table itself: every allowed import is a
// package of a lower layer.
func TestLayersGoDownward(t *testing.T) {
	layerOf := map[string]int{}
	for _, l := range layers {
		layerOf[l.pkg] = l.layer
	}
	for _, l := range layers {
		for _, dep := range l.local {
			dl, ok := layerOf[dep]
			if !ok || dl >= l.layer {
				t.Errorf("%s (layer %d) may import %s (layer %d, known %v)", l.pkg, l.layer, dep, dl, ok)
			}
		}
	}
}

// TestNoUnusedImportAllowed checks that every package of the table exists
// and every import it allows is made, so the table tells what each
// package depends on. An outside
// module is used when the module or a package in it is imported. reach is
// not checked: it limits who may use a package, and a package no one uses
// is still limited.
func TestNoUnusedImportAllowed(t *testing.T) {
	imports := map[string][]string{}
	for _, p := range listPackages(t) {
		rel := strings.TrimPrefix(strings.TrimPrefix(p.ImportPath, module), "/")
		imports[rel] = p.Imports
	}
	for _, l := range layers {
		imps, ok := imports[l.pkg]
		if !ok {
			t.Errorf("%s is in the table but is not a package", pkgName(l.pkg))
			continue
		}
		for _, dep := range l.local {
			if !slices.Contains(imps, module+"/"+dep) {
				t.Errorf("%s may import %s but does not; remove it from the table", pkgName(l.pkg), dep)
			}
		}
		for _, m := range l.external {
			if !slices.ContainsFunc(imps, func(imp string) bool { return imp == m || strings.HasPrefix(imp, m+"/") }) {
				t.Errorf("%s may import %s but does not; remove it from the table", pkgName(l.pkg), m)
			}
		}
	}
}

// pkgName is a package of the table as people call it.
func pkgName(pkg string) string {
	if pkg == "" {
		return "main"
	}
	return pkg
}

var update = flag.Bool("update", false, "rewrite the layer table in docs/architecture.md")

const (
	docPath  = "docs/architecture.md"
	docStart = "<!-- layers:start -->"
	docEnd   = "<!-- layers:end -->"
)

// docTable is the layer table as docs/architecture.md shows it.
func docTable() string {
	var b strings.Builder
	b.WriteString("| Layer | Package | Does | May import | Outside modules |\n|---|---|---|---|---|\n")
	for _, l := range layers {
		name := "`" + l.pkg + "`"
		if l.pkg == "" {
			name = "`main`"
		}
		join := func(ss []string) string {
			if len(ss) == 0 {
				return "-"
			}
			q := make([]string, len(ss))
			for i, s := range ss {
				q[i] = "`" + s + "`"
			}
			return strings.Join(q, ", ")
		}
		fmt.Fprintf(&b, "| %d | %s | %s | %s | %s |\n", l.layer, name, l.does, join(l.local), join(l.external))
	}
	b.WriteString("\nStandard library packages that reach outside the process:\n\n| Package | Only in |\n|---|---|\n")
	names := make([]string, 0, len(reach))
	for n := range reach {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		who := make([]string, len(reach[n]))
		for i, w := range reach[n] {
			who[i] = "`" + w + "`"
		}
		fmt.Fprintf(&b, "| `%s` | %s |\n", n, strings.Join(who, ", "))
	}
	return b.String()
}

func TestArchitectureDoc(t *testing.T) {
	src, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(src)
	start, end := strings.Index(doc, docStart), strings.Index(doc, docEnd)
	if start < 0 || end < start {
		t.Fatalf("%s has no %s ... %s block", docPath, docStart, docEnd)
	}
	want := docStart + "\n" + docTable() + docEnd
	got := doc[start : end+len(docEnd)]
	if got == want {
		return
	}
	if *update {
		if err := os.WriteFile(docPath, []byte(doc[:start]+want+doc[end+len(docEnd):]), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Errorf("the layer table in %s differs from arch_test.go; run go test -run TestArchitectureDoc -update", docPath)
}
