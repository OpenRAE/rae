package control

import (
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeRunGuaranteesRemainBoundAcrossReopen(t *testing.T) {
	store := pendingStore(t, stateRunning)
	clear(store.records)
	target := &runtimeTarget{name: "stub"}
	for _, row := range []struct {
		name       string
		guarantees []string
		conflict   bool
	}{
		{"first owner", []string{"effect-observation"}, false},
		{"omitted guarantee", nil, true},
		{"different guarantee", []string{"cessation-evidence"}, true},
		{"original guarantee", []string{"effect-observation"}, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			options := Options{Profile: profile.P1, Store: store, Lease: &ownerLease{}, Authority: startupAuthority{},
				Clock: testStartupClock, RequiredOperationGuarantees: row.guarantees}
			verifyRunGuaranteeStartup(t, target, options, row.conflict)
			if len(store.decisions) != 1 || store.decisions[0].SchemaVersion() != runGuaranteesVersion || store.snapshot.Revision != 12 {
				t.Fatalf("reopen changed the retained guarantee or the snapshot at revision %d", store.snapshot.Revision)
			}
		})
	}
}

func verifyRunGuaranteeStartup(t *testing.T, target *runtimeTarget, options Options, conflict bool) {
	t.Helper()
	owner, err := newRuntimeOwner(t.Context(), target, options)
	if conflict {
		if owner != nil || !errors.Is(err, provider.ErrConflict) || target.owner.Load() != nil {
			t.Fatalf("changed guarantees left a runtime owner: %v", err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := owner.Close(); err != nil {
		t.Fatal(err)
	}
}
