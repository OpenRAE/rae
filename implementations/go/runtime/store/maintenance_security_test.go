package store

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestStoreSQLFailuresRetainTheirFaultCategory(t *testing.T) {
	for _, test := range []struct {
		code string
		want error
	}{
		{"XX001", errCorruptStore}, {"42P01", errCorruptStore}, {"40001", provider.ErrConflict},
		{"55P03", provider.ErrConflict}, {"40P01", provider.ErrConflict}, {"08003", errUnavailableStore},
	} {
		expectStoreError(t, sqlFailure(t.Context(), &pgconn.PgError{Code: test.code}), test.want)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	expectStoreError(t, sqlFailure(ctx, errors.New("driver refused the request")), context.Canceled)
}

func TestSQLiteTransactionRefusesMissingLedgerTable(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	registry := sqliteFixture(t, dir)
	expectStoreError(t, registry.AdmitRuntime(t.Context(), ledgerTestTarget, ledgerTestRun), nil)
	store, ok := registry.(*durableLedger)
	if !ok {
		t.Fatal("SQLite fixture did not expose a durable ledger")
	}
	engine, ok := store.engine.(*sqlStore)
	if !ok {
		t.Fatal("SQLite fixture did not expose a SQL transaction session")
	}
	queries := engine.queries
	engine.queries = newLedgerQueries("missing_ledger")
	key := cellKey{metaFamily, metaID}
	for _, use := range []func(cells) error{
		func(rows cells) error { _, _, err := rows.get(ctx, key); return err },
		func(rows cells) error { return rows.put(ctx, key, sealTestRow(t, `{}`)) },
		func(rows cells) error { return rows.scan(ctx, metaFamily, func(string, cell) error { return nil }) },
		func(rows cells) error { _, err := rows.deleteRange(ctx, metaFamily, "a", "z"); return err },
	} {
		expectStoreError(t, engine.transact(ctx, use), errUnavailableStore)
	}
	engine.queries = queries
	engine.beforeCommit = func(context.Context) error { return errOwnerLost }
	expectStoreError(t, store.AppendAudit(t.Context(), ledgerTestAudit()), errOwnerLost)
	engine.beforeCommit = nil
	rows, err := store.ReadAudit(t.Context())
	if err != nil || len(rows) != 0 {
		t.Fatalf("failed ownership check left an audit row: %v", err)
	}
}

func TestSQLiteStatementsHonorTheirCallerContext(t *testing.T) {
	ctx := t.Context()
	path := t.TempDir()
	seedCut(t, path, 1)
	engine, err := openSQLite(ctx, filepath.Join(path, databaseName), "rw")
	expectStoreError(t, err, nil)
	t.Cleanup(func() { expectStoreError(t, engine.close(), nil) })
	err = engine.transact(ctx, func(rows cells) error {
		statementCtx, cancel := context.WithCancel(ctx)
		cancel()
		key := cellKey{metaFamily, metaID}
		_, _, readErr := rows.get(statementCtx, key)
		expectStoreError(t, readErr, context.Canceled)
		_, found, readErr := rows.get(ctx, key)
		if !found || readErr != nil {
			t.Fatalf("canceling a statement affected the transaction: %v", readErr)
		}
		return nil
	})
	expectStoreError(t, err, nil)
}

func TestSQLiteMaintenanceRejectsInvalidArguments(t *testing.T) {
	for _, args := range [][]string{
		nil, {"other"}, {"check", "one", "two", "--target=stub", "--run-scope=run:default"},
		{"check", "--target"}, {"check", "--other"}, {"check", "--replace"}, {"backup", "one", "--target=stub", "--run-scope=run:default"},
	} {
		var output, diagnostics bytes.Buffer
		if status := RunMaintenance(t.Context(), args, &output, &diagnostics); status != 2 || output.Len() != 0 || diagnostics.Len() == 0 {
			t.Fatalf("invalid arguments %q gave status %d", args, status)
		}
	}
	var output, diagnostics bytes.Buffer
	status := RunMaintenance(t.Context(), []string{"backup", "--help"}, &output, &diagnostics)
	if status != 0 || !bytes.Contains(output.Bytes(), []byte("BACKUP_PATH")) || diagnostics.Len() != 0 {
		t.Fatalf("backup help gave status %d", status)
	}
}

func TestSQLiteAdmissionRequiresAnOwnedWALLedger(t *testing.T) {
	for _, test := range []struct {
		name      string
		statement string
		want      error
	}{
		{"journal mode", "PRAGMA journal_mode=DELETE", errCorruptStore},
		{"format version", "PRAGMA user_version=9", errUnsupportedFormat},
		{"foreign table", "DROP TABLE " + ledgerTable, errCorruptStore},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			seedCut(t, dir, 1)
			image, err := openSQLite(t.Context(), filepath.Join(dir, databaseName), "rw")
			expectStoreError(t, err, nil)
			_, err = image.connection.ExecContext(t.Context(), test.statement)
			expectStoreError(t, err, nil)
			expectStoreError(t, image.close(), nil)
			registry := sqliteFixture(t, dir)
			expectStoreError(t, registry.AdmitRuntime(t.Context(), ledgerTestTarget, ledgerTestRun), test.want)
		})
	}
}

func TestSQLiteAdmitsFilesOnlyWithTheBoundLease(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	seedCut(t, dir, 1)
	image := filepath.Join(dir, databaseName)
	expectStoreError(t, os.Chmod(image, 0o644), nil) //nolint:gosec // The fixture checks that admission repairs an overly broad file mode.
	registry, err := NewSQLite(dir)
	expectStoreError(t, err, nil)
	expectStoreError(t, registry.AdmitRuntime(ctx, ledgerTestTarget, ledgerTestRun), errOwnerRequired)
	_, err = registry.Acquire(ctx, "unscoped")
	expectStoreError(t, err, errInvalidScope)
	lease, err := registry.Acquire(ctx, ledgerTestTarget)
	expectStoreError(t, err, nil)
	t.Cleanup(func() { expectStoreError(t, errors.Join(registry.Close(), lease.Close()), nil) })
	_, err = registry.Acquire(ctx, ledgerTestTarget)
	expectStoreError(t, err, provider.ErrConflict)
	expectStoreError(t, registry.AdmitRuntime(ctx, "target:foreign", ledgerTestRun), errOwnerRequired)
	expectStoreError(t, registry.AdmitRuntime(ctx, ledgerTestTarget, ledgerTestRun), nil)
	metadata, err := os.Lstat(image)
	if err != nil || metadata.Mode().Perm() != privateFile {
		t.Fatalf("admitted database does not have private permissions: %v", err)
	}
	expectStoreError(t, lease.Close(), nil)
	expectStoreError(t, lease.AssertOwner(), errOwnerLost)
}

func TestSQLiteBackupRejectsMissingSourceAndUnsafeDestination(t *testing.T) {
	dir := openTestCopyDirectory(t)
	store := filepath.Join(dir.path, "ledger")
	path := filepath.Join(dir.path, "backup.sqlite3")
	maintenance(t, 1, "backup", store, path)
	seedCut(t, store, 1)
	expectStoreError(t, dir.root.WriteFile("regular-file", []byte("not a directory"), privateFile), nil)
	maintenance(t, 1, "backup", store, filepath.Join(dir.path, "regular-file", "backup.sqlite3"))
	expectStoreError(t, dir.root.Symlink("regular-file", "linked.sqlite3"), nil)
	maintenance(t, 1, "backup", store, filepath.Join(dir.path, "linked.sqlite3"), "--replace")
	maintenance(t, 0, "backup", store, path)
	maintenance(t, 1, restoreVerb, filepath.Join(store, databaseName), store, "--replace")
}

func openTestCopyDirectory(t *testing.T) copyDirectory {
	t.Helper()
	path := t.TempDir()
	if err := os.Chmod(path, privateDirectory); err != nil {
		t.Fatal(err)
	}
	root, dir, id, err := writableDirectory(path, false, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := closeCopyDirectory(root, dir); closeErr != nil {
			t.Error(closeErr)
		}
	})
	return copyDirectory{path: path, root: root, dir: dir, id: id}
}

func TestSQLiteBackupPublishRefusesAChangedDestination(t *testing.T) {
	for _, existing := range []bool{false, true} {
		name := "new destination"
		if existing {
			name = "replacement"
		}
		t.Run(name, func(t *testing.T) {
			dir := openTestCopyDirectory(t)
			const file = "backup.sqlite3"
			var previous fs.FileInfo
			if existing {
				expectStoreError(t, dir.root.WriteFile(file, []byte("previous"), privateFile), nil)
				var err error
				previous, err = dir.destination(file, true)
				expectStoreError(t, err, nil)
				expectStoreError(t, dir.root.Rename(file, "previous.sqlite3"), nil)
			}
			stage, err := dir.stage(".backup-")
			expectStoreError(t, err, nil)
			defer dir.removeStage(stage)
			newContents := []byte("another writer")
			expectStoreError(t, dir.root.WriteFile(file, newContents, privateFile), nil)
			published, err := dir.publish(stage, file, previous)
			if published || !errors.Is(err, provider.ErrConflict) {
				t.Fatalf("changed destination publication = %t, %v, want conflict", published, err)
			}
			contents, err := dir.root.ReadFile(file)
			if err != nil || !bytes.Equal(contents, newContents) {
				t.Fatalf("publication modified a competing destination: %v", err)
			}
		})
	}
}

func TestSQLiteRestoreRollbackRevertsPublishedImage(t *testing.T) {
	for _, retained := range []string{"", "pre-restore-test.sqlite3"} {
		t.Run(retained+" rollback", func(t *testing.T) {
			dir := openTestCopyDirectory(t)
			oldContents := []byte("previous database image")
			if retained != "" {
				expectStoreError(t, dir.root.WriteFile(retained, oldContents, privateFile), nil)
			}
			expectStoreError(t, dir.root.WriteFile(databaseName, []byte("new image"), privateFile), nil)
			installed, err := dir.root.Lstat(databaseName)
			expectStoreError(t, err, nil)
			expectStoreError(t, rollbackRestore(dir, installed, retained), nil)
			contents, err := dir.root.ReadFile(databaseName)
			if retained == "" {
				expectStoreError(t, err, fs.ErrNotExist)
				return
			}
			if err != nil || !bytes.Equal(contents, oldContents) {
				t.Fatalf("rollback did not restore the previous image: %v", err)
			}
		})
	}
}

func TestSQLiteCopyRefusesAReplacedDirectory(t *testing.T) {
	parent := openTestCopyDirectory(t)
	path := filepath.Join(parent.path, "original")
	seedCut(t, path, 1)
	root, file, identity, err := writableDirectory(path, false, true)
	expectStoreError(t, err, nil)
	t.Cleanup(func() { expectStoreError(t, closeCopyDirectory(root, file), nil) })
	bound := copyDirectory{path: path, root: root, dir: file, id: identity}
	info, err := root.Lstat(databaseName)
	expectStoreError(t, err, nil)
	expectStoreError(t, parent.root.Rename("original", "moved"), nil)
	expectStoreError(t, parent.root.Mkdir("original", privateDirectory), nil)
	_, err = bound.stage(".backup-")
	expectStoreError(t, err, errOwnerLost)
	_, err = bound.destination("backup.sqlite3", false)
	expectStoreError(t, err, errOwnerLost)
	_, err = bound.publish("staged.sqlite3", "backup.sqlite3", nil)
	expectStoreError(t, err, errOwnerLost)
	expectStoreError(t, rollbackRestore(bound, info, ""), errOwnerLost)
	_, err = parent.root.Lstat(filepath.Join("moved", databaseName))
	expectStoreError(t, err, nil)
}

func TestSQLiteRestoreRejectsUnsafeOrWrongScopeImages(t *testing.T) {
	dir := openTestCopyDirectory(t)
	source := filepath.Join(dir.path, "source")
	seedCut(t, source, 1)
	image := filepath.Join(dir.path, "backup.sqlite3")
	maintenance(t, 0, "backup", source, image)
	maintenance(t, 1, restoreVerb, filepath.Join(dir.path, "absent.sqlite3"), filepath.Join(dir.path, "missing"))
	expectStoreError(t, dir.root.Symlink("backup.sqlite3", "linked.sqlite3"), nil)
	maintenance(t, 1, restoreVerb, filepath.Join(dir.path, "linked.sqlite3"), filepath.Join(dir.path, "unsafe"))
	expectStoreError(t, dir.root.WriteFile("invalid.sqlite3", []byte("foreign format"), privateFile), nil)
	maintenance(t, 1, restoreVerb, filepath.Join(dir.path, "invalid.sqlite3"), filepath.Join(dir.path, "foreign"))
	var output, diagnostics bytes.Buffer
	result := RunMaintenance(t.Context(), []string{restoreVerb, image, filepath.Join(dir.path, "wrong-scope"), "--target=stub", "--run-scope=run:other"}, &output, &diagnostics)
	if result != 1 || diagnostics.String() != "control-plane-store-restore-failed\n" {
		t.Fatalf("restore with a different run scope = %d, want refusal", result)
	}
}

func TestSQLiteRestoreRetainsPreviousCut(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, privateDirectory); err != nil {
		t.Fatal(err)
	}
	source, destination := filepath.Join(root, "source"), filepath.Join(root, "destination")
	image := filepath.Join(root, "image.sqlite3")
	seedCut(t, source, 1)
	seedCut(t, destination, 2)
	maintenance(t, 0, "backup", source, image)
	directory, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := directory.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	before, err := directory.ReadFile("image.sqlite3")
	if err != nil {
		t.Fatal(err)
	}
	maintenance(t, 1, restoreVerb, image, destination)
	maintenance(t, 0, restoreVerb, image, destination, "--replace")
	after, err := directory.ReadFile("image.sqlite3")
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("restore source changed: %v", err)
	}
	checkRestoredCut(t, destination, 1)
	retained, err := filepath.Glob(filepath.Join(destination, "pre-restore-*.sqlite3"))
	if err != nil || len(retained) != 1 {
		t.Fatalf("retained copy count = %d, %v, want 1, nil", len(retained), err)
	}
	recovered := filepath.Join(root, "recovered")
	maintenance(t, 0, restoreVerb, retained[0], recovered)
	checkRestoredCut(t, recovered, 2)
}

func TestSQLiteRestoreRefusesReplacementWhenThePriorLedgerCannotBeRetained(t *testing.T) {
	dir := openTestCopyDirectory(t)
	source, destination := filepath.Join(dir.path, "source"), filepath.Join(dir.path, "destination")
	image := filepath.Join(dir.path, "backup.sqlite3")
	seedCut(t, source, 1)
	seedCut(t, destination, 2)
	maintenance(t, 0, "backup", source, image)
	sqliteMutation(t, destination, "UPDATE "+ledgerTable+" SET digest='damaged' WHERE family='metadata'")
	path := filepath.Join("destination", databaseName)
	previous, err := dir.root.Lstat(path)
	expectStoreError(t, err, nil)
	maintenance(t, 1, restoreVerb, image, destination, "--replace")
	actual, err := dir.root.Lstat(path)
	if err != nil || !os.SameFile(previous, actual) {
		t.Fatalf("restore replaced a ledger that it could not retain: %v", err)
	}
	registry := sqliteFixture(t, destination)
	expectStoreError(t, registry.AdmitRuntime(t.Context(), ledgerTestTarget, ledgerTestRun), errCorruptStore)
	retained, err := filepath.Glob(filepath.Join(destination, "pre-restore-*.sqlite3"))
	if err != nil || len(retained) != 0 {
		t.Fatalf("restore retained a damaged copy: %v", err)
	}
}

func seedCut(t *testing.T, dir string, count int64) {
	t.Helper()
	ctx := t.Context()
	store, err := NewSQLite(dir)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := store.Acquire(ctx, "target:stub")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := errors.Join(store.Close(), lease.Close()); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	if admitErr := store.AdmitRuntime(ctx, "target:stub", "run:default"); admitErr != nil {
		t.Fatal(admitErr)
	}
	snapshot, err := store.LoadSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for revision := range count {
		if _, saveErr := store.SaveSnapshot(ctx, snapshot, revision); saveErr != nil {
			t.Fatal(saveErr)
		}
	}
}

func checkRestoredCut(t *testing.T, dir string, want int64) {
	t.Helper()
	store := sqliteFixture(t, dir)
	if err := store.AdmitRuntime(t.Context(), "target:stub", "run:default"); err != nil {
		t.Fatal(err)
	}
	state, err := store.LoadSnapshotState(t.Context())
	if err != nil || state.Revision != want {
		t.Fatalf("restored revision = %d, %v, want %d, nil", state.Revision, err, want)
	}
}

func TestSQLiteMaintenanceRefusesWrongScopeAndSidecars(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, privateDirectory); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "source")
	image := filepath.Join(root, "copy.sqlite3")
	seedCut(t, source, 1)
	args := []string{checkVerb, source, "--target=stub", "--run-scope=run:other"}
	var out, diagnostics bytes.Buffer
	got := RunMaintenance(t.Context(), args, &out, &diagnostics)
	if got != 1 || out.Len() != 0 || diagnostics.String() != "control-plane-store-check-failed\n" {
		t.Fatalf("wrong scope returned %d and %q, want fixed refusal", got, diagnostics.String())
	}
	maintenance(t, 0, "backup", source, image)
	if err := os.WriteFile(image+"-wal", []byte("orphaned"), privateFile); err != nil {
		t.Fatal(err)
	}
	maintenance(t, 1, "backup", source, image, "--replace")
	maintenance(t, 1, restoreVerb, image, filepath.Join(root, "destination"))
	t.Setenv("WEB_CONCURRENCY", "2")
	registry, err := NewSQLite(source)
	if err != nil {
		t.Fatal(err)
	}
	if _, acquireErr := registry.Acquire(t.Context(), "target:stub"); acquireErr == nil || errors.Is(acquireErr, provider.ErrConflict) {
		t.Fatalf("unsafe worker count = %v, want configuration refusal", acquireErr)
	}
}

func FuzzStoredPayload(f *testing.F) {
	f.Add([]byte(`{"ordinary":[1,2,3]}`))
	f.Add([]byte(`{"duplicate":1,"duplicate":2}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		entry, err := encode(raw)
		if err != nil {
			return
		}
		if err := check(entry); err != nil {
			t.Fatalf("accepted payload failed its integrity check: %v", err)
		}
		entry.hash = ""
		if err := check(entry); !errors.Is(err, errCorruptStore) {
			t.Fatalf("missing digest = %v, want integrity refusal", err)
		}
	})
}

func TestBackupDoesNotReplaceAnotherRuntimeLedger(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, privateDirectory); err != nil {
		t.Fatal(err)
	}
	first, second := filepath.Join(root, "first"), filepath.Join(root, "second")
	seedCut(t, first, 1)
	seedCut(t, second, 2)
	maintenance(t, 1, "backup", first, filepath.Join(second, databaseName), "--replace")
	checkRestoredCut(t, second, 2)
	maintenance(t, 1, "backup", first, filepath.Join(first, lockName), "--replace")
	destination, err := os.OpenRoot(second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := destination.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	for _, suffix := range sidecarSuffixes() {
		t.Run(suffix, func(t *testing.T) {
			name := databaseName + suffix
			contents := []byte("retained runtime sidecar")
			if writeErr := destination.WriteFile(name, contents, privateFile); writeErr != nil {
				t.Fatal(writeErr)
			}
			maintenance(t, 1, "backup", first, filepath.Join(second, name), "--replace")
			data, readErr := destination.ReadFile(name)
			if readErr != nil || !bytes.Equal(data, contents) {
				t.Fatalf("backup changed a runtime sidecar: %v", readErr)
			}
		})
	}
}

func TestRestoreRetainsCommittedWALAfterProcessLoss(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, privateDirectory); err != nil {
		t.Fatal(err)
	}
	source, destination := filepath.Join(root, "new"), filepath.Join(root, "old")
	seedCut(t, source, 2)
	img := filepath.Join(root, "image.sqlite3")
	maintenance(t, 0, "backup", source, img)
	killSQLiteWriter(t, destination)
	if _, err := os.Lstat(filepath.Join(destination, databaseName+"-wal")); err != nil {
		t.Fatalf("crash fixture has no WAL: %v", err)
	}
	maintenance(t, 0, restoreVerb, img, destination, "--replace")
	checkRestoredCut(t, destination, 2)
	files, err := filepath.Glob(filepath.Join(destination, "pre-restore-*.sqlite3"))
	if err != nil || len(files) != 1 {
		t.Fatalf("pre-restore count = %d, %v, want one copy", len(files), err)
	}
	copyPath := filepath.Join(root, "recovered")
	maintenance(t, 0, restoreVerb, files[0], copyPath)
	checkRestoredCut(t, copyPath, 1)
}
