package control

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeHealthProjectsOnlyStatusAndReasons(t *testing.T) {
	assertRuntimeHealth(t, Liveness(), `{"status":"live","reasons":[]}`)
	assertRuntimeHealth(t, Readiness(t.Context(), nil), `{"status":"unready","reasons":["startup-incomplete"]}`)
	owner, store := emptyOwner(t)
	assertRuntimeHealth(t, Readiness(t.Context(), owner), `{"status":"ready","reasons":[]}`)
	owner.draining.Store(true)
	assertRuntimeHealth(t, Readiness(t.Context(), owner), `{"status":"unready","reasons":["draining"]}`)
	owner.draining.Store(false)
	if err := owner.Close(); err != nil {
		t.Fatal(err)
	}
	assertRuntimeHealth(t, Readiness(t.Context(), owner), `{"status":"unready","reasons":["closed","lease-unavailable"]}`)
	if len(store.events) != 0 || len(store.records) != 0 {
		t.Fatal("health probes changed the ledger")
	}
}

func TestRuntimeReadinessFollowsCommittedRecoveryAndAdmission(t *testing.T) {
	owner, store := emptyOwner(t)
	store.records[interruptedID] = pendingStore(t, stateRunning).records[interruptedID]
	assertRuntimeHealth(t, Readiness(t.Context(), owner), `{"status":"ready","reasons":[]}`)
	record, _, err := owner.terminalRecord(store.records[interruptedID], settlement{state: stateIndeterminate})
	if err != nil {
		t.Fatal(err)
	}
	store.records[interruptedID] = record
	assertRuntimeHealth(t, Readiness(t.Context(), owner), `{"status":"unready","reasons":["recovery-required"]}`)
	actor := startupIdentity("operator")
	request := ResolutionRequest{OperationID: interruptedID, Disposition: AcceptCurrentSnapshot, IdempotencyKey: "resolve-health"}
	if _, err := owner.ResolveIndeterminateOperation(t.Context(), actor, request); err != nil {
		t.Fatal(err)
	}
	assertRuntimeHealth(t, Readiness(t.Context(), owner), `{"status":"ready","reasons":[]}`)
	if err := owner.StopAdmission(t.Context(), actor); err != nil {
		t.Fatal(err)
	}
	assertRuntimeHealth(t, Readiness(t.Context(), owner), `{"status":"unready","reasons":["effect-admission-stopped"]}`)
	if len(store.records) != 2 || len(store.events) != 2 || store.snapshot.Revision != 12 {
		t.Fatal("readiness changed the snapshot or created records")
	}
}

func TestRuntimeReadinessReportsRootAdmissionStopOnMountedRuns(t *testing.T) {
	root, rootStore := emptyOwner(t)
	childStore := pendingStore(t, stateRunning)
	clear(childStore.records)
	childStore.run = "run:child"
	actor := startupIdentity("operator")
	run, err := root.OpenRun(t.Context(), actor, Options{RunScope: childStore.run, Store: childStore, Lease: &ownerLease{}})
	if err != nil {
		t.Fatal(err)
	}
	assertRuntimeHealth(t, Readiness(t.Context(), run.Control()), `{"status":"ready","reasons":[]}`)
	if err := root.StopAdmission(t.Context(), actor); err != nil {
		t.Fatal(err)
	}
	assertRuntimeHealth(t, Readiness(t.Context(), run.Control()), `{"status":"unready","reasons":["effect-admission-stopped"]}`)
	if len(rootStore.events) != 1 || len(childStore.events) != 0 || len(childStore.records) != 0 {
		t.Fatal("readiness copied the root stop into the mounted ledger")
	}
}

func TestRuntimeReadinessRequiresLiveLeaseAndLedgerEvidence(t *testing.T) {
	owner, store := emptyOwner(t)
	lease, ok := owner.lease.(*ownerLease)
	if !ok {
		t.Fatal("expected the test runtime lease")
	}
	lease.lost = true
	assertRuntimeHealth(t, Readiness(t.Context(), owner), `{"status":"unready","reasons":["lease-unavailable"]}`)
	lease.lost = false
	owner.store = unavailableRuntimeStore{store, errors.New("private ledger failure detail")}
	assertRuntimeHealth(t, Readiness(t.Context(), owner), `{"status":"unready","reasons":["recovery-required"]}`)
	owner.store = store
	store.records["alias"] = pendingStore(t, stateRunning).records[interruptedID]
	assertRuntimeHealth(t, Readiness(t.Context(), owner), `{"status":"unready","reasons":["recovery-required"]}`)
	delete(store.records, "alias")
	owner.poisoned.Store(true)
	assertRuntimeHealth(t, Readiness(t.Context(), owner), `{"status":"unready","reasons":["durability-poisoned"]}`)
	if len(store.events) != 0 || len(store.records) != 0 {
		t.Fatal("unready probes wrote a record or audit")
	}
}

func TestRuntimeReadinessFailsClosedWhenTheLedgerExceedsItsBudget(t *testing.T) {
	owner, store := emptyOwner(t)
	release := make(chan struct{})
	defer close(release)
	blocked := &blockedShutdownLedger{AtomicStore: store, release: release}
	owner.store = blocked
	owner.supervision.Commit = 250 * time.Millisecond
	done := make(chan Health, 1)
	go func() { done <- Readiness(t.Context(), owner) }()
	select {
	case status := <-done:
		assertRuntimeHealth(t, status, `{"status":"unready","reasons":["recovery-required"]}`)
	case <-time.After(5 * time.Second):
		t.Fatal("readiness did not respond within its ledger budget")
	}
	if blocked.reads.Load() != 1 {
		t.Fatal("readiness did not check the ledger exactly once")
	}
}

func TestRuntimeReadinessDeadlineIncludesWaitingForTheOwnerCut(t *testing.T) {
	owner, store := emptyOwner(t)
	ledger := &closedOwnerLedger{AtomicStore: store}
	owner.store = ledger
	for _, row := range []struct {
		name string
		lock *sync.Mutex
	}{
		{"run directory", &owner.directory.gate},
		{"operation state", &owner.mutation},
	} {
		t.Run(row.name, func(t *testing.T) {
			row.lock.Lock()
			defer row.lock.Unlock()
			ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
			defer cancel()
			done := make(chan Health, 1)
			go func() { done <- Readiness(ctx, owner) }()
			select {
			case status := <-done:
				assertRuntimeHealth(t, status, `{"status":"unready","reasons":["recovery-required"]}`)
			case <-time.After(2 * time.Second):
				t.Fatal("readiness ignored its deadline while waiting to read the owner state")
			}
		})
	}
	if ledger.reads != 0 {
		t.Fatal("readiness read the ledger without the owner cut")
	}
	assertRuntimeHealth(t, Readiness(t.Context(), owner), `{"status":"ready","reasons":[]}`)
}

type blockedHealthLease struct {
	provider.OwnerLease

	entered, release, completed chan struct{}
}

func (l blockedHealthLease) AssertOwner() error {
	close(l.entered)
	<-l.release
	defer close(l.completed)
	return l.OwnerLease.AssertOwner()
}

func TestRuntimeReadinessCannotReadLedgerWithoutConfirmedLease(t *testing.T) {
	owner, store := emptyOwner(t)
	lease := blockedHealthLease{OwnerLease: owner.lease, entered: make(chan struct{}), release: make(chan struct{}), completed: make(chan struct{})}
	owner.lease = lease
	releaseStore := make(chan struct{})
	defer close(releaseStore)
	blocked := &blockedShutdownLedger{AtomicStore: store, release: releaseStore}
	owner.store = blocked
	owner.supervision.Commit = 250 * time.Millisecond
	done := make(chan Health, 1)
	go func() { done <- Readiness(t.Context(), owner) }()
	defer func() {
		close(lease.release)
		select {
		case <-lease.entered:
			<-lease.completed
		default:
		}
		owner.lease = lease.OwnerLease
	}()
	select {
	case <-lease.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("readiness did not check the lease")
	}
	select {
	case status := <-done:
		assertRuntimeHealth(t, status, `{"status":"unready","reasons":["lease-unavailable"]}`)
	case <-time.After(5 * time.Second):
		t.Fatal("readiness waited for the blocked lease past its deadline")
	}
	if blocked.reads.Load() != 0 {
		t.Fatal("readiness read the ledger before it confirmed the lease")
	}
}

func assertRuntimeHealth(t *testing.T, status Health, want string) {
	t.Helper()
	raw, err := json.Marshal(status)
	if err != nil || string(raw) != want {
		t.Fatalf("health = %s, expected %s: %v", raw, want, err)
	}
}
