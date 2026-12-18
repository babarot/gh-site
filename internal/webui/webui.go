// Package webui holds the built web UI, embedded into the binary. mise run ui
// builds it into dist; without that, dist holds only a placeholder and the
// server says the UI is not built.
package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// FS is the built UI, with index.html at its root.
func FS() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
