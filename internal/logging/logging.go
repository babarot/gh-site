// Package logging makes the logger gh-site writes its log file with: JSON
// lines through log/slog, to a file under the state directory.
//
// The logger is made once, in the app package, and passed down; packages add
// what they know with With and never keep a logger of their own in a package
// variable. Tokens, bodies, diffs, comments, conversations with an AI and
// typed text are never logged; an issue or a pull request is named as
// owner/repo#n.
package logging

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// Attribute keys every package uses, so a log line can be searched by them.
const (
	KeyRun        = "run"
	KeyVersion    = "version"
	KeyPID        = "pid"
	KeyPort       = "port"
	KeyMethod     = "method"
	KeyPath       = "path"
	KeyStatus     = "status"
	KeyDurationMS = "duration_ms"
	KeyErr        = "err"
	// KeyGHRequestID is GitHub's ID of a request, and KeyCost the points
	// it spent.
	KeyGHRequestID = "gh_request_id"
	KeyCost        = "cost"
	// KeyGraphQL and KeyREST group what was spent on each API; KeyRemaining
	// is the points GitHub says are left, and KeyOthers those spent in the
	// same while by other clients of the same account.
	KeyGraphQL   = "graphql"
	KeyREST      = "rest"
	KeyRemaining = "remaining"
	KeyOthers    = "others"
	// KeyList names a list by a hash of its query, which the user typed and
	// is not logged; KeyPage is a page of it, from 1.
	KeyList = "list"
	KeyPage = "page"
	// KeyItem names an issue or pull request as owner/name#number, never by
	// its title.
	KeyItem = "item"
	// KeyRepo names a repository as owner/name.
	KeyRepo = "repo"
	// KeyConversation is a conversation's ID, and KeyAgent the CLI it is
	// with (claude, copilot).
	KeyConversation = "conversation"
	KeyAgent        = "agent"
	// KeyLevel is how much an AI's CLI may do; KeyTool, the name of a tool
	// it asks to use (never its input).
	KeyLevel = "level"
	KeyTool  = "tool"
)

// Rotation defaults: the file is moved aside when it is over MaxSize at
// startup, and Keep old files are kept.
const (
	DefaultMaxSize = 10 << 20
	DefaultKeep    = 3
)

// StateDir is where gh-site keeps what exists only on this machine:
// $XDG_STATE_HOME/gh-site, or ~/.local/state/gh-site.
func StateDir() string {
	dir := os.Getenv("XDG_STATE_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = "."
		}
		dir = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(dir, "gh-site")
}

// DefaultPath is where the log file goes, under StateDir.
func DefaultPath() string {
	return filepath.Join(StateDir(), "logs", "gh-site.log")
}

// ParseLevel reads a level as written in the environment: debug, info, warn
// or error.
func ParseLevel(s string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug, nil
	case "info", "":
		return slog.LevelInfo, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	}
	return slog.LevelInfo, fmt.Errorf("%q is not a log level: debug, info, warn or error", s)
}

// Options say where and what to log.
type Options struct {
	// Path is the log file; DefaultPath when empty.
	Path  string
	Level slog.Leveler
	// MaxSize and Keep control rotation at startup; the defaults when zero.
	MaxSize int64
	Keep    int
	// Also, when set, gets the same records as text: the terminal of a
	// server run in the foreground.
	Also io.Writer
}

// Open rotates the log file if it has grown past MaxSize, opens it for
// appending, and returns a logger writing JSON lines to it. Closing the
// returned closer closes the file.
func Open(o Options) (*slog.Logger, io.Closer, error) {
	if o.Path == "" {
		o.Path = DefaultPath()
	}
	if o.MaxSize <= 0 {
		o.MaxSize = DefaultMaxSize
	}
	if o.Keep <= 0 {
		o.Keep = DefaultKeep
	}
	if err := os.MkdirAll(filepath.Dir(o.Path), 0o700); err != nil {
		return nil, nil, err
	}
	if err := rotate(o.Path, o.MaxSize, o.Keep); err != nil {
		return nil, nil, err
	}
	f, err := os.OpenFile(o.Path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return nil, nil, err
	}
	h := jsonHandler(f, o.Level)
	if o.Also != nil {
		h = slog.NewMultiHandler(h, slog.NewTextHandler(o.Also, &slog.HandlerOptions{Level: o.Level}))
	}
	return slog.New(h), f, nil
}

// New returns a logger writing JSON lines to w at level and above. Tests
// pass a buffer.
func New(w io.Writer, level slog.Leveler) *slog.Logger {
	return slog.New(jsonHandler(w, level))
}

// Discard is a logger that writes nothing, for code run without one.
func Discard() *slog.Logger {
	return slog.New(slog.DiscardHandler)
}

func jsonHandler(w io.Writer, level slog.Leveler) slog.Handler {
	return slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level})
}

// rotate moves path to path.1, path.1 to path.2 and so on, dropping the
// oldest beyond keep, when path is larger than max.
func rotate(path string, max int64, keep int) error {
	fi, err := os.Stat(path)
	if err != nil || fi.Size() <= max {
		return nil
	}
	old := func(n int) string { return fmt.Sprintf("%s.%d", path, n) }
	if err := os.Remove(old(keep)); err != nil && !os.IsNotExist(err) {
		return err
	}
	for n := keep - 1; n >= 1; n-- {
		if err := os.Rename(old(n), old(n+1)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return os.Rename(path, old(1))
}

// NewID returns a short random ID, for a run of the server.
func NewID() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "00000000"
	}
	return hex.EncodeToString(b[:])
}
