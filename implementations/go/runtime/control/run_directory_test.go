package control

import (
	"context"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeRunMountRestoresAndReservesTarget(t *testing.T) {
	root, rootStore := emptyOwner(t)
	childStore := pendingStore(t, "running")
	clear(childStore.records)
	childStore.run = "run:child"
	actor := startupIdentity("operator")
	open := Options{RunScope: childStore.run, Store: childStore, Lease: &ownerLease{}}
	if run, err := root.OpenRun(t.Context(), actor, open); err != nil || run == nil || run.ScopeRef() != childStore.run {
		t.Fatalf("public run mount did not return its scope: %v", err)
	}
	if err := root.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := newRuntimeOwner(t.Context(), root.target, Options{
		Profile: profile.P1, Store: rootStore, Lease: &ownerLease{}, Authority: startupAuthority{}, Clock: testStartupClock,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := reopened.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	calls := 0
	effect := effectRequest{kind: "provisioning", commitment: requestCommitment{valueFree: digest.SHA256([]byte("run effect"))},
		apply: func(_ context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			calls++
			return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, nil
		}}
	if _, _, submitErr := reopened.submitEffect(t.Context(), actor, effect); !errors.Is(submitErr, provider.ErrAdmissionStopped) || calls != 0 {
		t.Fatalf("unrestored run did not block dispatch: %v", submitErr)
	}
	child := restoreRunFixture(t, reopened, actor, open)
	if _, _, err := child.submitEffect(t.Context(), actor, effect); err != nil || calls != 1 {
		t.Fatalf("restored run could not dispatch: %v", err)
	}
	if _, _, err := reopened.submitEffect(t.Context(), actor, effect); !errors.Is(err, provider.ErrAdmissionStopped) || calls != 1 {
		t.Fatalf("another run escaped the target reservation: %v", err)
	}
	if err := reopened.RetireRun(t.Context(), actor, open.RunScope); err != nil {
		t.Fatal(err)
	}
	if _, _, err := reopened.submitEffect(t.Context(), actor, effect); err != nil || calls != 2 {
		t.Fatalf("retirement did not release the target: %v", err)
	}
}

func restoreRunFixture(t *testing.T, reopened *runtimeOwner, actor Identity, open Options) *runtimeOwner {
	t.Helper()
	if run, readErr := reopened.Run(t.Context(), actor, open.RunScope); readErr == nil || run != nil {
		t.Fatal("unrestored run was visible before its ledger was opened")
	}
	open.Lease = &ownerLease{}
	child, err := reopened.openScopedRun(t.Context(), actor, open)
	if err != nil {
		t.Fatal(err)
	}
	if run, readErr := reopened.Run(t.Context(), actor, open.RunScope); readErr != nil || run == nil || run.Control() != child {
		t.Fatalf("reopened runtime did not expose its mounted child: %v", readErr)
	}
	if run, readErr := child.Run(t.Context(), actor, reopened.scope); readErr == nil || run != nil {
		t.Fatal("child run looked up another run")
	}
	return child
}

func TestRuntimeRunMountRefusesInvalidOptionsBeforeReservingTarget(t *testing.T) {
	root, rootStore := emptyOwner(t)
	childStore := pendingStore(t, stateRunning)
	clear(childStore.records)
	childStore.run = "run:child"
	actor := startupIdentity("operator")
	request := Options{RunScope: childStore.run, Store: childStore}
	if _, err := root.openScopedRun(t.Context(), actor, request); err == nil {
		t.Fatal("durable child opened without a lease")
	}
	request.Lease = &ownerLease{}
	badCrossing := request
	badCrossing.CrossingPolicy = &crossingFixture{}
	if _, err := root.openScopedRun(t.Context(), actor, badCrossing); err == nil {
		t.Fatal("child opened with a crossing resolver and no required final sink resolver")
	}
	alias := request
	alias.Store = rootStore
	if _, err := root.openScopedRun(t.Context(), actor, alias); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("child selected the root ledger: %v", err)
	}
	if len(root.directory.opened) != 0 || !root.directory.permits(root) || childStore.admitCalls != 0 {
		t.Fatalf("refused mount reserved target or accessed store: mounts %v, store admissions %d", root.directory.opened, childStore.admitCalls)
	}
	for _, row := range rootStore.decisions {
		if row.SchemaVersion() == runMountVersion {
			t.Fatal("refused mount left a durable mount decision")
		}
	}
	child, err := root.openScopedRun(t.Context(), actor, request)
	if err != nil || child == nil || child.scope != childStore.run {
		t.Fatalf("corrected child mount was refused: %v", err)
	}
	if err := child.RetireRun(t.Context(), actor, request.RunScope); err == nil {
		t.Fatal("child retired its own run")
	}
}

type reopenMountStore struct {
	*startupStore

	path        string
	unavailable bool
}

func (store *reopenMountStore) Identity() provider.LedgerIdentity {
	return provider.LedgerIdentity{Kind: "local-ledger", Coordinates: []any{store.path}}
}

func (store *reopenMountStore) AdmitRuntime(ctx context.Context, target, run string) error {
	if store.unavailable {
		return errors.New("retained ledger unavailable")
	}
	return store.startupStore.AdmitRuntime(ctx, target, run)
}

func TestRuntimeRunMountRecoversOnlyWithItsRetainedLedger(t *testing.T) {
	root, rootStore := emptyOwner(t)
	childStore := pendingStore(t, stateRunning)
	clear(childStore.records)
	childStore.run = "run:restored"
	actor := startupIdentity("operator")
	recoverable := &reopenMountStore{startupStore: childStore, path: "fixture:retained", unavailable: true}
	options := Options{RunScope: childStore.run, Store: recoverable, Lease: &ownerLease{}}
	if _, err := root.openScopedRun(t.Context(), actor, options); err == nil || root.directory.permits(root) ||
		root.directory.opened[options.RunScope] == "" {
		t.Fatalf("interrupted ledger admission lost its reservation: %v", err)
	}
	decisions := len(rootStore.decisions)
	foreign := options
	foreign.Store = &reopenMountStore{startupStore: childStore, path: "fixture:other"}
	if _, err := root.openScopedRun(t.Context(), actor, foreign); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("interrupted mount was replaced by a different ledger: %v", err)
	}
	recoverable.unavailable = false
	child, err := root.openScopedRun(t.Context(), actor, options)
	if err != nil || child == nil || !root.directory.permits(root) || len(rootStore.decisions) != decisions {
		t.Fatalf("ledger recovery created a different mount: %v", err)
	}
}

func TestRuntimeRunRetirementRequiresResolutionOfUncertainEffects(t *testing.T) {
	root, rootStore := emptyOwner(t)
	childStore := pendingStore(t, stateRunning)
	clear(childStore.records)
	childStore.run = "run:uncertain"
	actor := startupIdentity("operator")
	child, err := root.openScopedRun(t.Context(), actor, Options{RunScope: childStore.run, Store: childStore, Lease: &ownerLease{}})
	if err != nil {
		t.Fatal(err)
	}
	effect := effectRequest{kind: provisioningDomain, key: "uncertain-effect",
		commitment: requestCommitment{valueFree: digest.SHA256([]byte("fixture effect"))},
		apply: func(context.Context, binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			return runtimecontract.ApplyResult{}, errors.New("fixture response was lost")
		}}
	receipt, _, err := child.submitEffect(t.Context(), actor, effect)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	state, _ := childStore.records[id].Status().State.Value()
	if state != stateIndeterminate {
		t.Fatalf("the lost response settled as %q", state)
	}
	if err := root.RetireRun(t.Context(), actor, childStore.run); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("retirement accepted a run with an unresolved effect: %v", err)
	}
	if _, _, err := root.submitEffect(t.Context(), actor, effect); !errors.Is(err, provider.ErrAdmissionStopped) || len(rootStore.records) != 0 {
		t.Fatalf("parent reserved the target before the child resolved its effect: %v", err)
	}
	if _, err := child.ResolveIndeterminateOperation(t.Context(), actor, ResolutionRequest{OperationID: id,
		IdempotencyKey: "resolve-uncertain-effect", Disposition: AcceptCurrentSnapshot}); err != nil {
		t.Fatal(err)
	}
	if err := root.RetireRun(t.Context(), actor, childStore.run); err != nil || !root.directory.permits(root) {
		t.Fatalf("retirement did not release a resolved run: %v", err)
	}
}
