package logging

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenRotates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "logs", "gh-site.log")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("x", 20)), 0o600); err != nil {
		t.Fatal(err)
	}
	log, c, err := Open(Options{Path: path, MaxSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	log.Info("hello")
	c.Close()
	if b, _ := os.ReadFile(path + ".1"); len(b) != 20 {
		t.Errorf("the old file was not moved aside: %q", b)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), `"msg":"hello"`) {
		t.Errorf("the new file holds %q", b)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("the log file is %v, want 0600", fi.Mode().Perm())
	}
}

func TestStateDirFollowsXDG(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "/x/state")
	if got := StateDir(); got != "/x/state/gh-site" {
		t.Errorf("StateDir() = %q", got)
	}
}

func TestParseLevel(t *testing.T) {
	for _, s := range []string{"debug", "INFO", "", "warn", "error"} {
		if _, err := ParseLevel(s); err != nil {
			t.Errorf("ParseLevel(%q): %v", s, err)
		}
	}
	if _, err := ParseLevel("loud"); err == nil {
		t.Error("ParseLevel(loud) gave no error")
	}
}
