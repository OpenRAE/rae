package store

import (
	"context"
	"encoding/json"
	"testing"
)

const exampleHistory = "participant_control_history"

type historyAccessRecorder struct {
	cells

	pointReads, scans int
}

func (r *historyAccessRecorder) get(ctx context.Context, key cellKey) (cell, bool, error) {
	if key.family == historyFamily {
		r.pointReads++
	}
	return r.cells.get(ctx, key)
}

func (r *historyAccessRecorder) scan(ctx context.Context, family string, visit func(string, cell) error) error {
	if family == historyFamily {
		r.scans++
	}
	return r.cells.scan(ctx, family, visit)
}

func TestRuntimeSnapshotBatchesRetainedHistoryReads(t *testing.T) {
	rows, retained, entries := historyFixture(t)
	if err := restoreHistory(t.Context(), rows, retained); err != nil {
		t.Fatal(err)
	}
	if rows.scans != 1 || rows.pointReads != 0 {
		t.Fatalf("%d history entries took %d scans and %d point reads, want one scan and no point reads", len(entries), rows.scans, rows.pointReads)
	}
}

func TestRuntimeSnapshotAppendReadsOnlyNewCoordinates(t *testing.T) {
	rows, retained, entries := historyFixture(t)
	entries = append(entries, json.RawMessage(`{"event_id":"new"}`))
	change := snapshotChange{document: snapshotDocument{}, history: historyProjection{exampleHistory: {"participant.red": entries}}}
	meta := catalog{Version: formatVersion, Revision: 5}
	if _, err := writeSnapshotChange(t.Context(), rows, &meta, retained, change); err != nil {
		t.Fatal(err)
	}
	if rows.scans != 0 || rows.pointReads != 1 {
		t.Fatalf("appending one entry took %d scans and %d point reads, want no scans and one point read", rows.scans, rows.pointReads)
	}
}

func historyFixture(t *testing.T) (*historyAccessRecorder, storedSnapshot, []json.RawMessage) {
	t.Helper()
	data := make(map[cellKey]cell)
	raw := json.RawMessage(`{"event_id":"present"}`)
	entry, err := encode(raw)
	if err != nil {
		t.Fatal(err)
	}
	const size = 4000
	entries := make([]json.RawMessage, size)
	for index := range size {
		entries[index] = raw
		data[historyKey(exampleHistory, "participant.red", index)] = entry
	}
	rows := &historyAccessRecorder{cells: &memoryTransaction{base: data, changes: make(map[cellKey]cell)}}
	projection := storedSnapshot{
		Document: snapshotDocument{},
		Streams:  historyIndex{exampleHistory: {"participant.red": {Length: len(entries), Digest: historyDigest(entries)}}},
	}
	return rows, projection, entries
}
