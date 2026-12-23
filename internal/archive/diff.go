package archive

import (
	"fmt"
)

// DiffResult summarizes entity-level changes between two revisions.
type DiffResult struct {
	RevisionA string       `json:"revision_a"`
	RevisionB string       `json:"revision_b"`
	Added     []EntityDiff `json:"added"`
	Removed   []EntityDiff `json:"removed"`
	Changed   []EntityDiff `json:"changed"`
	Unchanged int          `json:"unchanged"`
}

// EntityDiff describes one added, removed, or changed entity.
type EntityDiff struct {
	ExternalID string      `json:"external_id"`
	Title      string      `json:"title,omitempty"`
	Changes    []FieldDiff `json:"changes,omitempty"`
}

// FieldDiff records the old and new values of a changed entity field.
type FieldDiff struct {
	Field  string `json:"field"`
	OldVal string `json:"old_val"`
	NewVal string `json:"new_val"`
}

// DiffRevisions compares two revisions and reports added, removed, and changed
// entities.
func DiffRevisions(oldRev, newRev *Revision) *DiffResult {
	result := &DiffResult{
		RevisionA: oldRev.ID,
		RevisionB: newRev.ID,
	}

	oldMap := make(map[string]*Entity)
	for i := range oldRev.Entities {
		oldMap[oldRev.Entities[i].ExternalID] = &oldRev.Entities[i]
	}
	newMap := make(map[string]*Entity)
	for i := range newRev.Entities {
		newMap[newRev.Entities[i].ExternalID] = &newRev.Entities[i]
	}

	for id, newEnt := range newMap {
		oldEnt, exists := oldMap[id]
		if !exists {
			result.Added = append(result.Added, EntityDiff{
				ExternalID: id,
				Title:      newEnt.Title,
			})
			continue
		}
		diffs := diffEntity(oldEnt, newEnt)
		if len(diffs) > 0 {
			result.Changed = append(result.Changed, EntityDiff{
				ExternalID: id,
				Title:      newEnt.Title,
				Changes:    diffs,
			})
		} else {
			result.Unchanged++
		}
	}

	for id, oldEnt := range oldMap {
		if _, exists := newMap[id]; !exists {
			result.Removed = append(result.Removed, EntityDiff{
				ExternalID: id,
				Title:      oldEnt.Title,
			})
		}
	}

	return result
}

func diffEntity(oldEnt, newEnt *Entity) []FieldDiff {
	var diffs []FieldDiff
	if oldEnt.Title != newEnt.Title {
		diffs = append(diffs, FieldDiff{"title", oldEnt.Title, newEnt.Title})
	}
	if oldEnt.Author != newEnt.Author {
		diffs = append(diffs, FieldDiff{"author", oldEnt.Author, newEnt.Author})
	}
	if oldEnt.Kind != newEnt.Kind {
		diffs = append(diffs, FieldDiff{"kind", oldEnt.Kind, newEnt.Kind})
	}

	oldText := ""
	newText := ""
	if oldEnt.Text != nil {
		oldText = oldEnt.Text.Content
	}
	if newEnt.Text != nil {
		newText = newEnt.Text.Content
	}
	if oldText != newText {
		diffs = append(diffs, FieldDiff{"text", fmt.Sprintf("%d chars", len(oldText)), fmt.Sprintf("%d chars", len(newText))})
	}

	oldArts := artifactSet(oldEnt.Artifacts)
	newArts := artifactSet(newEnt.Artifacts)
	if fmt.Sprint(oldArts) != fmt.Sprint(newArts) {
		diffs = append(diffs, FieldDiff{"artifacts", fmt.Sprintf("%v", oldArts), fmt.Sprintf("%v", newArts)})
	}

	return diffs
}

func artifactSet(hashes []string) []string {
	seen := make(map[string]bool)
	var result []string
	for _, h := range hashes {
		if seen[h] {
			continue
		}
		seen[h] = true
		short := h
		if len(h) > 12 {
			short = h[:12]
		}
		result = append(result, short)
	}
	return result
}
