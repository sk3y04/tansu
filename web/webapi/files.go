package webapi

import (
	"net/http"
	"os"
	"strings"

	"github.com/sk3y04/tansu/internal/app"
)

// The file browser's domain logic (opaque ids, path containment, extension
// classification) lives in internal/app. This file streams the HTTP response.

const fileRootDownloads = app.FileRootDownloads

type fileEntryDTO = app.FileEntryDTO
type fileListingDTO = app.FileListingDTO
type fileRootListDTO = app.FileRootListDTO

type createFolderRequest struct {
	Parent string `json:"parent,omitempty"`
	Name   string `json:"name"`
}

func (s *Server) handleListFiles(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.ListFilesInRoot(strings.TrimSpace(r.URL.Query().Get("root")), r.URL.Query().Get("dir"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleListFileRoots(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.app.ListFileRoots())
}

func (s *Server) handleCreateFolder(w http.ResponseWriter, r *http.Request) {
	req, err := decodeJSON[createFolderRequest](r, defaultBodyLimit)
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.app.CreateDownloadFolder(req.Parent, req.Name)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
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
