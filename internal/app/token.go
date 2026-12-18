package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/babarot/gh-site/internal/logging"
)

// The token the URL carries and the session cookie holds. It is kept in a
// file only the user can read and used across restarts: one made anew at
// each start would turn away every bookmarked URL after a restart. gh site
// --reset-token makes a new one.

var tokenPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

func tokenPath() string {
	return filepath.Join(logging.StateDir(), "token")
}

// sessionToken is the token in the file, made when there is none.
// GH_SITE_TOKEN takes its place for mise run dev, which gives its UI dev
// server the same one.
func sessionToken() (string, error) {
	if t := os.Getenv("GH_SITE_TOKEN"); t != "" {
		if !tokenPattern.MatchString(t) {
			return "", errors.New("GH_SITE_TOKEN must be 64 hex digits")
		}
		return t, nil
	}
	b, err := os.ReadFile(tokenPath())
	if err == nil {
		t := strings.TrimSpace(string(b))
		if tokenPattern.MatchString(t) {
			// Only the user may read it, whatever made it otherwise
			if err := os.Chmod(tokenPath(), 0o600); err != nil {
				return "", err
			}
			return t, nil
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	return writeToken()
}

// writeToken puts a new token in the file and returns it.
func writeToken() (string, error) {
	b := make([]byte, 32)
	rand.Read(b)
	t := hex.EncodeToString(b)
	if err := os.MkdirAll(filepath.Dir(tokenPath()), 0o700); err != nil {
		return "", err
	}
	tmp := tokenPath() + ".tmp"
	if err := os.WriteFile(tmp, []byte(t+"\n"), 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, tokenPath()); err != nil {
		return "", err
	}
	return t, nil
}

// resetToken makes a new token and stops the server on the port, which holds
// the old one; gh site then starts it again with the new one.
func resetToken(_ context.Context, port int, stdout io.Writer) error {
	if _, err := writeToken(); err != nil {
		return fmt.Errorf("make a new token: %w", err)
	}
	fmt.Fprintln(stdout, "made a new token; the URLs given before no longer open gh-site")
	if h, ok := probe(port); ok {
		return stopServer(port, h)
	}
	return nil
}
