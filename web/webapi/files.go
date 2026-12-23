package webapi

import (
	"net/http"
	"os"

	"github.com/sk3y04/provenance-engine/internal/app"
)

// The file browser's domain logic (opaque ids, path containment, extension
// classification) lives in internal/app. This file streams the HTTP response.

const fileRootDownloads = app.FileRootDownloads

type fileEntryDTO = app.FileEntryDTO
type fileListingDTO = app.FileListingDTO

func (s *Server) handleListFiles(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.ListFiles(r.URL.Query().Get("dir"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handleGetFileRaw streams a file's bytes for preview. Range requests are
// honored by http.ServeContent (206 partial, 416 unsatisfiable).
func (s *Server) handleGetFileRaw(w http.ResponseWriter, r *http.Request) {
	path, name, ct, ok := s.app.ResolveRawFile(r.PathValue("id"))
	if !ok {
		writeError(w, app.NewError(CodeNotFound, "no such file"))
		return
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		writeError(w, app.NewError(CodeNotFound, "no such file"))
		return
	}
	f, err := os.Open(path)
	if err != nil {
		writeError(w, app.NewError(CodeNotFound, "no such file"))
		return
	}
	defer func() { _ = f.Close() }()
	if ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	http.ServeContent(w, r, name, info.ModTime(), f)
}
