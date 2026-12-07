package control

import (
	"context"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type runUnknownStoreIdentity struct{ *startupStore }

func (runUnknownStoreIdentity) Identity() provider.LedgerIdentity {
	return provider.LedgerIdentity{}
}

func TestRuntimeRunMountRequiresAuthorizedScopeAndLedger(t *testing.T) {
	root, ledger := emptyOwner(t)
	child := pendingStore(t, stateRunning)
	clear(child.records)
	child.run = "run:mount-scope"
	opts := Options{RunScope: child.run, Store: child, Lease: &ownerLease{}}
	actor := startupIdentity("operator")
	for _, row := range []struct {
		name     string
		decorate func(*Options)
		category fault.Category
	}{
		{"untargeted scope", func(options *Options) { options.RunScope = "" }, fault.InvalidInput},
		{"root scope", func(options *Options) { options.RunScope = root.scope }, fault.InvalidInput},
		{"weakened profile", func(options *Options) { options.Profile = profile.P0 }, fault.InvalidInput},
		{"unknown child ledger", func(options *Options) { options.Store = runUnknownStoreIdentity{child} }, fault.InvalidInput},
	} {
		t.Run(row.name, func(t *testing.T) {
			request := opts
			row.decorate(&request)
			if handle, err := root.OpenRun(t.Context(), actor, request); handle != nil || categoryOfRunError(err) != row.category {
				t.Fatalf("run mount accepted invalid request or returned wrong category: %v", err)
			}
			if child.admitCalls != 0 || len(ledger.decisions) != 0 {
				t.Fatal("invalid mount touched the child ledger or retained a decision")
			}
		})
	}
	if err := root.RetireRun(t.Context(), actor, opts.RunScope); categoryOfRunError(err) != fault.NotFound {
		t.Fatalf("retirement of unmounted run yielded %v", err)
	}
}

func TestRuntimeRunMountRejectsLedgerFromAnotherRun(t *testing.T) {
	root, store := emptyOwner(t)
	child := pendingStore(t, stateRunning)
	clear(child.records)
	child.run = "run:first"
	first := Options{RunScope: child.run, Store: child, Lease: &ownerLease{}}
	actor := startupIdentity("operator")
	handle, err := root.OpenRun(t.Context(), actor, first)
	if err != nil {
		t.Fatal(err)
	}
	alias := first
	alias.Lease = &ownerLease{}
	alias.RunScope = "run:alias"
	if duplicate, err := root.OpenRun(t.Context(), actor, alias); duplicate != nil || !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("alias for a mounted child ledger yielded %v", err)
	}
	if after, err := root.Run(t.Context(), actor, child.run); err != nil || after.Control() != handle.Control() || len(store.decisions) != 1 {
		t.Fatalf("refused alias rewrote the original mount: %v", err)
	}
}

type runUnavailableDecisionStore struct {
	*startupStore

	failure error
}

func (store runUnavailableDecisionStore) LoadRuntimeDecisions(context.Context) ([]provider.RuntimeDecision, error) {
	return nil, store.failure
}

func TestRuntimeRunRestorationRequiresItsMountJournal(t *testing.T) {
	root, store := emptyOwner(t)
	if err := root.Close(); err != nil {
		t.Fatal(err)
	}
	unavailable := errors.New("retained mount journal unavailable")
	reopened, err := newRuntimeOwner(t.Context(), root.target, Options{
		Profile: profile.P1, Store: runUnavailableDecisionStore{store, unavailable},
		Lease: &ownerLease{}, Authority: startupAuthority{}, Clock: testStartupClock,
	})
	if reopened != nil || !errors.Is(err, unavailable) {
		t.Fatalf("unavailable mount journal did not stop reopening: %v", err)
	}
	reopened = reopenWorkflowFixture(t, root, store)
	if !reopened.directory.permits(reopened) {
		t.Fatal("a temporary journal outage reserved the target")
	}
}

func TestRuntimeRunRestorationDoesNotOverwriteAnExistingReservation(t *testing.T) {
	root, _ := emptyOwner(t)
	store := pendingStore(t, stateRunning)
	clear(store.records)
	store.run = "run:occupied"
	mount, err := root.openScopedRun(t.Context(), startupIdentity("operator"),
		Options{RunScope: store.run, Store: store, Lease: &ownerLease{}})
	if err != nil {
		t.Fatal(err)
	}
	claim, err := mount.bindClaim(startupIdentity("operator"), provisioningDomain, "retained-effect",
		requestCommitment{valueFree: digest.SHA256([]byte("retained run effect"))})
	if err != nil {
		t.Fatal(err)
	}
	record, err := mount.newClaim(claim, stateRunning)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := record.Receipt().OperationId.Value()
	store.records[id] = record
	root.directory.reserved = root
	if err := root.directory.restore(t.Context(), mount); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("a second interrupted run claimed the existing reservation: %v", err)
	}
	if root.directory.reserved != root || !root.directory.permits(root) {
		t.Fatal("refusing the second reservation changed the first")
	}
	clear(store.records)
}
