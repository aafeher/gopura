// Package web contains the built interface.
package web

import (
	"embed"
	"io/fs"
)

// The folder is empty in a fresh clone. "mise run build:web" fills it.
//
//go:embed all:dist
var dist embed.FS

// Files returns the built interface. Without a build it contains nothing.
func Files() fs.FS {
	files, err := fs.Sub(dist, "dist/app")
	if err != nil {
		panic(err) // Only a wrong path does this.
	}
	return files
}
