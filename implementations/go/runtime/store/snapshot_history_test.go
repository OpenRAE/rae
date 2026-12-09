package store

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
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
	store, engine := openTestMemoryLedger(t)
	ctx := t.Context()
	state, err := store.LoadSnapshotState(ctx)
	expectStoreError(t, err, nil)
	const retained = 64
	setAppendFixtureHistory(t, &state, retained)
	state, err = store.SaveSnapshot(ctx, state.Snapshot, state.Revision)
	expectStoreError(t, err, nil)
	expectStoreError(t, store.SaveRecord(ctx, ledgerTestRecord(t, ledgerTestRun, "running", "append")), nil)
	setAppendFixtureHistory(t, &state, retained+1)
	measured := &historyAccessStorage{storage: engine}
	store.engine = measured
	_, err = store.CommitTerminalOperation(ctx, provider.TerminalCommit{
		Record:   ledgerTestRecord(t, ledgerTestRun, "succeeded", "append"),
		Snapshot: state.Snapshot, Mode: provider.SnapshotBearing, ExpectedRevision: state.Revision,
	})
	expectStoreError(t, err, nil)
	if measured.reads.scans != 0 || measured.reads.pointReads != 1 {
		t.Fatalf("appending one entry took %d scans and %d point reads, want no scans and one point read", measured.reads.scans, measured.reads.pointReads)
	}
}

type historyAccessStorage struct {
	storage

	reads historyAccessRecorder
}

func (s *historyAccessStorage) transact(ctx context.Context, apply func(cells) error) error {
	return s.storage.transact(ctx, func(rows cells) error {
		s.reads = historyAccessRecorder{cells: rows}
		return apply(&s.reads)
	})
}

func setAppendFixtureHistory(t *testing.T, state *provider.SnapshotState, count int) {
	t.Helper()
	history := make([]json.RawMessage, count)
	for index := range history {
		history[index] = json.RawMessage(fmt.Sprintf(`{"event_type":"workflow_started","timestamp":%q,"origin":"runtime","invocation_id":"run-%d"}`, ledgerTestStamp, index))
	}
	raw, err := json.Marshal(map[string][]json.RawMessage{"orchestration.workflow.flow": history})
	expectStoreError(t, err, nil)
	expectStoreError(t, state.Snapshot.OrchestrationHistory.UnmarshalJSON(raw), nil)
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
