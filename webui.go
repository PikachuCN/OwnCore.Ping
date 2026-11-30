package owncoreping

import (
	"embed"
	"io/fs"
)

//go:embed all:frontend/dist
var embeddedFrontend embed.FS

// WebDistFS returns the embedded production frontend/dist filesystem for SPA serving.
// Only cmd/owncore-ping imports this package; cmd/owncore-agent never imports it.
func WebDistFS() (fs.FS, error) {
	return fs.Sub(embeddedFrontend, "frontend/dist")
}
