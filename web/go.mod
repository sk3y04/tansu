// The web module: REST + SSE server (web/webapi), the embedded SPA and the
// frontend source. It imports the engine library through the repository
// workspace; the replace keeps per-module builds and `go mod tidy` honest
// without a published root version per commit. Consumers ignore replace
// directives, so this is invisible downstream. See docs/adr/web-ui.md.
module github.com/sk3y04/provenance-engine/web

go 1.27.2

replace github.com/sk3y04/provenance-engine => ..
