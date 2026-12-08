package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider/providertest"
)

func TestMemoryContract(t *testing.T) {
	providertest.TestStore(t, func(_ *testing.T) provider.AtomicStore {
		return NewMemory()
	})
}

func TestSQLiteContract(t *testing.T) {
	providertest.TestStore(t, func(t *testing.T) provider.AtomicStore {
		t.Helper()
		return sqliteFixture(t, t.TempDir())
	})
}

func TestSQLiteOwnerExclusionAndReopen(t *testing.T) {
	dir := t.TempDir()
	first := sqliteFixture(t, dir)
	if err := first.AdmitRuntime(t.Context(), "target:stub", "run:default"); err != nil {
		t.Fatal(err)
	}
	second, err := NewSQLite(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, competingErr := second.Acquire(t.Context(), "target:stub"); !errors.Is(competingErr, provider.ErrConflict) {
		t.Fatalf("acquire competing lease = %v, want conflict", competingErr)
	}
	state, err := first.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.SaveSnapshot(t.Context(), state.Snapshot, state.Revision); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	// Closing the store keeps the lease until supervised shutdown releases it.
	if _, err := second.Acquire(t.Context(), "target:stub"); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("acquire before lease release = %v, want conflict", err)
	}
}

func TestSQLiteMaintenanceRoundTrip(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, privateDirectory); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "store")
	backup := filepath.Join(root, "backup.sqlite3")
	restored := filepath.Join(root, "restored")
	s, err := NewSQLite(dir)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := s.Acquire(t.Context(), "target:stub")
	if err != nil {
		t.Fatal(err)
	}
	if admitErr := s.AdmitRuntime(t.Context(), "target:stub", "run:default"); admitErr != nil {
		t.Fatal(admitErr)
	}
	check := []string{"check", dir}
	maintenance(t, 1, check...)
	if closeErr := s.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if closeErr := lease.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	maintenance(t, 0, check...)
	maintenance(t, 0, "backup", dir, backup)
	maintenance(t, 1, "backup", dir, backup)
	maintenance(t, 0, "restore", backup, restored)
	maintenance(t, 0, "check", restored)
	open := sqliteFixture(t, restored)
	if admitErr := open.AdmitRuntime(t.Context(), "target:stub", "run:default"); admitErr != nil {
		t.Fatal(admitErr)
	}
	stopped, err := open.EffectAdmissionStopped(t.Context())
	if err != nil || !stopped {
		t.Fatalf("restored stop = %t, %v, want true, nil", stopped, err)
	}
}

func maintenance(t *testing.T, want int, args ...string) {
	t.Helper()
	args = append(args, "--target", "stub", "--run-scope", "run:default")
	var stdout, stderr bytes.Buffer
	got := RunMaintenance(t.Context(), args, &stdout, &stderr)
	if got != want {
		t.Fatalf("maintenance status = %d, want %d. stdout %q stderr %q", got, want, stdout.String(), stderr.String())
	}
	if got == 0 && stdout.String() != "control-plane-store-"+args[0]+"-succeeded\n" {
		t.Fatalf("stdout = %q, want fixed success label", stdout.String())
	}
	if got == 1 && (stdout.Len() != 0 || stderr.String() != "control-plane-store-"+args[0]+"-failed\n") {
		t.Fatalf("streams = %q, %q, want only fixed failure label", stdout.String(), stderr.String())
	}
}

//nolint:ireturn // Each fixture returns the same provider contract.
func sqliteFixture(t *testing.T, dir string) DurableStore {
	t.Helper()
	s, err := NewSQLite(dir)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := s.Acquire(t.Context(), "target:stub")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := lease.Close(); err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}
