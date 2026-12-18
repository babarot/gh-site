package app

import (
	"context"
	"io"
	"os"
	"os/exec"

	"github.com/cli/go-gh/v2/pkg/browser"
)

// opener is how a URL is opened.
type opener int

const (
	// openWithBrowser is go-gh's browser: GH_BROWSER, gh's browser setting,
	// BROWSER, and else the system's own.
	openWithBrowser opener = iota
	// openWithRex is rex open, which opens the URL on the device that
	// shows the Rex pane gh site runs in, forwarding the port first.
	openWithRex
)

// chooseOpener picks how to open a URL: a browser the user named comes
// first, then rex open inside a Rex pane (Rex sets no BROWSER), and else the
// system's browser.
func chooseOpener(getenv func(string) string, lookPath func(string) (string, error)) opener {
	if getenv("GH_BROWSER") != "" || getenv("BROWSER") != "" {
		return openWithBrowser
	}
	if getenv("REX_BLOCK") != "" {
		if _, err := lookPath("rex"); err == nil {
			return openWithRex
		}
	}
	return openWithBrowser
}

func openURL(ctx context.Context, u string, stdout, stderr io.Writer) error {
	if chooseOpener(os.Getenv, exec.LookPath) == openWithRex {
		c := exec.CommandContext(ctx, "rex", "open", u)
		c.Stdout, c.Stderr = stdout, stderr
		return c.Run()
	}
	return browser.New("", stdout, stderr).Browse(u)
}
