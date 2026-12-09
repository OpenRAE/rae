package store

import (
	"fmt"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestStoreOperationChangesIncludeOperationOnlyCommits(t *testing.T) {
	t.Run("memory", func(t *testing.T) {
		checkOperationChanges(t, NewMemory())
	})
	t.Run("sqlite", func(t *testing.T) {
		checkOperationChanges(t, sqliteFixture(t, t.TempDir()))
	})
	t.Run("postgresql", func(t *testing.T) {
		checkOperationChanges(t, postgresFixture(t, postgresConfig(t)))
	})
}

func TestStoreOperationChangeWindowReturnsOnlyConfirmedChanges(t *testing.T) {
	store, engine := openTestMemoryLedger(t)
	record := ledgerTestRecord(t, ledgerTestRun, "running", "retained")
	expectStoreError(t, store.SaveRecord(t.Context(), record), nil)
	initial, err := store.LoadOperationChanges(t.Context(), nil)
	expectStoreError(t, err, nil)
	err = store.withState(t.Context(), func(rows cells, _ catalog) error {
		for range operationChangeWindow + 1 {
			if appendErr := appendOperationChange(t.Context(), rows, ledgerTestID); appendErr != nil {
				return appendErr
			}
		}
		return nil
	})
	expectStoreError(t, err, nil)
	replayed, err := store.LoadOperationChanges(t.Context(), &initial.Cursor)
	if err != nil || !replayed.Reset || !provider.RecordsEqual(replayed.Records[ledgerTestID], record) {
		t.Fatalf("expired cursor did not rebuild the record view: %+v, %v", replayed, err)
	}
	previous := replayed.Cursor - operationChangeWindow
	checkChangedOperation(t, store, previous, record)
	assertDamagedOperationChangeRefused(t, store, engine, replayed.Cursor)
}

func assertDamagedOperationChangeRefused(t *testing.T, store *ledger, engine *memory, last uint64) {
	t.Helper()
	for _, damage := range []struct {
		name string
		key  cellKey
		raw  string
	}{
		{"cursor", cellKey{metaFamily, operationCursorID}, `{"cursor":0}`},
		{"sequence", operationChangeKey(last), `{"cursor":1,"operation":"missing"}`},
		{"record", operationChangeKey(last), fmt.Sprintf(`{"cursor":%d,"operation":"missing"}`, last)},
		{"claim", claimKey(provider.ClaimIdentity{ActorID: "operator", OperationKind: "provisioning", IdempotencyKey: "retained"}), `{"operation":"missing"}`},
	} {
		t.Run(damage.name, func(t *testing.T) {
			before := engine.data[damage.key]
			defer func() { engine.data[damage.key] = before }()
			engine.data[damage.key] = sealTestRow(t, damage.raw)
			_, err := store.LoadOperationChanges(t.Context(), new(last-1))
			expectStoreError(t, err, errCorruptStore)
		})
	}
}

func TestStoreOperationCursorOverflowRollsBackItsRecord(t *testing.T) {
	store, _ := openTestMemoryLedger(t)
	ctx := t.Context()
	expectStoreError(t, store.withState(ctx, func(rows cells, _ catalog) error {
		return putValue(ctx, rows, cellKey{metaFamily, operationCursorID}, operationCut{Cursor: ^uint64(0)})
	}), nil)
	_, err := store.ClaimRecord(ctx, ledgerTestRecord(t, ledgerTestRun, "running", "overflow"), provider.ClaimOptions{})
	expectStoreError(t, err, provider.ErrConflict)
	changes, err := store.LoadOperationChanges(ctx, nil)
	if err != nil || len(changes.Records) != 0 {
		t.Fatalf("overflow published an operation: %+v, %v", changes, err)
	}
}

func checkOperationChanges(t *testing.T, store provider.AtomicStore) {
	t.Helper()
	ctx := t.Context()
	reader, ok := store.(provider.OperationChangeReader)
	if !ok {
		t.Fatal("the store has no operation change reader")
	}
	expectStoreError(t, store.AdmitRuntime(ctx, ledgerTestTarget, ledgerTestRun), nil)
	initial, err := reader.LoadOperationChanges(ctx, nil)
	if err != nil || !initial.Reset || len(initial.Records) != 0 {
		t.Fatalf("initial operation change view = %+v, %v", initial, err)
	}
	before := ledgerTestRecord(t, ledgerTestRun, "running", "changes")
	expectStoreError(t, store.SaveRecord(ctx, before), nil)
	claimed := checkChangedOperation(t, reader, initial.Cursor, before)
	state, err := store.LoadSnapshotState(ctx)
	expectStoreError(t, err, nil)
	after := ledgerTestRecord(t, ledgerTestRun, "succeeded", "changes")
	commit := provider.TerminalCommit{Record: after, Snapshot: state.Snapshot, Mode: provider.OperationOnly, ExpectedRevision: state.Revision}
	settled, err := store.CommitTerminalOperation(ctx, commit)
	if err != nil || settled.Revision != state.Revision {
		t.Fatalf("operation-only commit advanced the snapshot: %+v, %v", settled, err)
	}
	cursor := checkChangedOperation(t, reader, claimed, after)
	_, err = store.CommitTerminalOperation(ctx, commit)
	expectStoreError(t, err, nil)
	unchanged, err := reader.LoadOperationChanges(ctx, &cursor)
	if err != nil || unchanged.Reset || unchanged.Cursor != cursor || len(unchanged.Records) != 0 {
		t.Fatalf("a duplicate commit appeared as a new change: %+v, %v", unchanged, err)
	}
	checkOperationChangeSnapshotRevision(t, store, reader, state, cursor)
	reset, err := reader.LoadOperationChanges(ctx, new(cursor+1))
	if err != nil || !reset.Reset || reset.Cursor != cursor || !provider.RecordsEqual(reset.Records[ledgerTestID], after) {
		t.Fatalf("unknown cursor did not refresh the retained record: %+v, %v", reset, err)
	}
}

func checkOperationChangeSnapshotRevision(t *testing.T, store provider.AtomicStore, reader provider.OperationChangeReader,
	state provider.SnapshotState, cursor uint64) {
	t.Helper()
	saved, err := store.SaveSnapshot(t.Context(), state.Snapshot, state.Revision)
	expectStoreError(t, err, nil)
	changes, err := reader.LoadOperationChanges(t.Context(), &cursor)
	if err != nil || changes.Reset || changes.Cursor != cursor || len(changes.Records) != 0 ||
		changes.SnapshotRevision == nil || *changes.SnapshotRevision != saved.Revision {
		t.Fatalf("the next operation cut did not include the new snapshot revision: %+v, %v", changes, err)
	}
}

func checkChangedOperation(t *testing.T, reader provider.OperationChangeReader, previous uint64, expected provider.OperationRecord) uint64 {
	t.Helper()
	changes, err := reader.LoadOperationChanges(t.Context(), &previous)
	if err != nil || changes.Reset || changes.Cursor <= previous || len(changes.Records) != 1 ||
		!provider.RecordsEqual(changes.Records[operationID(expected)], expected) {
		t.Fatalf("cursor %d did not observe the changed record: %+v, %v", previous, changes, err)
	}
	return changes.Cursor
}
