package store

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const crashStoreEnv = "RAES_GO_TEST_CRASH_STORE"

func TestSQLiteReopensAfterProcessLoss(t *testing.T) {
	dir := t.TempDir()
	killSQLiteWriter(t, dir)
	reopened := sqliteFixture(t, dir)
	if admitErr := reopened.AdmitRuntime(t.Context(), "target:stub", "run:default"); admitErr != nil {
		t.Fatal(admitErr)
	}
	state, err := reopened.LoadSnapshotState(t.Context())
	if err != nil || state.Revision != 1 {
		t.Fatalf("reopened revision = %d, %v, want 1, nil", state.Revision, err)
	}
	metadata, _ := state.Snapshot.Metadata.Value()
	if string(metadata["cut"]) != "1" {
		t.Fatalf("durable cut = %s, want committed value 1", metadata["cut"])
	}
}

func killSQLiteWriter(t *testing.T, dir string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSQLiteCrashWriter$") //nolint:gosec // Execute this test binary with a fixed child test selector.
	command.Env = append(os.Environ(), crashStoreEnv+"="+dir)
	output, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	command.Stderr = os.Stderr
	if startErr := command.Start(); startErr != nil {
		t.Fatal(startErr)
	}
	t.Cleanup(func() {
		if command.ProcessState == nil {
			_ = command.Process.Kill()
			_ = command.Wait()
		}
	})
	message, err := bufio.NewReader(output).ReadString('\n')
	if err != nil || message != "committed\n" {
		t.Fatalf("child output = %q, %v, want commit marker", message, err)
	}
	contender, err := NewSQLite(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, existsErr := contender.Acquire(t.Context(), "target:stub"); !errors.Is(existsErr, provider.ErrConflict) {
		t.Fatalf("acquire before process loss = %v, want conflict", existsErr)
	}
	if killErr := command.Process.Kill(); killErr != nil {
		t.Fatal(killErr)
	}
	if waitErr := command.Wait(); waitErr == nil {
		t.Fatal("crash writer exited normally")
	}
}

func TestSQLiteCrashWriter(t *testing.T) {
	path := os.Getenv(crashStoreEnv)
	if path == "" {
		t.Skip("child process fixture")
	}
	store := sqliteFixture(t, path)
	ctx := t.Context()
	if err := store.AdmitRuntime(ctx, "target:stub", "run:default"); err != nil {
		t.Fatal(err)
	}
	state, err := store.LoadSnapshotState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if decodeErr := state.Snapshot.Metadata.UnmarshalJSON([]byte(`{"cut":1}`)); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	if _, saveErr := store.SaveSnapshot(ctx, state.Snapshot, 0); saveErr != nil {
		t.Fatal(saveErr)
	}
	concrete, ok := store.(*durableLedger)
	if !ok {
		t.Fatal("store did not use the durable backend")
	}
	err = concrete.withState(ctx, func(rows cells, meta catalog) error {
		if decodeErr := state.Snapshot.Metadata.UnmarshalJSON([]byte(`{"cut":2}`)); decodeErr != nil {
			return decodeErr
		}
		if _, saveErr := writeSnapshot(ctx, rows, &meta, state.Snapshot); saveErr != nil {
			return saveErr
		}
		if catalogErr := writeCatalog(ctx, rows, meta); catalogErr != nil {
			return catalogErr
		}
		if _, signalErr := fmt.Fprintln(os.Stdout, "committed"); signalErr != nil {
			return signalErr
		}
		// The parent terminates this process before the second transaction commits.
		<-ctx.Done()
		return ctx.Err()
	})
	t.Fatalf("staging the interrupted transaction returned %v", err)
}

func TestSQLiteRefusesUnsafePaths(t *testing.T) {
	for _, c := range []struct {
		name     string
		sabotage func(*testing.T, string)
	}{
		{"database hard link", func(t *testing.T, dir string) {
			t.Helper()
			if err := os.Link(filepath.Join(dir, databaseName), filepath.Join(dir, "alias")); err != nil {
				t.Fatal(err)
			}
		}},
		{"sidecar symlink", func(t *testing.T, dir string) {
			t.Helper()
			if err := os.Symlink(databaseName, filepath.Join(dir, databaseName+"-wal")); err != nil {
				t.Fatal(err)
			}
		}},
		{"lease symlink", func(t *testing.T, dir string) {
			t.Helper()
			if err := os.Remove(filepath.Join(dir, lockName)); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(databaseName, filepath.Join(dir, lockName)); err != nil {
				t.Fatal(err)
			}
		}},
		{"public directory", func(t *testing.T, dir string) {
			t.Helper()
			if err := os.Chmod(dir, 0o755); err != nil { //nolint:gosec // The fixture verifies refusal of a non-private directory.
				t.Fatal(err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			initializeClosedSQLite(t, dir)
			c.sabotage(t, dir)
			maintenance(t, 1, checkVerb, dir)
		})
	}
}

func TestSQLiteRefusesForeignFormatAndDamagedCatalog(t *testing.T) {
	for _, c := range []struct {
		name, statement string
		want            error
	}{
		{"foreign format", "PRAGMA application_id=0", errUnsupportedFormat},
		{"future version", "PRAGMA user_version=2", errUnsupportedFormat},
		{"mismatched digest", "UPDATE " + ledgerTable + " SET digest='bad'", errCorruptStore},
		{"missing catalog", "DELETE FROM " + ledgerTable, errCorruptStore},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			initializeClosedSQLite(t, dir)
			sqliteMutation(t, dir, c.statement)
			registry := sqliteFixture(t, dir)
			err := registry.AdmitRuntime(t.Context(), "target:stub", "run:default")
			if !errors.Is(err, c.want) {
				t.Fatalf("damaged admission = %v, want %v", err, c.want)
			}
		})
	}
}

func TestSQLiteRefusesReplacedLease(t *testing.T) {
	dir := t.TempDir()
	store := sqliteFixture(t, dir)
	if err := store.AdmitRuntime(t.Context(), "target:stub", "run:default"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, lockName)
	if err := os.Rename(path, path+".replaced"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("replacement"), privateFile); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadSnapshotState(t.Context()); !errors.Is(err, errOwnerLost) {
		t.Fatalf("read after replacing lock = %v, want owner-lost error", err)
	}
}

func initializeClosedSQLite(t *testing.T, dir string) {
	t.Helper()
	s, err := NewSQLite(dir)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := s.Acquire(t.Context(), "target:stub")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := errors.Join(s.Close(), lease.Close()); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	if err := s.AdmitRuntime(t.Context(), "target:stub", "run:default"); err != nil {
		t.Fatal(err)
	}
}

func sqliteMutation(t *testing.T, dir, statement string, args ...any) {
	t.Helper()
	store, err := openSQLite(t.Context(), filepath.Join(dir, databaseName), "rw")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := store.close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	if _, err := store.connection.ExecContext(t.Context(), statement, args...); err != nil {
		t.Fatal(err)
	}
}
