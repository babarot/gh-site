// gh-site is a gh extension that serves a web UI for GitHub issues and pull
// requests on this machine.
package main

import (
	"os"

	"github.com/babarot/gh-site/internal/app"
)

func main() {
	os.Exit(app.Run(os.Args[1:], os.Stdout, os.Stderr))
}
