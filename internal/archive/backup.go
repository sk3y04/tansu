package archive

// The vault backup: a deterministic, content-preserving tar.gz of the vault
// directory, written atomically. The engine's own guidance said "use
// tar/cp -a"; this makes the tool do it, with a manifest inside the archive
// so a restore knows what it holds.

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sk3y04/provenance-engine/internal/version"
)

// BackupManifest is the first thing a restore should read: it is stored as the
// archive's final entry under BackupManifestName.
type BackupManifest struct {
	Format      string    `json:"format"`
	CreatedAt   time.Time `json:"created_at"`
	SourceName  string    `json:"source_name"`
	ToolVersion string    `json:"tool_version"`
	Files       int       `json:"files"`
	Bytes       int64     `json:"bytes"`
	Links       int       `json:"links"`
	Dirs        int       `json:"dirs"`
}

// BackupManifestName is the manifest entry inside the archive.
const BackupManifestName = "_provenance-backup.json"

// BackupFormatVersion identifies the manifest schema.
const BackupFormatVersion = "provenance/vault-backup+1"

// BackupStats reports what was archived.
type BackupStats struct {
	Files    int           `json:"files"`
	Bytes    int64         `json:"bytes"`
	Links    int           `json:"links"`
	Dirs     int           `json:"dirs"`
	Duration time.Duration `json:"duration"`
}

// BackupVault archives srcRoot into destPath as a gzip'd tar, created
// atomically (a temporary file is renamed over the destination). Entries are
// in walk order, which filepath.WalkDir keeps sorted, so two backups of the
// same vault state differ only in the manifest timestamps. A destination
// inside the source is refused: the archive would contain itself.
func BackupVault(ctx context.Context, srcRoot, destPath string) (stats BackupStats, err error) {
	started := time.Now()
	srcRoot, err = filepath.Abs(srcRoot)
	if err != nil {
		return BackupStats{}, fmt.Errorf("resolve source: %w", err)
	}
	fi, serr := os.Stat(srcRoot)
	if serr != nil {
		return BackupStats{}, fmt.Errorf("source vault: %w", serr)
	}
	if !fi.IsDir() {
		return BackupStats{}, fmt.Errorf("source vault %s is not a directory", srcRoot)
	}
	destPath, err = filepath.Abs(destPath)
	if err != nil {
		return BackupStats{}, fmt.Errorf("resolve destination: %w", err)
	}
	if destPath == srcRoot || isSubPath(srcRoot, destPath) {
		return BackupStats{}, fmt.Errorf("destination %s is inside the source vault %s; the archive would contain itself", destPath, srcRoot)
	}
	if derr := os.MkdirAll(filepath.Dir(destPath), 0o755); derr != nil {
		return BackupStats{}, fmt.Errorf("create destination directory: %w", derr)
	}

	tmpPath := destPath + ".tmp"
	f, oerr := os.OpenFile(tmpPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if oerr != nil {
		return BackupStats{}, fmt.Errorf("create destination: %w", oerr)
	}
	defer func() {
		// A failed backup must not leave a half archive at the destination.
		if err != nil {
			_ = f.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	walkErr := filepath.WalkDir(srcRoot, func(path string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, rerr := filepath.Rel(srcRoot, path)
		if rerr != nil {
			return rerr
		}
		if rel == "." {
			return nil // The root itself is implied by the destination.
		}
		info, ierr := d.Info()
		if ierr != nil {
			return ierr
		}
		name := filepath.ToSlash(rel)
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			target, lerr := os.Readlink(path)
			if lerr != nil {
				return lerr
			}
			if herr := tw.WriteHeader(&tar.Header{
				Typeflag: tar.TypeSymlink, Name: name, Linkname: target,
				ModTime: info.ModTime(), Format: tar.FormatPAX,
			}); herr != nil {
				return herr
			}
			stats.Links++
			return nil
		case d.IsDir():
			// Only the permission bits: tar's Typeflag carries the type, and
			// PAX refuses headers whose Mode includes Go's 1<<31 type bits.
			if herr := tw.WriteHeader(&tar.Header{
				Typeflag: tar.TypeDir, Name: name + "/", Mode: int64(info.Mode().Perm()),
				ModTime: info.ModTime(), Format: tar.FormatPAX,
			}); herr != nil {
				return herr
			}
			stats.Dirs++
			return nil
		case info.Mode().IsRegular():
			herr := writeRegularFileEntry(tw, path, name, info)
			if herr != nil {
				return herr
			}
			stats.Files++
			stats.Bytes += info.Size()
			return nil
		default:
			// Sockets, devices and pipes carry no vault data.
			return nil
		}
	})
	if walkErr != nil {
		err = fmt.Errorf("walk vault: %w", walkErr)
		return stats, err
	}

	manifest := BackupManifest{
		Format:      BackupFormatVersion,
		CreatedAt:   time.Now().UTC(),
		SourceName:  filepath.Base(srcRoot),
		ToolVersion: version.Version,
		Files:       stats.Files,
		Bytes:       stats.Bytes,
		Links:       stats.Links,
		Dirs:        stats.Dirs,
	}
	mBytes, merr := json.MarshalIndent(manifest, "", "  ")
	if merr != nil {
		err = fmt.Errorf("marshal manifest: %w", merr)
		return stats, err
	}
	if herr := tw.WriteHeader(&tar.Header{
		Typeflag: tar.TypeReg, Name: BackupManifestName, Mode: 0o600, Size: int64(len(mBytes)),
		ModTime: manifest.CreatedAt, Format: tar.FormatPAX,
	}); herr != nil {
		err = fmt.Errorf("write manifest header: %w", herr)
		return stats, err
	}
	if _, herr := tw.Write(mBytes); herr != nil {
		err = fmt.Errorf("write manifest: %w", herr)
		return stats, err
	}

	if cerr := tw.Close(); cerr != nil {
		err = fmt.Errorf("close tar: %w", cerr)
		return stats, err
	}
	if cerr := gz.Close(); cerr != nil {
		err = fmt.Errorf("close gzip: %w", cerr)
		return stats, err
	}
	if cerr := f.Close(); cerr != nil {
		err = fmt.Errorf("close destination: %w", cerr)
		return stats, err
	}
	if rerr := os.Rename(tmpPath, destPath); rerr != nil {
		err = fmt.Errorf("publish backup: %w", rerr)
		return stats, err
	}
	stats.Duration = time.Since(started)
	return stats, nil
}

func writeRegularFileEntry(tw *tar.Writer, path, name string, info fs.FileInfo) error {
	fh, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open %s: %w", name, err)
	}
	defer func() { _ = fh.Close() }()
	hdr := &tar.Header{
		Typeflag: tar.TypeReg, Name: name, Mode: int64(info.Mode().Perm()), Size: info.Size(),
		ModTime: info.ModTime(), Format: tar.FormatPAX,
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return fmt.Errorf("write header %s: %w", name, err)
	}
	if _, err := io.Copy(tw, fh); err != nil {
		return fmt.Errorf("copy %s: %w", name, err)
	}
	return nil
}

// isSubPath reports whether child is strictly inside parent.
func isSubPath(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// ReadBackupManifest extracts the manifest from an existing backup archive.
func ReadBackupManifest(path string) (BackupManifest, error) {
	var out BackupManifest
	f, err := os.Open(path)
	if err != nil {
		return out, fmt.Errorf("open backup: %w", err)
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return out, fmt.Errorf("open backup gzip: %w", err)
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	for {
		hdr, herr := tr.Next()
		if errors.Is(herr, io.EOF) {
			return out, errors.New("backup carries no manifest")
		}
		if herr != nil {
			return out, fmt.Errorf("read backup: %w", herr)
		}
		if filepath.Clean(hdr.Name) != BackupManifestName {
			continue
		}
		body, rerr := io.ReadAll(tr)
		if rerr != nil {
			return out, fmt.Errorf("read manifest: %w", rerr)
		}
		if uerr := json.Unmarshal(body, &out); uerr != nil {
			return out, fmt.Errorf("parse manifest: %w", uerr)
		}
		return out, nil
	}
}
