package webapi

import (
	"encoding/base64"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// fileRootDownloads is the opaque id of the configured download root (the
// session output directory). File and directory ids never expose the absolute
// server path: they are base64url of "<rootID>:<relPath>", resolved server-side.
const fileRootDownloads = "downloads"

// encodeFileID builds an opaque file/directory id. The root id and relative path
// are joined with a single ":" — root ids never contain ":", so the first
// separator splits them and the relative path may contain ":".
func encodeFileID(rootID, relPath string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(rootID + ":" + relPath))
}

// decodeFileID reverses encodeFileID. It reports false for malformed ids.
func decodeFileID(id string) (relPath, rootID string, ok bool) {
	raw, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil {
		return "", "", false
	}
	s := string(raw)
	i := strings.Index(s, ":")
	if i <= 0 || i == len(s)-1 {
		return "", "", false
	}
	return s[i+1:], s[:i], true
}

// resolveFilePath maps an opaque id to a canonical path inside a known root,
// refusing anything that would escape the root.
func (s *Server) resolveFilePath(id string) (path, rootID string, ok bool) {
	rel, rid, valid := decodeFileID(id)
	if !valid {
		return "", "", false
	}
	root, known := s.fileRoots[rid]
	if !known {
		return "", "", false
	}
	cleanRoot := filepath.Clean(root)
	joined := filepath.Clean(filepath.Join(root, filepath.FromSlash(rel)))
	if joined != cleanRoot && !strings.HasPrefix(joined, cleanRoot+string(os.PathSeparator)) {
		return "", "", false
	}
	return joined, rid, true
}

type fileEntryDTO struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	IsDir      bool   `json:"isDir"`
	Bytes      int64  `json:"bytes,omitempty"`
	ModifiedAt string `json:"modifiedAt,omitempty"`
	MediaKind  string `json:"mediaKind,omitempty"`
}

type fileListingDTO struct {
	Root    string         `json:"root"`
	Dir     string         `json:"dir,omitempty"`
	Entries []fileEntryDTO `json:"entries"`
}

// handleListFiles lists a directory under the configured download roots. Only
// opaque ids appear in the response — never an absolute server path. Dotfiles
// are skipped so the media browser shows content, not server bookkeeping.
func (s *Server) handleListFiles(w http.ResponseWriter, r *http.Request) {
	dirParam := strings.TrimSpace(r.URL.Query().Get("dir"))
	rootID := fileRootDownloads
	absDir := s.fileRoots[fileRootDownloads]
	if dirParam != "" {
		path, rid, ok := s.resolveFilePath(dirParam)
		if !ok {
			writeError(w, &APIError{Code: CodeNotFound, Message: "no such directory", Status: http.StatusNotFound})
			return
		}
		info, err := os.Stat(path)
		if err != nil || !info.IsDir() {
			writeError(w, &APIError{Code: CodeNotFound, Message: "no such directory", Status: http.StatusNotFound})
			return
		}
		rootID = rid
		absDir = path
	} else if _, known := s.fileRoots[fileRootDownloads]; !known {
		writeError(w, &APIError{Code: CodeNotFound, Message: "no download root configured", Status: http.StatusNotFound})
		return
	}

	rootPath := s.fileRoots[rootID]
	entries, err := os.ReadDir(absDir)
	if err != nil {
		if os.IsNotExist(err) && dirParam == "" {
			// Root does not exist yet: an empty listing is honest.
			writeJSON(w, http.StatusOK, fileListingDTO{Root: rootID, Entries: []fileEntryDTO{}})
			return
		}
		writeError(w, &APIError{Code: CodeNotFound, Message: "no such directory", Status: http.StatusNotFound})
		return
	}

	out := fileListingDTO{Root: rootID, Entries: []fileEntryDTO{}}
	if dirParam != "" {
		out.Dir = dirParam
	}
	type named struct {
		name string
		info os.DirEntry
	}
	var sorted []named
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		sorted = append(sorted, named{name: e.Name(), info: e})
	}
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].info.IsDir() != sorted[j].info.IsDir() {
			return sorted[i].info.IsDir()
		}
		return sorted[i].name < sorted[j].name
	})
	for _, item := range sorted {
		childAbs := filepath.Join(absDir, item.name)
		rel, rerr := filepath.Rel(rootPath, childAbs)
		if rerr != nil {
			continue
		}
		entry := fileEntryDTO{ID: encodeFileID(rootID, filepath.ToSlash(rel)), Name: item.name, IsDir: item.info.IsDir()}
		if !item.info.IsDir() {
			if info, ierr := item.info.Info(); ierr == nil {
				entry.Bytes = info.Size()
				entry.ModifiedAt = formatTimeUTC(info.ModTime())
				entry.MediaKind = mediaKindFor(item.name)
			}
		}
		out.Entries = append(out.Entries, entry)
	}
	writeJSON(w, http.StatusOK, out)
}

// handleGetFileRaw streams a file's bytes for preview. Range requests are
// honored by http.ServeContent (206 partial, 416 unsatisfiable).
func (s *Server) handleGetFileRaw(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	path, _, ok := s.resolveFilePath(id)
	if !ok {
		writeError(w, &APIError{Code: CodeNotFound, Message: "no such file", Status: http.StatusNotFound})
		return
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		writeError(w, &APIError{Code: CodeNotFound, Message: "no such file", Status: http.StatusNotFound})
		return
	}
	f, err := os.Open(path)
	if err != nil {
		writeError(w, &APIError{Code: CodeNotFound, Message: "no such file", Status: http.StatusNotFound})
		return
	}
	defer func() { _ = f.Close() }()
	name := filepath.Base(path)
	if ct := mediaContentType(name); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	http.ServeContent(w, r, name, info.ModTime(), f)
}

// mediaKindFor classifies a file by extension into the contract's mediaKind enum.
func mediaKindFor(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp4", ".mkv", ".webm", ".mov", ".avi", ".m4v", ".wmv", ".flv", ".mpg", ".mpeg":
		return "video"
	case ".mp3", ".m4a", ".flac", ".ogg", ".oga", ".wav", ".opus", ".mka", ".aac":
		return "audio"
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".bmp", ".avif", ".tif", ".tiff":
		return "image"
	case ".zip", ".tar", ".gz", ".tgz", ".bz2", ".7z", ".rar", ".xz", ".zst":
		return "archive"
	case ".txt", ".json", ".md", ".csv", ".log", ".yaml", ".yml", ".xml", ".html", ".srt", ".vtt":
		return "text"
	default:
		return "other"
	}
}

// mediaContentType resolves a Content-Type for streaming, preferring the system
// mime table and falling back to a few common media types it may not know.
func mediaContentType(name string) string {
	if ct := mime.TypeByExtension(strings.ToLower(filepath.Ext(name))); ct != "" {
		return ct
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp4":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mkv":
		return "video/x-matroska"
	case ".mp3":
		return "audio/mpeg"
	case ".m4a":
		return "audio/mp4"
	case ".flac":
		return "audio/flac"
	case ".opus":
		return "audio/ogg"
	case ".wav":
		return "audio/wav"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	default:
		return ""
	}
}
