package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/server"
	"github.com/babarot/gh-site/internal/version"
)

// background makes sure gh-site runs on the port, from this build, and opens
// its page: it starts the server when none runs, and replaces one left from
// another build, so updating the extension takes effect.
func background(ctx context.Context, o options, stdout, stderr io.Writer) error {
	h, ok := probe(o.port)
	if ok && h.Build != buildID() {
		fmt.Fprintf(stderr, "restarting gh-site: the running one (%s) is from another build\n", h.Version)
		if err := stopServer(o.port, h); err != nil {
			return failed(stderr, err)
		}
		ok = false
	}
	if ok {
		return openRunning(ctx, o, h, stdout, stderr)
	}
	if listening(o.port) {
		return failed(stderr, portTaken(o.port))
	}
	h, err := startServer(ctx, o.port)
	if err != nil {
		return failed(stderr, err)
	}
	token, err := sessionToken()
	if err != nil {
		return failed(stderr, err)
	}
	if o.noOpen {
		fmt.Fprintf(stdout, "gh-site started at %s (pid %d)\n", pageURL(o.port, token), h.PID)
		return nil
	}
	if err := openURL(ctx, pageURL(o.port, token), stdout, stderr); err != nil {
		return failed(stderr, fmt.Errorf("started at %s (pid %d), but could not open it: %w", baseURL(o.port), h.PID, err))
	}
	fmt.Fprintf(stdout, "gh-site started at %s (pid %d). Opened it.\n", baseURL(o.port), h.PID)
	return nil
}

// openRunning opens the page of the gh-site that runs on the port.
func openRunning(ctx context.Context, o options, h server.Health, stdout, stderr io.Writer) error {
	token, err := sessionToken()
	if err != nil {
		return failed(stderr, err)
	}
	if o.noOpen {
		fmt.Fprintf(stdout, "gh-site is already running at %s (%s)\n", pageURL(o.port, token), describe(h))
		return nil
	}
	if err := openURL(ctx, pageURL(o.port, token), stdout, stderr); err != nil {
		return failed(stderr, fmt.Errorf("open %s: %w", baseURL(o.port), err))
	}
	fmt.Fprintf(stdout, "gh-site is already running at %s (%s). Opened it.\n", baseURL(o.port), describe(h))
	return nil
}

func describe(h server.Health) string {
	since := h.Started
	if t, err := time.Parse(time.RFC3339, h.Started); err == nil {
		since = t.Local().Format("15:04")
		if !sameDay(t.Local(), time.Now()) {
			since = t.Local().Format("Jan 2 15:04")
		}
	}
	return fmt.Sprintf("pid %d, since %s", h.PID, since)
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

func baseURL(port int) string {
	return fmt.Sprintf("http://localhost:%d/", port)
}

// pageURL is the URL gh site opens: it carries the token, which the server
// moves into the session cookie.
func pageURL(port int, token string) string {
	return baseURL(port) + "?" + url.Values{server.TokenParam: {token}}.Encode()
}

// probe asks whatever listens on the port whether it is gh-site. It asks
// 127.0.0.1, where gh-site listens, not localhost, which Go tries on ::1
// first. Only an answer that names gh-site and its build counts.
func probe(port int) (server.Health, bool) {
	var h server.Health
	c := http.Client{Timeout: 500 * time.Millisecond}
	res, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/api/health", port))
	if err != nil {
		return h, false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return h, false
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&h); err != nil || h.App != server.AppName || h.Build == "" {
		return server.Health{}, false
	}
	return h, true
}

// listening reports whether any program takes connections on the port.
func listening(port int) bool {
	for _, host := range []string{"127.0.0.1", "::1"} {
		c, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), 300*time.Millisecond)
		if err == nil {
			c.Close()
			return true
		}
	}
	return false
}

// startWait is how long gh site waits for the server it started to answer.
const startWait = 10 * time.Second

// startServer runs gh-site serve detached from this terminal, its output
// going to a file beside the log, and waits until it answers.
func startServer(ctx context.Context, port int) (server.Health, error) {
	self, err := os.Executable()
	if err != nil {
		return server.Health{}, err
	}
	out := filepath.Join(filepath.Dir(logging.DefaultPath()), "server.out")
	if err := os.MkdirAll(filepath.Dir(out), 0o700); err != nil {
		return server.Health{}, err
	}
	f, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return server.Health{}, err
	}
	defer f.Close()
	c := exec.Command(self, "serve", "--port", strconv.Itoa(port))
	c.Stdout, c.Stderr = f, f
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		return server.Health{}, err
	}
	exited := make(chan struct{})
	go func() {
		_ = c.Wait()
		close(exited)
	}()
	ctx, cancel := context.WithTimeout(ctx, startWait)
	defer cancel()
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	for {
		if h, ok := probe(port); ok {
			return h, nil
		}
		select {
		case <-exited:
			return server.Health{}, fmt.Errorf("the server exited at start; see %s and %s", logging.DefaultPath(), out)
		case <-ctx.Done():
			return server.Health{}, fmt.Errorf("the server did not answer in %s; see %s", startWait, logging.DefaultPath())
		case <-tick.C:
		}
	}
}

// stopWait is how long stopServer waits for the process to end: longer
// than the server waits for its requests.
const stopWait = 20 * time.Second

// stopServer stops the gh-site that answered h and waits until its process
// has ended. The process to stop comes from the pid file the server wrote in
// the user's own state directory; what the server says is believed only when
// it agrees, so whatever answers on the port cannot name a process to stop.
func stopServer(port int, h server.Health) error {
	pid := readPID(pidPath(port))
	if pid <= 0 || pid != h.PID {
		return fmt.Errorf("the gh-site on port %d (pid %d) is not the one %s names; stop it by hand", port, h.PID, pidPath(port))
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	for deadline := time.Now().Add(stopWait); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return nil
		}
	}
	return fmt.Errorf("the gh-site on port %d (pid %d) did not stop", port, pid)
}

// pidPath is the file the server on the port keeps its process ID in.
func pidPath(port int) string {
	return filepath.Join(logging.StateDir(), fmt.Sprintf("server-%d.pid", port))
}

func writePID(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(strconv.Itoa(os.Getpid())), 0o600)
}

func readPID(path string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return pid
}

// removePID removes the pid file when it still names this process: a server
// that took a while to stop must not remove the file of one started since.
func removePID(path string) {
	if readPID(path) == os.Getpid() {
		os.Remove(path)
	}
}

// buildID tells this binary apart from another build: its version, size and
// when it was written.
func buildID() string {
	v := version.String()
	self, err := os.Executable()
	if err != nil {
		return v
	}
	fi, err := os.Stat(self)
	if err != nil {
		return v
	}
	return fmt.Sprintf("%s-%d-%d", v, fi.Size(), fi.ModTime().UnixNano())
}
