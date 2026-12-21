// Package web embeds the built frontend assets.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var distFS embed.FS

// Dist returns the embedded static asset filesystem rooted at its top level.
func Dist() (fs.FS, error) {
	return fs.Sub(distFS, "dist")
}