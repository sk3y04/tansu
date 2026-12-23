// Package web is the web module's embed seam. `//go:embed` cannot reference a
// directory above the package, and the SPA build output lives at web/dist
// (the npm root), so the embed directive lives here at the module root and
// webapi consumes DistFS. When dist/ holds no index.html (a clean checkout
// before `make web-build`), Dist is nil and the server falls back to an
// API-only JSON hint page.
package web

import (
	"embed"
	"io/fs"
)

//go:generate npm run build

//go:embed all:dist
var distFS embed.FS

// Dist returns the embedded SPA tree rooted at dist/, or nil when the build
// output carries no index.html.
func Dist() fs.FS {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		return nil
	}
	if idx, err := fs.Stat(sub, "index.html"); err != nil || idx.IsDir() {
		return nil
	}
	return sub
}
