package store

import (
	"bytes"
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
	lastKey           cellKey
}

func (r *historyAccessRecorder) get(ctx context.Context, key cellKey) (cell, bool, error) {
	if key.family == historyFamily {
		r.pointReads++
		r.lastKey = key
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

func TestSQLiteHistoryCommitsUseOnlyNewCoordinates(t *testing.T) {
	for _, retained := range []int{8, 64, 512} {
		t.Run(fmt.Sprintf("append after %d entries", retained), func(t *testing.T) {
			checkSQLiteHistoryCommit(t, retained, true)
		})
	}
	t.Run("operation-only with retained history", func(t *testing.T) {
		checkSQLiteHistoryCommit(t, 64, false)
	})
}

func TestSQLiteSnapshotReadRefusesExternalHistoryChange(t *testing.T) {
	directory := t.TempDir()
	store := sqliteFixture(t, directory)
	ctx := t.Context()
	expectStoreError(t, store.AdmitRuntime(ctx, ledgerTestTarget, ledgerTestRun), nil)
	state, err := store.LoadSnapshotState(ctx)
	expectStoreError(t, err, nil)
	setAppendFixtureHistory(t, &state, 1)
	committed, err := store.SaveSnapshot(ctx, state.Snapshot, state.Revision)
	expectStoreError(t, err, nil)
	prior, err := store.LoadSnapshotState(ctx)
	expectStoreError(t, err, nil)
	if prior.Revision != committed.Revision {
		t.Fatal("snapshot changed before the external write")
	}
	const stream = "orchestration.workflow.flow"
	visible, _ := prior.Snapshot.OrchestrationHistory.Value()
	visible[stream] = nil
	readback, err := store.LoadSnapshotState(ctx)
	expectStoreError(t, err, nil)
	original, err := json.Marshal(committed.Snapshot)
	expectStoreError(t, err, nil)
	retained, err := json.Marshal(readback.Snapshot)
	expectStoreError(t, err, nil)
	if !bytes.Equal(retained, original) {
		t.Fatal("changing the returned history changed durable state")
	}
	key := historyKey(orchestrationHistory, stream, 0)
	replacement := sealTestRow(t, `{"event_type":"workflow_started","timestamp":"`+ledgerTestStamp+`","origin":"runtime","invocation_id":"external"}`)
	sqliteMutation(t, directory, "UPDATE "+ledgerTable+" SET payload=$1, digest=$2 WHERE family=$3 AND coordinate=$4",
		replacement.data, replacement.hash, key.family, key.id)
	_, err = store.LoadSnapshotState(ctx)
	expectStoreError(t, err, errCorruptStore)
}

func checkSQLiteHistoryCommit(t *testing.T, retained int, appendHistory bool) {
	t.Helper()
	store, ok := sqliteFixture(t, t.TempDir()).(*durableLedger)
	if !ok {
		t.Fatal("SQLite constructor returned a different store")
	}
	ctx := t.Context()
	expectStoreError(t, store.AdmitRuntime(ctx, ledgerTestTarget, ledgerTestRun), nil)
	state, err := store.LoadSnapshotState(ctx)
	expectStoreError(t, err, nil)
	setAppendFixtureHistory(t, &state, retained)
	state, err = store.SaveSnapshot(ctx, state.Snapshot, state.Revision)
	expectStoreError(t, err, nil)
	expectStoreError(t, store.SaveRecord(ctx, ledgerTestRecord(t, ledgerTestRun, "running", "history-read")), nil)
	settled := ledgerTestRecord(t, ledgerTestRun, "succeeded", "history-read")
	engine, ok := store.engine.(*sqlStore)
	if !ok {
		t.Fatal("SQLite owner did not open its SQL engine")
	}
	measured := &historyAccessStorage{storage: engine}
	store.engine = measured
	next, wantRevision := commitMeasuredSQLiteHistory(t, store, state, settled, retained, appendHistory)
	store.engine = engine
	wantReads, wantKey := 0, cellKey{}
	if appendHistory {
		wantReads, wantKey = 1, historyKey(orchestrationHistory, "orchestration.workflow.flow", retained)
	}
	reads := measured.reads
	if reads.scans != 0 || reads.pointReads != wantReads || reads.lastKey != wantKey || next.Revision != wantRevision {
		t.Fatalf("SQLite commit used %d scans and %d point reads at %v and revision %d", reads.scans, reads.pointReads, reads.lastKey, next.Revision)
	}
	assertLedgerCut(t, store, settled, wantRevision, 1)
	loaded, err := store.LoadSnapshotState(ctx)
	expectStoreError(t, err, nil)
	before, err := json.Marshal(next.Snapshot)
	expectStoreError(t, err, nil)
	after, err := json.Marshal(loaded.Snapshot)
	expectStoreError(t, err, nil)
	if !bytes.Equal(before, after) {
		t.Fatal("SQLite did not retain the committed snapshot")
	}
}

func commitMeasuredSQLiteHistory(t *testing.T, store *durableLedger, state provider.SnapshotState, settled provider.OperationRecord,
	retained int, appendHistory bool) (provider.SnapshotState, int64) {
	t.Helper()
	if appendHistory {
		setAppendFixtureHistory(t, &state, retained+1)
		audit, err := terminalAudit(settled, nil)
		expectStoreError(t, err, nil)
		next, err := store.CommitParticipantTransition(t.Context(), provider.Transition{
			Record: settled, Snapshot: state.Snapshot, ExpectedRevision: state.Revision, Audit: audit,
		})
		expectStoreError(t, err, nil)
		return next, state.Revision + 1
	}
	next, err := store.CommitTerminalOperation(t.Context(), provider.TerminalCommit{
		Record: settled, Snapshot: state.Snapshot, Mode: provider.OperationOnly, ExpectedRevision: state.Revision,
	})
	expectStoreError(t, err, nil)
	return next, state.Revision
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
