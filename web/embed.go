// Package web embeds the built web application.
package web

import (
	"embed"
	"io/fs"
)

// The all: prefix makes the pattern match the committed .gitkeep, so that the package compiles before the
// web application has been built.
//
//go:embed all:dist
var dist embed.FS

// Assets returns the output of `pnpm build` as it was when the binary was compiled. Without a build it has
// no index.html.
func Assets() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic("web: " + err.Error()) // Only an invalid path constant gets here.
	}
	return sub
}
