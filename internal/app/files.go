package app

import (
	"encoding/base64"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// FileRootDownloads is the opaque id of the default configured download root.
// File and directory ids never expose the absolute server path: they are
// base64url of "<rootID>:<relPath>", resolved server-side.
const (
	FileRootDownloads = "downloads"
	FileRootHome      = "home"
	FileRootHost      = "host"
)

// ValidFileRootID reports whether id is a safe named download root identifier.
func ValidFileRootID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			continue
		}
		return false
	}
	return true
}

// FileRootDTO is one selectable download root in the file browser.
type FileRootDTO struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Default bool   `json:"default,omitempty"`
}

// FileRootListDTO is the configured download roots listing.
type FileRootListDTO struct {
	Roots []FileRootDTO `json:"roots"`
}

// ListFileRoots lists the configured download roots: default root first,
// custom named roots sorted alphabetically, then optional host roots (Home,
// Host). Labels never expose raw server paths.
func (s *Service) ListFileRoots() FileRootListDTO {
	ids := make([]string, 0, len(s.fileRoots))
	for id := range s.fileRoots {
		if id != FileRootDownloads && id != FileRootHome && id != FileRootHost {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	roots := make([]FileRootDTO, 0, len(s.fileRoots))
	if _, ok := s.fileRoots[FileRootDownloads]; ok {
		roots = append(roots, FileRootDTO{ID: FileRootDownloads, Label: "Downloads", Default: true})
	}
	for _, id := range ids {
		roots = append(roots, FileRootDTO{ID: id, Label: id})
	}
	if _, ok := s.fileRoots[FileRootHome]; ok {
		roots = append(roots, FileRootDTO{ID: FileRootHome, Label: "Home"})
	}
	if _, ok := s.fileRoots[FileRootHost]; ok {
		roots = append(roots, FileRootDTO{ID: FileRootHost, Label: "Host"})
	}
	return FileRootListDTO{Roots: roots}
}

// EncodeFileID builds an opaque file/directory id.
func EncodeFileID(rootID, relPath string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(rootID + ":" + relPath))
}

// DecodeFileID splits an opaque id into its root id and relative path.
func DecodeFileID(id string) (relPath, rootID string, ok bool) {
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

// ResolveFilePath maps an opaque id to a canonical path inside a known root,
// refusing anything that would escape the root.
func (s *Service) ResolveFilePath(id string) (path, rootID string, ok bool) {
	rel, rid, valid := DecodeFileID(id)
	if !valid {
		return "", "", false
	}
	root, known := s.fileRoots[rid]
	if !known {
		return "", "", false
	}
	cleanRoot := filepath.Clean(root)
	joined := filepath.Clean(filepath.Join(root, filepath.FromSlash(rel)))
	if !isWithinRoot(cleanRoot, joined) {
		return "", "", false
	}
	return joined, rid, true
}

// ResolveFileOrRoot resolves either a bare configured root ID or an opaque
// file/directory ID to its canonical path inside that root.
func (s *Service) ResolveFileOrRoot(id string) (path, rootID string, ok bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", "", false
	}
	if root, known := s.fileRoots[id]; known {
		return filepath.Clean(root), id, true
	}
	return s.ResolveFilePath(id)
}

func isWithinRoot(root, candidate string) bool {
	cleanRoot := filepath.Clean(root)
	cleanPath := filepath.Clean(candidate)
	if cleanPath == cleanRoot {
		return true
	}
	sep := string(os.PathSeparator)
	if strings.HasSuffix(cleanRoot, sep) {
		return strings.HasPrefix(cleanPath, cleanRoot)
	}
	return strings.HasPrefix(cleanPath, cleanRoot+sep)
}

func isFilesystemRoot(path string) bool {
	clean := filepath.Clean(path)
	return filepath.Dir(clean) == clean
}

// FileEntryDTO is one file-browser listing row.
// FileEntryDTO is one file-browser listing row.
type FileEntryDTO struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	IsDir      bool   `json:"isDir"`
	Bytes      int64  `json:"bytes,omitempty"`
	ModifiedAt string `json:"modifiedAt,omitempty"`
	MediaKind  string `json:"mediaKind,omitempty"`
}

// FileListingDTO is the file-browser directory response.
// FileListingDTO is the file-browser directory response.
type FileListingDTO struct {
	Root    string         `json:"root"`
	Dir     string         `json:"dir,omitempty"`
	Entries []FileEntryDTO `json:"entries"`
}

// ResolveDownloadFolder maps an opaque folder ID or root ID onto its directory
// under one of the configured download roots. An empty ID selects the default
// root. Only existing directories contained in a configured root are accepted.
func (s *Service) ResolveDownloadFolder(folderID string) (string, error) {
	path, _, err := s.resolveDownloadDir(folderID)
	if err != nil {
		return "", err
	}
	return path, nil
}

// CreateDownloadFolder creates a direct subdirectory name under parentID (a
// folder ID or root ID; the default root when empty) and returns its opaque
// entry.
func (s *Service) CreateDownloadFolder(parentID, name string) (FileEntryDTO, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return FileEntryDTO{}, NewError("validation", "folder name is required")
	}
	if name == "." || name == ".." || strings.HasPrefix(name, ".") {
		return FileEntryDTO{}, NewError("validation", "folder name must not start with a dot")
	}
	if strings.ContainsAny(name, `/\`) || strings.ContainsRune(name, 0) {
		return FileEntryDTO{}, NewError("validation", "folder name must not contain path separators")
	}
	parent, rootID, err := s.resolveDownloadDir(parentID)
	if err != nil {
		return FileEntryDTO{}, err
	}
	target := filepath.Join(parent, name)
	if info, statErr := os.Stat(target); statErr == nil {
		if info.IsDir() {
			return FileEntryDTO{}, NewError("conflict", "folder already exists")
		}
		return FileEntryDTO{}, NewError("validation", "a file with that name already exists")
	}
	if err := os.Mkdir(target, 0o755); err != nil {
		if os.IsExist(err) {
			return FileEntryDTO{}, NewError("conflict", "folder already exists")
		}
		return FileEntryDTO{}, fmt.Errorf("create folder: %w", err)
	}
	root := s.fileRoots[rootID]
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return FileEntryDTO{}, fmt.Errorf("folder id: %w", err)
	}
	return FileEntryDTO{
		ID:    EncodeFileID(rootID, filepath.ToSlash(rel)),
		Name:  name,
		IsDir: true,
	}, nil
}

func (s *Service) resolveDownloadDir(folderID string) (string, string, error) {
	folderID = strings.TrimSpace(folderID)
	if folderID == "" {
		folderID = FileRootDownloads
	}
	if root, known := s.fileRoots[folderID]; known {
		if info, err := os.Stat(root); err != nil || !info.IsDir() {
			return "", "", NewError("validation", "download root is not an existing directory")
		}
		return root, folderID, nil
	}
	path, rootID, ok := s.ResolveFilePath(folderID)
	if !ok {
		return "", "", NewError("validation", "unknown download folder")
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return "", "", NewError("validation", "download folder is not an existing directory")
	}
	if !s.withinRoot(rootID, path) {
		return "", "", NewError("validation", "download folder escapes its root")
	}
	return path, rootID, nil
}

func (s *Service) withinRoot(rootID, path string) bool {
	root, known := s.fileRoots[rootID]
	if !known {
		return false
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		realRoot = filepath.Clean(root)
	}
	realPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	return isWithinRoot(realRoot, realPath)
}

// ListFiles lists a directory under the default download root. Only opaque
// ids appear in the response; dotfiles are skipped.
func (s *Service) ListFiles(dirParam string) (FileListingDTO, error) {
	return s.ListFilesInRoot("", dirParam)
}

// ListFilesInRoot lists a directory under rootID (the default root when empty
// and no directory id is given). A directory id carries its own root id when
// rootID is omitted, preserving the original single-root API.
func (s *Service) ListFilesInRoot(rootID, dirParam string) (FileListingDTO, error) {
	dirParam = strings.TrimSpace(dirParam)
	rootID = strings.TrimSpace(rootID)
	if rootID == "" && dirParam != "" {
		if rel, rid, ok := DecodeFileID(dirParam); ok && rel != "" {
			rootID = rid
		}
	}
	if rootID == "" {
		rootID = FileRootDownloads
	}
	rootPath, known := s.fileRoots[rootID]
	if !known {
		return FileListingDTO{}, NewError("not_found", "no download root configured")
	}
	absDir := rootPath
	if dirParam != "" {
		path, rid, ok := s.ResolveFilePath(dirParam)
		if !ok || rid != rootID {
			return FileListingDTO{}, NewError("not_found", "no such directory")
		}
		info, err := os.Stat(path)
		if err != nil || !info.IsDir() {
			return FileListingDTO{}, NewError("not_found", "no such directory")
		}
		if !s.withinRoot(rootID, path) {
			return FileListingDTO{}, NewError("not_found", "no such directory")
		}
		absDir = path
	}

	entries, err := os.ReadDir(absDir)
	if err != nil {
		if os.IsNotExist(err) && dirParam == "" {
			return FileListingDTO{Root: rootID, Entries: []FileEntryDTO{}}, nil
		}
		if os.IsPermission(err) {
			return FileListingDTO{}, NewError("forbidden", "permission denied")
		}
		return FileListingDTO{}, NewError("not_found", "no such directory")
	}

	out := FileListingDTO{Root: rootID, Entries: []FileEntryDTO{}}
	if dirParam != "" {
		out.Dir = dirParam
	}
	type named struct {
		name  string
		isDir bool
		info  os.DirEntry
		stat  os.FileInfo
	}
	var sorted []named
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		childAbs := filepath.Join(absDir, e.Name())
		isDir := e.IsDir()
		var stat os.FileInfo
		if e.Type()&os.ModeSymlink != 0 {
			// Follow symlinks only when their target remains inside the root so
			// symlinked media folders are browsable without escaping confinement.
			if s.withinRoot(rootID, childAbs) {
				if fi, serr := os.Stat(childAbs); serr == nil {
					stat = fi
					isDir = fi.IsDir()
				}
			}
		}
		sorted = append(sorted, named{name: e.Name(), isDir: isDir, info: e, stat: stat})
	}
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].isDir != sorted[j].isDir {
			return sorted[i].isDir
		}
		return sorted[i].name < sorted[j].name
	})
	for _, item := range sorted {
		childAbs := filepath.Join(absDir, item.name)
		rel, rerr := filepath.Rel(rootPath, childAbs)
		if rerr != nil {
			continue
		}
		entry := FileEntryDTO{ID: EncodeFileID(rootID, filepath.ToSlash(rel)), Name: item.name, IsDir: item.isDir}
		if !item.isDir {
			info := item.stat
			if info == nil {
				if i, ierr := item.info.Info(); ierr == nil {
					info = i
				}
			}
			if info != nil {
				entry.Bytes = info.Size()
				entry.ModifiedAt = formatTimeUTC(info.ModTime())
				entry.MediaKind = MediaKindFor(item.name)
			}
		}
		out.Entries = append(out.Entries, entry)
	}
	return out, nil
}

// ResolveRawFile validates an opaque file id and returns the on-disk path.
func (s *Service) ResolveRawFile(id string) (path, name, contentType string, ok bool) {
	path, rootID, ok := s.ResolveFilePath(id)
	if !ok || !s.withinRoot(rootID, path) {
		return "", "", "", false
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return "", "", "", false
	}
	name = filepath.Base(path)
	return path, name, MediaContentType(name), true
}

// MediaKindFor classifies a file by extension into the contract mediaKind enum.
func MediaKindFor(name string) string {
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

// MediaContentType resolves a Content-Type for streaming, preferring the
// system mime table and falling back to common media types.
func MediaContentType(name string) string {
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
