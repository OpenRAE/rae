package store

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSQLiteReopenPreservesOpaqueControlRowAndRefusesItsSnapshot(t *testing.T) {
	dir := t.TempDir()
	const stream = "participant.legacy"
	opaque := json.RawMessage(`{}`)
	key := historyKey(exampleHistory, stream, 0)
	if !t.Run("write fixture", func(t *testing.T) {
		seedOpaqueSQLiteControlRow(t, dir, stream, key, opaque)
	}) {
		return
	}
	store := sqliteFixture(t, dir)
	ctx := t.Context()
	expectStoreError(t, store.AdmitRuntime(ctx, ledgerTestTarget, ledgerTestRun), errCorruptStore)
	readback, err := openSQLite(ctx, filepath.Join(dir, databaseName), "ro")
	expectStoreError(t, err, nil)
	t.Cleanup(func() { expectStoreError(t, readback.close(), nil) })
	var retained cell
	err = readback.connection.QueryRowContext(ctx, "SELECT payload,digest FROM "+ledgerTable+" WHERE family=$1 AND coordinate=$2",
		key.family, key.id).Scan(&retained.data, &retained.hash)
	if err != nil || check(retained) != nil || !bytes.Equal(retained.data, opaque) {
		t.Fatalf("refusing the opaque snapshot changed its durable row: %v", err)
	}
}

func seedOpaqueSQLiteControlRow(t *testing.T, dir, stream string, key cellKey, opaque json.RawMessage) {
	t.Helper()
	store, ok := sqliteFixture(t, dir).(*durableLedger)
	if !ok {
		t.Fatal("SQLite constructor returned a different store")
	}
	ctx := t.Context()
	expectStoreError(t, store.AdmitRuntime(ctx, ledgerTestTarget, ledgerTestRun), nil)
	state, err := store.LoadSnapshotState(ctx)
	expectStoreError(t, err, nil)
	invalid, err := json.Marshal(map[string][]json.RawMessage{stream: {opaque}})
	expectStoreError(t, err, nil)
	expectStoreError(t, state.Snapshot.ParticipantControlHistory.UnmarshalJSON(invalid), nil)
	_, err = store.SaveSnapshot(ctx, state.Snapshot, state.Revision)
	expectStoreError(t, err, errBadSnapshot)
	valid, err := os.ReadFile("../../../../contracts/fixtures/participant-runtime/participant-control-occurrence-v1/valid/proposal.json")
	expectStoreError(t, err, nil)
	shape, err := json.Marshal(map[string][]json.RawMessage{stream: {valid}})
	expectStoreError(t, err, nil)
	expectStoreError(t, state.Snapshot.ParticipantControlHistory.UnmarshalJSON(shape), nil)
	_, err = store.SaveSnapshot(ctx, state.Snapshot, state.Revision)
	expectStoreError(t, err, nil)
	// Retain the invalid value under correct row and stream digests.
	err = store.withState(ctx, func(rows cells, meta catalog) error {
		header, loadErr := snapshotHeader(ctx, rows, meta)
		if loadErr != nil {
			return loadErr
		}
		header.Streams[exampleHistory][stream] = historyMeasure{Length: 1, Digest: historyDigest([]json.RawMessage{opaque})}
		if writeErr := putEncoded(ctx, rows, key, opaque); writeErr != nil {
			return writeErr
		}
		return putValue(ctx, rows, cellKey{snapshotFamily, snapshotID}, header)
	})
	expectStoreError(t, err, nil)
}
