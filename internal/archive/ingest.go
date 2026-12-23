package archive

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/sk3y04/provenance-engine/internal/atomicfile"
	"github.com/sk3y04/provenance-engine/internal/blobstore"
	"github.com/sk3y04/provenance-engine/internal/manifest"
	"github.com/sk3y04/provenance-engine/internal/version"
)

// IngestOptions configures how a capture manifest is archived into a vault.
type IngestOptions struct {
	VaultRoot      string
	CollectionName string
	Source         Source
	Tool           string
	ToolVersion    string
	// CaptureDir is the directory the manifest was read from. When set, item
	// paths resolve against it and a manifest that claims a different output
	// directory is refused: a downloaded folder can carry a hand-edited manifest,
	// and without this a manifest could point the archive at any local tree.
	CaptureDir string
}

// IngestCaptureManifest verifies and stores the files named by a capture
// manifest, returning the committed content-addressed revision.
func IngestCaptureManifest(bs *blobstore.Store, opts IngestOptions, cm *manifest.CaptureManifest) (*Revision, error) {
	outputDir, err := resolveCaptureDir(opts, cm)
	if err != nil {
		return nil, err
	}
	toolVersion := opts.ToolVersion
	if toolVersion == "" {
		toolVersion = version.Version
	}
	rev := &Revision{
		CapturedAt:  time.Now().UTC(),
		Source:      opts.Source,
		Tool:        opts.Tool,
		ToolVersion: toolVersion,
	}

	artMap := make(map[string]Artifact)
	for _, item := range cm.Items {
		if item.Sha256 == "" || item.DownloadedPath == "" {
			continue
		}

		fullPath, err := resolveItemPath(outputDir, item.DownloadedPath)
		if err != nil {
			return nil, err
		}

		info, statErr := os.Stat(fullPath)
		if errors.Is(statErr, fs.ErrNotExist) {
			continue
		}
		if statErr != nil {
			return nil, fmt.Errorf("stat %s: %w", fullPath, statErr)
		}
		if info.IsDir() {
			return nil, fmt.Errorf("manifest path %q is a directory", item.DownloadedPath)
		}

		actual, err := manifest.FileSha256(fullPath)
		if err != nil {
			return nil, fmt.Errorf("hash %s: %w", fullPath, err)
		}
		if !strings.EqualFold(actual, item.Sha256) {
			return nil, fmt.Errorf("hash mismatch for %s: recorded %s, actual %s", fullPath, item.Sha256, actual)
		}

		blobHash, err := bs.Put(fullPath)
		if err != nil && !errors.Is(err, blobstore.ErrExists) {
			return nil, fmt.Errorf("store blob %s: %w", fullPath, err)
		}

		if _, exists := artMap[blobHash]; !exists {
			artMap[blobHash] = Artifact{
				Sha256: blobHash,
				Path:   filepath.Base(item.DownloadedPath),
				// The bytes on disk are the authority: a manifest that under- or
				// over-states a size must not become the recorded truth.
				Size: info.Size(),
				Kind: artifactKindFromItem(item.Kind),
			}
		}

		extID := item.ExternalID
		if extID == "" {
			extID = item.URL
		}

		ent := Entity{
			ExternalID:   extID,
			URL:          item.URL,
			CanonicalURL: item.CanonicalURL,
			Title:        item.Title,
			Author:       item.Author,
			PublishedAt:  item.PublishedAt,
			CapturedAt:   item.CapturedAt,
			Kind:         item.Kind,
			Extractor:    item.Extractor,
			Artifacts:    []string{blobHash},
			RawMetadata:  item.RawMetadata,
		}

		if item.Text != nil && item.Text.Body != "" {
			ent.Text = &Document{
				ExternalID: extID,
				Content:    item.Text.Body,
				Format:     DocumentFormat(item.Text.Format),
			}
		}

		rev.Entities = append(rev.Entities, ent)
	}

	for _, a := range artMap {
		rev.Artifacts = append(rev.Artifacts, a)
	}
	sort.Slice(rev.Artifacts, func(i, j int) bool { return rev.Artifacts[i].Sha256 < rev.Artifacts[j].Sha256 })
	sort.Slice(rev.Entities, func(i, j int) bool { return rev.Entities[i].ExternalID < rev.Entities[j].ExternalID })
	sort.Slice(rev.Documents, func(i, j int) bool { return rev.Documents[i].ExternalID < rev.Documents[j].ExternalID })
	sort.Slice(rev.Relations, func(i, j int) bool {
		return rev.Relations[i].From+rev.Relations[i].To < rev.Relations[j].From+rev.Relations[j].To
	})

	revID, err := computeRevisionID(rev)
	if err != nil {
		return nil, fmt.Errorf("compute revision id: %w", err)
	}
	rev.ID = revID

	return rev, nil
}

// validRevisionID reports whether id is a revision content address: a
// lowercase 64-character sha256 hex digest. Anything else could escape the
// vault's revisions directory when joined into a path.
func validRevisionID(id string) bool {
	if len(id) != sha256.Size*2 {
		return false
	}
	for _, c := range id {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// WriteRevision writes one revision, atomically.
//
// The files are written into a temporary directory beside the target and renamed
// into place, so a reader never sees a revision directory whose manifest exists
// but whose entity or artifact list is still missing. A revision id is a content
// hash, so an id that is already present names the same content and is left as it
// is rather than rewritten.
func WriteRevision(vaultRoot string, rev *Revision) error {
	if !validRevisionID(rev.ID) {
		return fmt.Errorf("invalid revision id %q", rev.ID)
	}
	parent := filepath.Join(vaultRoot, "revisions")
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return fmt.Errorf("mkdir revisions: %w", err)
	}
	final := filepath.Join(parent, rev.ID)
	if info, err := os.Stat(final); err == nil && info.IsDir() {
		return nil
	}

	tmp, err := os.MkdirTemp(parent, ".tmp-"+rev.ID[:8]+"-")
	if err != nil {
		return fmt.Errorf("create revision staging dir: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.RemoveAll(tmp)
		}
	}()

	if err := writeJSON(filepath.Join(tmp, "manifest.json"), rev); err != nil {
		return err
	}
	if err := writeJSONLines(filepath.Join(tmp, "entities.jsonl"), rev.Entities); err != nil {
		return err
	}
	if err := writeJSONLines(filepath.Join(tmp, "artifacts.jsonl"), rev.Artifacts); err != nil {
		return err
	}
	if err := writeJSONLines(filepath.Join(tmp, "documents.jsonl"), rev.Documents); err != nil {
		return err
	}
	if err := writeJSONLines(filepath.Join(tmp, "relations.jsonl"), rev.Relations); err != nil {
		return err
	}

	if err := os.Rename(tmp, final); err != nil {
		// Another writer may have committed the same content-addressed revision
		// between the stat above and this rename; that is success, not a failure.
		if info, statErr := os.Stat(final); statErr == nil && info.IsDir() {
			return nil
		}
		return fmt.Errorf("commit revision: %w", err)
	}
	committed = true
	return nil
}

// ReadRevision loads a committed revision manifest by ID.
func ReadRevision(vaultRoot, id string) (*Revision, error) {
	if !validRevisionID(id) {
		return nil, fmt.Errorf("invalid revision id %q", id)
	}
	dir := filepath.Join(vaultRoot, "revisions", id)
	path := filepath.Join(dir, "manifest.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read revision %s: %w", id, err)
	}
	var rev Revision
	if err := json.Unmarshal(data, &rev); err != nil {
		return nil, fmt.Errorf("unmarshal revision %s: %w", id, err)
	}
	return &rev, nil
}

// computeRevisionID derives a content-addressed revision ID: the same
// captured content always yields the same ID, so re-ingesting a manifest
// (retry, resume) is idempotent instead of creating a duplicate revision.
// The wall-clock capture time is metadata, not content, so it is excluded.
func computeRevisionID(rev *Revision) (string, error) {
	stable := *rev
	stable.ID = ""
	stable.CapturedAt = time.Time{}
	data, err := json.Marshal(&stable)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:]), nil
}

func artifactKindFromItem(kind string) ArtifactKind {
	k := strings.ToLower(kind)
	switch {
	case strings.Contains(k, "video") || strings.Contains(k, "animated_gif"):
		return ArtifactVideo
	case strings.Contains(k, "image") || strings.Contains(k, "photo") || strings.Contains(k, "gallery"):
		return ArtifactImage
	case strings.Contains(k, "audio") || strings.Contains(k, "mp3"):
		return ArtifactAudio
	case strings.Contains(k, "post") || strings.Contains(k, "text") || strings.Contains(k, "markdown"):
		return ArtifactText
	default:
		return ArtifactBinary
	}
}

func writeJSON(path string, v interface{}) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal: %w", err)
	}
	if err := atomicfile.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	return nil
}

func writeJSONLines(path string, items interface{}) error {
	data, err := json.Marshal(items)
	if err != nil {
		return err
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(data, &arr); err != nil {
		return err
	}
	var lines []string
	for _, item := range arr {
		lines = append(lines, string(item))
	}

	body := ""
	if len(lines) > 0 {
		body = strings.Join(lines, "\n") + "\n"
	}
	if err := atomicfile.WriteFile(path, []byte(body), 0o600); err != nil {
		return fmt.Errorf("write jsonl: %w", err)
	}
	return nil
}

// IngestFromOutput archives an output directory's captured manifests into the
// vault.
//
// It returns every revision id it wrote, in manifest order, plus the total entity
// count. Returning only the last id (as this once did) loses revisions: one output
// directory can hold several runs, and a caller that wants to cite or verify what
// was archived needs all of them.
func IngestFromOutput(_ context.Context, outputDir string, opts IngestOptions) ([]string, int, error) {
	bs := blobstore.New(opts.VaultRoot)
	// Every manifest here was found under outputDir, so that directory — not the
	// manifest's own claim — decides where item paths resolve.
	if strings.TrimSpace(opts.CaptureDir) == "" {
		opts.CaptureDir = outputDir
	}

	runs, err := manifest.ListRunManifests(outputDir)
	if err != nil {
		return nil, 0, fmt.Errorf("list runs: %w", err)
	}
	if len(runs) == 0 {
		return nil, 0, fmt.Errorf("no capture manifests found in %s/.provenance/runs/", outputDir)
	}

	totalItems := 0
	var revIDs []string
	for _, runPath := range runs {
		cm, err := manifest.ReadCaptureManifest(runPath)
		if err != nil {
			continue
		}
		rev, err := IngestCaptureManifest(bs, opts, cm)
		if err != nil {
			return nil, 0, fmt.Errorf("ingest %s: %w", runPath, err)
		}
		if rev == nil || len(rev.Entities) == 0 {
			continue
		}
		if err := WriteRevision(opts.VaultRoot, rev); err != nil {
			return nil, 0, fmt.Errorf("write revision: %w", err)
		}
		revIDs = append(revIDs, rev.ID)
		totalItems += len(rev.Entities)
	}

	if totalItems == 0 {
		return nil, 0, fmt.Errorf("no valid entities found in %s", outputDir)
	}

	return revIDs, totalItems, nil
}

// resolveCaptureDir decides which directory item paths resolve against.
//
// With a CaptureDir (the directory the manifest was found in) that directory
// wins, and a manifest naming a different one is refused: the manifest is data,
// the caller's location is context, and only one of them is trustworthy.
func resolveCaptureDir(opts IngestOptions, cm *manifest.CaptureManifest) (string, error) {
	capture := strings.TrimSpace(opts.CaptureDir)
	claimed := strings.TrimSpace(cm.OutputDir)
	if capture == "" {
		if claimed == "" {
			return "", fmt.Errorf("manifest has no output dir and the caller supplied none")
		}
		return filepath.Clean(claimed), nil
	}
	// Compare resolved paths: a caller may name the directory relatively
	// ("./downloads") while the manifest recorded the absolute form, and that is
	// the same tree, not a mismatch.
	captureAbs, err := filepath.Abs(capture)
	if err != nil {
		return "", fmt.Errorf("resolve capture dir %q: %w", capture, err)
	}
	if claimed != "" {
		claimedAbs, err := filepath.Abs(claimed)
		if err != nil {
			return "", fmt.Errorf("resolve manifest output dir %q: %w", claimed, err)
		}
		if claimedAbs != captureAbs {
			return "", fmt.Errorf("manifest output dir %q does not match its location %q", claimed, captureAbs)
		}
	}
	return filepath.Clean(captureAbs), nil
}

// resolveItemPath joins a manifest-relative path onto the capture directory and
// refuses anything that would leave it. The check is per path component, so a
// legitimate name such as "..notes/track.mp3" is not mistaken for an escape.
func resolveItemPath(outputDir, downloadedPath string) (string, error) {
	// Windows reports "/etc/passwd" as rooted but not absolute; reject any
	// leading separator and volume name explicitly so the check holds on every
	// platform a manifest might be opened on.
	if filepath.IsAbs(downloadedPath) || filepath.VolumeName(downloadedPath) != "" ||
		strings.HasPrefix(downloadedPath, "/") || strings.HasPrefix(downloadedPath, `\`) {
		return "", fmt.Errorf("manifest path %q is absolute", downloadedPath)
	}
	if strings.ContainsRune(downloadedPath, 0) {
		return "", fmt.Errorf("manifest path %q contains a NUL byte", downloadedPath)
	}
	full := filepath.Join(outputDir, downloadedPath)
	rel, err := filepath.Rel(outputDir, full)
	if err != nil {
		return "", fmt.Errorf("manifest path %q: %w", downloadedPath, err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || strings.HasPrefix(rel, "../") {
		return "", fmt.Errorf("manifest path %q escapes output dir", downloadedPath)
	}
	return full, nil
}
