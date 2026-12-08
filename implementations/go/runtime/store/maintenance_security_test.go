package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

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
