package app

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/babarot/gh-site/internal/config"
	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/server"
)

func TestChooseOpener(t *testing.T) {
	found := func(string) (string, error) { return "/bin/rex", nil }
	missing := func(string) (string, error) { return "", errors.New("not found") }
	tests := []struct {
		name string
		env  map[string]string
		look func(string) (string, error)
		want opener
	}{
		{"nothing set", nil, found, openWithBrowser},
		{"in a Rex pane", map[string]string{"REX_BLOCK": "block:1"}, found, openWithRex},
		{"in a Rex pane without rex", map[string]string{"REX_BLOCK": "block:1"}, missing, openWithBrowser},
		{"BROWSER first", map[string]string{"REX_BLOCK": "block:1", "BROWSER": "firefox"}, found, openWithBrowser},
		{"GH_BROWSER first", map[string]string{"REX_BLOCK": "block:1", "GH_BROWSER": "firefox"}, found, openWithBrowser},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := chooseOpener(func(k string) string { return tt.env[k] }, tt.look); got != tt.want {
				t.Errorf("chooseOpener() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSessionToken(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("GH_SITE_TOKEN", "")
	first, err := sessionToken()
	if err != nil {
		t.Fatal(err)
	}
	if !tokenPattern.MatchString(first) {
		t.Fatalf("token %q", first)
	}
	fi, err := os.Stat(tokenPath())
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("token file: %v, %v", fi, err)
	}
	// kept across restarts
	if again, _ := sessionToken(); again != first {
		t.Errorf("the token changed: %q, then %q", first, again)
	}
	// made readable by the user only again
	if err := os.Chmod(tokenPath(), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := sessionToken(); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(tokenPath()); fi.Mode().Perm() != 0o600 {
		t.Errorf("token file is %v after reading", fi.Mode().Perm())
	}
	// a file that holds no token is replaced
	if err := os.WriteFile(tokenPath(), []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	if fresh, err := sessionToken(); err != nil || fresh == first || !tokenPattern.MatchString(fresh) {
		t.Errorf("after garbage: %q, %v", fresh, err)
	}
}

func TestSessionTokenFromEnvironment(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("GH_SITE_TOKEN", strings.Repeat("ab", 32))
	if got, err := sessionToken(); err != nil || got != strings.Repeat("ab", 32) {
		t.Errorf("sessionToken() = %q, %v", got, err)
	}
	if _, err := os.Stat(tokenPath()); !os.IsNotExist(err) {
		t.Error("a token from the environment was written to the file")
	}
	t.Setenv("GH_SITE_TOKEN", "short")
	if _, err := sessionToken(); err == nil {
		t.Error("a malformed GH_SITE_TOKEN was taken")
	}
}

func TestPageURL(t *testing.T) {
	if got := pageURL(7744, "abc"); got != "http://localhost:7744/?token=abc" {
		t.Errorf("pageURL() = %q", got)
	}
}

// runServer serves a gh-site server on a free port until the test ends.
func runServer(t *testing.T) (int, server.Health) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := portOf(t, l)
	s := &server.Server{Port: port, Token: strings.Repeat("cd", 32), UI: fstest.MapFS{},
		Version: "1.0.0", Build: "build-1", Started: time.Now(), Log: logging.Discard()}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		_ = s.Serve(ctx, l)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	h, ok := probe(port)
	if !ok {
		t.Fatal("probe did not find the server")
	}
	return port, h
}

func TestProbe(t *testing.T) {
	port, h := runServer(t)
	if h.App != server.AppName || h.Build != "build-1" || h.PID != os.Getpid() {
		t.Errorf("health %+v", h)
	}
	if !listening(port) {
		t.Error("listening() is false for a server that listens")
	}

	// a program that is not gh-site is not taken for it
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	other := portOf(t, l)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_, _ = c.Write([]byte("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 2\r\n\r\n{}"))
			c.Close()
		}
	}()
	if _, ok := probe(other); ok {
		t.Error("probe took another program for gh-site")
	}
	if !listening(other) {
		t.Error("listening() is false for another program")
	}
}

func TestStopServerTrustsOnlyThePIDFile(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	port, h := runServer(t)
	// no pid file: the process that answered is not stopped
	if err := stopServer(port, h); err == nil {
		t.Fatal("stopServer stopped a process no pid file names")
	}
	// a pid file naming another process: nothing is stopped either
	if err := os.MkdirAll(filepath.Dir(pidPath(port)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pidPath(port), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := stopServer(port, h); err == nil {
		t.Fatal("stopServer believed a server that names another process")
	}
}

func TestRemovePIDKeepsAnotherProcesssFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.pid")
	if err := os.WriteFile(path, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	removePID(path)
	if _, err := os.Stat(path); err != nil {
		t.Error("removePID removed the file of another process")
	}
	if err := writePID(path); err != nil {
		t.Fatal(err)
	}
	removePID(path)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("removePID kept this process's file")
	}
}

func TestStatusAndStopWhenNotRunning(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("GH_SITE_CONFIG", filepath.Join(t.TempDir(), "none.toml"))
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := portOf(t, l)
	l.Close()
	p := "--port=" + itoa(port)
	var out, errOut bytes.Buffer
	if code := Run([]string{"status", p}, &out, &errOut); code != 1 || !strings.Contains(out.String(), "not running") {
		t.Errorf("status: %d, %q %q", code, out.String(), errOut.String())
	}
	out.Reset()
	if code := Run([]string{"stop", p}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "not running") {
		t.Errorf("stop: %d, %q %q", code, out.String(), errOut.String())
	}
	if code := Run([]string{"nope"}, &out, &errOut); code != 2 {
		t.Errorf("an unknown command exited with %d, want 2", code)
	}
}

func TestBackgroundRefusesAPortAnotherProgramHas(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("GH_SITE_CONFIG", filepath.Join(t.TempDir(), "none.toml"))
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	port := portOf(t, l)
	var out, errOut bytes.Buffer
	code := Run([]string{"--no-open", "--port=" + itoa(port)}, &out, &errOut)
	if code != 1 || !strings.Contains(errOut.String(), "used by another program") {
		t.Errorf("exit %d, stderr %q", code, errOut.String())
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

// portOf is the port a listener of the test listens on.
func portOf(t *testing.T, l net.Listener) int {
	t.Helper()
	a, ok := l.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("listener address %v", l.Addr())
	}
	return a.Port
}

type fakeIdler struct {
	since time.Time
	idle  bool
}

func (f fakeIdler) Idle() (time.Time, bool) { return f.since, f.idle }

func TestStopWhenIdle(t *testing.T) {
	stopped := make(chan struct{})
	go stopWhenIdle(context.Background(), fakeIdler{since: time.Now().Add(-time.Hour), idle: true}, time.Hour, time.Millisecond,
		func() { close(stopped) }, logging.Discard())
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("not stopped after an hour with no page")
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		stopWhenIdle(ctx, fakeIdler{since: time.Now().Add(-2 * time.Hour), idle: false}, time.Hour, time.Millisecond,
			func() { t.Error("stopped with a page open") }, logging.Discard())
		close(done)
	}()
	go func() {
		stopWhenIdle(ctx, fakeIdler{since: time.Now(), idle: true}, time.Hour, time.Millisecond,
			func() { t.Error("stopped before an hour passed") }, logging.Discard())
	}()
	time.Sleep(30 * time.Millisecond)
	cancel()
	<-done
}

func TestCacheDirFollowsXDG(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", "/x/cache")
	if got := cacheDir(); got != "/x/cache/gh-site" {
		t.Errorf("cacheDir() = %q", got)
	}
}

func TestConfigFile(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	cfg := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("GH_SITE_CONFIG", cfg)
	write := func(body string) {
		if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// the file's port is used without --port
	write("port = " + itoa(portOf(t, l)) + "\n")
	var out, errOut bytes.Buffer
	if code := Run([]string{"--no-open"}, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "port "+itoa(portOf(t, l))+" is used") {
		t.Errorf("the file's port: %d %q", code, errOut.String())
	}
	// a mistake stops gh site, and says where it is
	write("port = 1\nnope = 2\n")
	errOut.Reset()
	if code := Run([]string{"--no-open"}, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), cfg+":2:1: unknown key nope") {
		t.Errorf("a mistake: %d %q", code, errOut.String())
	}
	// but not stop or status, which go on with --port or the default
	out.Reset()
	if code := Run([]string{"stop", "--port=" + itoa(portOf(t, l)+1)}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "not running") {
		t.Errorf("stop with a broken file: %d %q", code, out.String())
	}
}

func TestAbout(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	a := about(config.Config{Path: path}, "/c")
	if a.Config.Found || a.Config.Text != "" || a.Config.Path != path || a.Cache != "/c" || a.Log == "" || a.State == "" {
		t.Errorf("no file: %+v", a)
	}
	if err := os.WriteFile(path, []byte("port = 7745\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if a := about(config.Config{Path: path}, "/c"); !a.Config.Found || a.Config.Text != "port = 7745\n" {
		t.Errorf("a file: %+v", a.Config)
	}
}
