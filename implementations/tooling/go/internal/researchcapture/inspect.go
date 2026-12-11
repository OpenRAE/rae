// Package researchcapture owns immutable research evidence and its replay lifecycle.
package researchcapture

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Record identifies an admitted evidence manifest by its exact bytes and revision.
type Record struct {
	Path     string
	SHA256   string
	Revision string
}

// Inventory contains all admitted releases and the selected recorded observation.
// Selection for replay does not assert that the observation binds current sources.
type Inventory struct {
	Records  []Record
	Selected string
}

// Inspect admits the whole evidence inventory before selecting a recorded release.
// It retains the capture command's history, pin, retention and ambiguity checks.
func Inspect(ctx context.Context, root string, familyName string) (Inventory, error) {
	if err := ctx.Err(); err != nil {
		return Inventory{}, err
	}
	selectedFamily, known := evidenceFamily(familyName)
	if !known {
		return Inventory{}, refusal("unknown research evidence family")
	}
	absolute, err := filepath.Abs(root)
	if err != nil || !safePath(strings.TrimPrefix(absolute, "/")) {
		return Inventory{}, refusal("research evidence repository is unavailable")
	}
	repo, err := os.OpenRoot(absolute)
	if err != nil {
		return Inventory{}, refusal("research evidence repository is unavailable")
	}
	defer func() { _ = repo.Close() }()
	store := evidenceStore{root: absolute, repo: repo, family: selectedFamily, now: time.Now} //nolint:forbidigo // The read-only boundary supplies the clock for capture-date admission.
	index, err := store.inventory(ctx, verifyCommand)
	if err != nil {
		return Inventory{}, err
	}
	if err = index.requireRetention(""); err != nil {
		return Inventory{}, err
	}
	selected, err := store.recordedSelection(index)
	if err != nil {
		return Inventory{}, err
	}
	result := Inventory{Selected: selected.path}
	for _, name := range sortedPaths(index.records) {
		record := index.records[name]
		result.Records = append(result.Records, Record{Path: name, SHA256: record.digest, Revision: record.revision})
	}
	return result, ctx.Err()
}

func (s evidenceStore) recordedSelection(index *evidenceInventory) (captureRecord, error) {
	var dated []timedRecord
	for _, record := range candidates(index, "", "") {
		snapshot, _, err := s.json(text(record.manifest["snapshot_path"]), documentLimit)
		if err != nil {
			return captureRecord{}, err
		}
		at, err := captureDate(text(snapshot["captured_at"]), s.now())
		if err != nil {
			return captureRecord{}, err
		}
		dated = append(dated, timedRecord{captureRecord: record, at: at})
	}
	return mostRecent(dated, false)
}
