package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/babarot/gh-site/internal/github"
	"github.com/babarot/gh-site/internal/logging"
)

const secret = "SECRET=do-not-send"

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// clone makes a clone of octo-org/tool under root, its origin set.
func clone(t *testing.T, root string) string {
	t.Helper()
	dir := filepath.Join(root, "github.com", "octo-org", "tool")
	write(t, filepath.Join(dir, ".git", "config"), "[core]\n\tbare = false\n[remote \"origin\"]\n\turl = git@github.com:octo-org/tool.git\n\tfetch = +refs/heads/*:refs/remotes/origin/*\n")
	return dir
}

type files map[string]github.Content

func (f files) Contents(_ context.Context, repo, path string) (github.Content, error) {
	c, ok := f[repo+" "+path]
	if !ok {
		return github.Content{}, github.ErrNotFound
	}
	return c, nil
}

func noSecret(t *testing.T, f Found) {
	t.Helper()
	for _, p := range append(f.Home, f.Repo...) {
		if strings.Contains(p.Text, secret) {
			t.Errorf("%s holds the secret", p.Name)
		}
	}
}

// A clone may hold an instruction file, or a directory on the way to one,
// that is a link to a secret; it is not read.
func TestLinksInACloneAreNotFollowed(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	dir := clone(t, root)
	write(t, filepath.Join(other, ".env"), secret)
	write(t, filepath.Join(other, "gh", "copilot-instructions.md"), secret)
	write(t, filepath.Join(dir, "AGENTS.md"), "Run the tests with make test.")
	if err := os.Symlink(filepath.Join(other, ".env"), filepath.Join(dir, "CLAUDE.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(other, "gh"), filepath.Join(dir, ".github")); err != nil {
		t.Fatal(err)
	}
	w := &Workspace{Clones: []string{root}, Host: "github.com", Log: logging.Discard(), Files: files{"octo-org/tool CLAUDE.md": {Type: "file", Data: []byte("from GitHub")}}}
	f := w.Read(context.Background(), "claude", "octo-org/tool")
	noSecret(t, f)
	if len(f.Repo) != 1 || f.Repo[0].Name != "AGENTS.md" || f.Repo[0].From != "clone" {
		t.Errorf("read %+v", f.Repo)
	}
	got := strings.Join(f.Skipped, "\n")
	if !strings.Contains(got, "CLAUDE.md was not read from the clone: it is a symbolic link") || !strings.Contains(got, ".github/copilot-instructions.md was not read from the clone: .github: it is a symbolic link") {
		t.Errorf("skipped %q", f.Skipped)
	}
}

func TestReadInClone(t *testing.T) {
	dir, other := t.TempDir(), t.TempDir()
	write(t, filepath.Join(other, ".env"), secret)
	write(t, filepath.Join(dir, "big.md"), strings.Repeat("x", MaxFile+1))
	write(t, filepath.Join(dir, "ok.md"), "fine")
	if err := os.Mkdir(filepath.Join(dir, "dir.md"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(other, ".env"), filepath.Join(dir, "link.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("ok.md", filepath.Join(dir, "near.md")); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"ok.md": "", "big.md": "larger than", "dir.md": "not a regular file", "link.md": "symbolic link", "near.md": "symbolic link", "none.md": "does not exist"} {
		b, err := ReadInClone(dir, name)
		switch {
		case want == "" && (err != nil || string(b) != "fine"):
			t.Errorf("%s: %q %v", name, b, err)
		case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
			t.Errorf("%s: %v, want %q", name, err, want)
		}
	}
	if _, err := ReadInClone(dir, "link.md"); !errors.Is(err, ErrLink) {
		t.Errorf("a link is %v", err)
	}
}

// With no clone, the files come from GitHub, files only.
func TestFromGitHub(t *testing.T) {
	w := &Workspace{Clones: []string{t.TempDir()}, Host: "github.com", Log: logging.Discard(), Files: files{
		"octo-org/tool CLAUDE.md":                       {Type: "symlink", Size: 4},
		"octo-org/tool AGENTS.md":                       {Type: "file", Size: 9, Data: []byte("Be brief.")},
		"octo-org/tool .github/copilot-instructions.md": {Type: "file", Size: MaxFile + 1, Data: []byte(strings.Repeat("x", MaxFile+1))},
	}}
	f := w.Read(context.Background(), "copilot", "octo-org/tool")
	if len(f.Repo) != 1 || f.Repo[0].Text != "Be brief." || f.Repo[0].From != "github" {
		t.Errorf("read %+v", f.Repo)
	}
	if len(f.Skipped) != 2 || !strings.Contains(f.Skipped[0], "symlink, not a file") || !strings.Contains(f.Skipped[1], "larger than") {
		t.Errorf("skipped %q", f.Skipped)
	}
}

// A clone whose origin is another repository is not this one's.
func TestACloneOfAnotherOrigin(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "github.com", "octo-org", "tool")
	write(t, filepath.Join(dir, ".git", "config"), "[remote \"origin\"]\n\turl = https://github.com/monalisa/fork.git\n")
	write(t, filepath.Join(dir, "CLAUDE.md"), "the fork's")
	w := &Workspace{Clones: []string{root}, Host: "github.com", Log: logging.Discard(), Files: files{}}
	if f := w.Read(context.Background(), "claude", "octo-org/tool"); len(f.Repo) != 0 {
		t.Errorf("read %+v", f.Repo)
	}
}

func TestOrigin(t *testing.T) {
	for url, want := range map[string]string{
		"https://github.com/octo-org/tool.git": "octo-org/tool",
		"https://github.com/octo-org/tool":     "octo-org/tool",
		"git@github.com:octo-org/tool.git":     "octo-org/tool",
		"ssh://git@github.com/octo-org/tool":   "octo-org/tool",
		"https://example.com/octo-org/tool":    "",
		"git@github.com:octo-org/tool/../x":    "",
	} {
		if got := Origin([]byte("[remote \"origin\"]\n\turl = "+url+"\n"), "github.com"); got != want {
			t.Errorf("%s: %q", url, got)
		}
	}
	if got := Origin([]byte("[remote \"upstream\"]\n\turl = git@github.com:a/b\n"), "github.com"); got != "" {
		t.Errorf("another remote: %q", got)
	}
}

// The user's own files are theirs, so a link is followed: dotfiles are
// often links.
func TestHomeFiles(t *testing.T) {
	home, other := t.TempDir(), t.TempDir()
	write(t, filepath.Join(other, "CLAUDE.md"), "Answer in Japanese.")
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(other, "CLAUDE.md"), filepath.Join(home, ".claude", "CLAUDE.md")); err != nil {
		t.Fatal(err)
	}
	w := &Workspace{Home: home, Log: logging.Discard()}
	if f := w.Read(context.Background(), "claude", ""); len(f.Home) != 1 || f.Home[0].Text != "Answer in Japanese." || f.Home[0].Name != "~/.claude/CLAUDE.md" {
		t.Errorf("home %+v", f.Home)
	}
	if f := w.Read(context.Background(), "copilot", ""); len(f.Home) != 0 {
		t.Errorf("copilot read %+v", f.Home)
	}
}

func TestFor(t *testing.T) {
	w := &Workspace{Dir: t.TempDir()}
	dir, err := w.For("claude", "octo-org/tool")
	if err != nil || dir != filepath.Join(w.Dir, "claude", "octo-org", "tool") {
		t.Fatalf("%s %v", dir, err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("not empty: %v", entries)
	}
	for _, bad := range [][2]string{{"claude", "../x"}, {"claude", "a/.."}, {"../x", ""}, {"", ""}} {
		if _, err := w.For(bad[0], bad[1]); err == nil {
			t.Errorf("%q made a directory", bad)
		}
	}
}
