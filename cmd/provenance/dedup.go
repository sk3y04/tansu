package main

// dedup reports and optionally removes byte-identical files under one root.
// The vault already deduplicates by content (the blob store is
// content-addressed); this is the operator-facing tool for the output
// directories the downloaders fill, where the same bytes can land under
// several names when different URLs serve one payload.

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/spf13/cobra"

	"github.com/sk3y04/provenance-engine/internal/manifest"
)

func dedupCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "dedup DIR",
		Short: "Report (or delete) byte-identical files under a directory",
		Long: "Hashes every regular file under DIR and reports groups that share\n" +
			"one content hash. With --delete, each group keeps its\n" +
			"lexicographically first path and the duplicates are removed. The\n" +
			".provenance bookkeeping directories are never scanned.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, rerr := filepath.Abs(args[0])
			if rerr != nil {
				return rerr
			}
			if fi, serr := os.Stat(root); serr != nil || !fi.IsDir() {
				return fmt.Errorf("%s is not a directory", args[0])
			}
			groups, wasted, err := scanDuplicateGroups(root)
			if err != nil {
				return err
			}
			if len(groups) == 0 {
				fmt.Println("no duplicate content found")
				return nil
			}
			files := 0
			for _, g := range groups {
				files += len(g.Paths)
			}
			fmt.Printf("%d duplicate group(s), %d files, %s reclaimable\n", len(groups), files, humanBytes(wasted))
			for i, g := range groups {
				fmt.Printf("  group %d: %s x%d (keeps %s)\n", i+1, humanBytes(g.Size), len(g.Paths), g.Paths[0])
				for _, p := range g.Paths {
					fmt.Printf("    %s\n", p)
				}
			}
			if !flagDedupDelete {
				fmt.Println("run with --delete to remove everything but the kept path of each group")
				return nil
			}
			removed, freed, derr := deleteDuplicateGroups(root, groups)
			if derr != nil {
				return derr
			}
			fmt.Printf("deleted %d file(s), reclaimed %s\n", removed, humanBytes(freed))
			return nil
		},
	}
	cmd.Flags().BoolVar(&flagDedupDelete, "delete", false, "Delete the duplicates, keeping the lexicographically first path of each group")
	return cmd
}

// dupGroup is one set of byte-identical files. Paths are DIR-relative and
// sorted, so Paths[0] is the file --delete keeps.
type dupGroup struct {
	Sha256 string
	Size   int64
	Paths  []string
}

// scanDuplicateGroups hashes every regular file under root (skipping
// .provenance bookkeeping) and returns the groups that share content.
func scanDuplicateGroups(root string) ([]dupGroup, int64, error) {
	type entry struct {
		path string // DIR-relative, slash form, sorted before grouping is reported
		size int64
	}
	byHash := map[string][]entry{}
	var order []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() {
			if d.Name() == ".provenance" {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		hash, herr := manifest.FileSha256(path)
		if herr != nil {
			return fmt.Errorf("hash %s: %w", path, herr)
		}
		info, ierr := d.Info()
		if ierr != nil {
			return ierr
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return rerr
		}
		if _, ok := byHash[hash]; !ok {
			order = append(order, hash)
		}
		byHash[hash] = append(byHash[hash], entry{path: filepath.ToSlash(rel), size: info.Size()})
		return nil
	})
	if err != nil {
		return nil, 0, fmt.Errorf("scan %s: %w", root, err)
	}
	var groups []dupGroup
	var wasted int64
	for _, hash := range order {
		entries := byHash[hash]
		if len(entries) < 2 {
			continue
		}
		paths := make([]string, 0, len(entries))
		for _, e := range entries {
			paths = append(paths, e.path)
		}
		sort.Strings(paths)
		groups = append(groups, dupGroup{Sha256: hash, Size: entries[0].size, Paths: paths})
		wasted += int64(len(entries)-1) * entries[0].size
	}
	sort.SliceStable(groups, func(i, j int) bool { return groups[i].Sha256 < groups[j].Sha256 })
	return groups, wasted, nil
}

// deleteDuplicateGroups removes every path of each group except the first.
func deleteDuplicateGroups(root string, groups []dupGroup) (int, int64, error) {
	removed := 0
	var freed int64
	for _, g := range groups {
		for i, rel := range g.Paths {
			if i == 0 {
				continue
			}
			full := filepath.Join(root, filepath.FromSlash(rel))
			if err := os.Remove(full); err != nil {
				return removed, freed, fmt.Errorf("delete %s: %w", rel, err)
			}
			removed++
			freed += g.Size
		}
	}
	return removed, freed, nil
}
