package web

import (
	"embed"
	"io/fs"
)

// dist is the production build of web/. The placeholder file is checked in so
// that `go build ./...` works before the frontend has been built.
//
//go:embed all:dist
var dist embed.FS

// Dist returns the embedded filesystem rooted at dist/.
func Dist() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
