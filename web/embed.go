// Package web holds the built web app.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Files is the built web app. It is empty until "npm run build" has run.
var Files, _ = fs.Sub(dist, "dist")
