package control

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeCloseRetainsOwnershipUntilTheInFlightEffectSettles(t *testing.T) {
	owner, _ := emptyOwner(t)
	started, release := make(chan struct{}), make(chan struct{})
	finishEffect := sync.OnceFunc(func() { close(release) })
	defer finishEffect()
	done := make(chan error, 1)
	effect := effectRequest{kind: provisioningDomain, key: "close-while-active",
		commitment: requestCommitment{valueFree: digest.SHA256([]byte("retained active effect"))},
		apply: func(ctx context.Context, before binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			close(started)
			select {
			case <-release:
				return runtimecontract.ApplyResult{Success: true, Snapshot: before}, nil
			case <-ctx.Done():
				return runtimecontract.ApplyResult{}, ctx.Err()
			}
		}}
	actor := startupIdentity("operator")
	go func() {
		_, _, err := owner.submitEffect(t.Context(), actor, effect)
		done <- err
	}()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("effect did not enter the backend: %v", err)
	}
	if err := owner.Close(); err == nil || owner.target.owner.Load() != owner {
		t.Fatalf("in-flight operation lost ownership: %v", err)
	}
	finishEffect()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := owner.Close(); err != nil || owner.target.owner.Load() != nil {
		t.Fatalf("settled operation held target ownership: %v", err)
	}
}

type closedOwnerAdapter struct {
	execution.Adapter

	calls int
}

func (a *closedOwnerAdapter) Call(context.Context, execution.Request, func(context.Context) (any, error)) (any, error) {
	a.calls++
	return nil, errors.New("closed runtime attempted an extension or store call")
}

type closedOwnerLedger struct {
	provider.AtomicStore

	reads int
}

func (s *closedOwnerLedger) LoadSnapshotState(ctx context.Context) (provider.SnapshotState, error) {
	s.reads++
	return s.AtomicStore.LoadSnapshotState(ctx)
}

func (s *closedOwnerLedger) LoadRecords(ctx context.Context) (map[string]provider.OperationRecord, error) {
	s.reads++
	return s.AtomicStore.LoadRecords(ctx)
}

func (s *closedOwnerLedger) ReadAudit(ctx context.Context) ([]provider.AuditEvent, error) {
	s.reads++
	return s.AtomicStore.ReadAudit(ctx)
}

func TestRuntimeClosedOwnerRefusesEveryProtocolEntryBeforeCallbacks(t *testing.T) {
	owner, store := emptyOwner(t)
	command := participantInitializationForTest(t, owner)
	if err := owner.Close(); err != nil {
		t.Fatal(err)
	}
	adapter := &closedOwnerAdapter{Adapter: owner.adapter}
	ledger := &closedOwnerLedger{AtomicStore: owner.store}
	authority := &admissionBoundaryAuthority{}
	owner.adapter, owner.store, owner.authority = adapter, ledger, authority
	before := store.snapshot
	arguments := map[reflect.Type]reflect.Value{
		reflect.TypeFor[context.Context]():       reflect.ValueOf(t.Context()),
		reflect.TypeFor[Identity]():              reflect.ValueOf(startupIdentity("operator")),
		reflect.TypeFor[string]():                reflect.ValueOf("fixture-reference"),
		reflect.TypeFor[Request]():               reflect.ValueOf(Request{Command: command}),
		reflect.TypeFor[ParticipantTransition](): reflect.ValueOf(ParticipantTransition{ParticipantAddress: transitionTestParticipant, Command: command}),
	}
	value := reflect.ValueOf(owner)
	for method := range reflect.TypeFor[ControlPlane]().Methods() {
		if method.Name == "Close" {
			continue
		}
		t.Run(method.Name, func(t *testing.T) {
			checkClosedRuntimeCall(t, value.MethodByName(method.Name), arguments)
		})
	}
	if adapter.calls != 0 || ledger.reads != 0 || authority.calls != 0 ||
		!sameWire(store.snapshot, before) || len(store.records) != 0 || len(store.events) != 0 {
		t.Fatal("an entry reached collaborators or changed the ledger after close")
	}
}

func checkClosedRuntimeCall(t *testing.T, method reflect.Value, arguments map[reflect.Type]reflect.Value) {
	t.Helper()
	signature := method.Type()
	inputs := make([]reflect.Value, signature.NumIn())
	for i := range inputs {
		argument, ok := arguments[signature.In(i)]
		if !ok {
			argument = reflect.Zero(signature.In(i))
		}
		inputs[i] = argument
	}
	results := method.Call(inputs)
	if len(results) == 0 || results[len(results)-1].Type() != reflect.TypeFor[error]() || results[len(results)-1].IsNil() {
		t.Fatal("closed owner did not refuse the call")
	}
	for _, value := range results[:len(results)-1] {
		if !value.IsZero() {
			t.Fatal("closed owner published a result")
		}
	}
}

type deferredDrainFixture struct {
	execution.Adapter

	drainCalls int
}

func (fixture *deferredDrainFixture) Drain(ctx context.Context, budget time.Duration) (bool, error) {
	fixture.drainCalls++
	if fixture.drainCalls == 1 {
		return false, nil
	}
	return fixture.Adapter.Drain(ctx, budget)
}

func TestRuntimeCloseKeepsAdmissionStoppedUntilACompleteDrain(t *testing.T) {
	owner, _ := emptyOwner(t)
	adapter := &deferredDrainFixture{Adapter: owner.adapter}
	owner.adapter = adapter
	if err := owner.Close(); err == nil || owner.target.owner.Load() != owner {
		t.Fatalf("incomplete drain released the target: %v", err)
	}
	if _, err := owner.Snapshot(t.Context(), startupIdentity("operator")); err == nil {
		t.Fatal("runtime accepted a read during an incomplete drain")
	} else if category, _ := fault.CategoryOf(err); category != fault.Operational {
		t.Fatalf("draining runtime returned %v", err)
	}
	if err := owner.Close(); err != nil || owner.target.owner.Load() != nil || adapter.drainCalls != 2 {
		t.Fatalf("second drain did not release ownership: %v", err)
	}
}

type blockedStoreClose struct {
	provider.AtomicStore

	release <-chan struct{}
	calls   atomic.Int32
}

func (store *blockedStoreClose) Close() error {
	store.calls.Add(1)
	<-store.release
	return store.AtomicStore.Close()
}

func TestRuntimeCloseRetainsOnePhysicalCallAfterTimeout(t *testing.T) {
	owner, store := emptyOwner(t)
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	component := &blockedStoreClose{AtomicStore: store, release: release}
	owner.store = component
	owner.supervision.Drain = 100 * time.Millisecond
	for range 2 {
		if err := closeWhileStoreIsBlocked(t, owner); err == nil || err.Error() != "operational: runtime-close-budget-exhausted" {
			t.Fatalf("blocked store close did not respect its budget: %v", err)
		}
		if owner.target.owner.Load() != owner || owner.lease.Closed() || component.calls.Load() != 1 {
			t.Fatal("a timed-out close released ownership or started another store close")
		}
	}
	unblock()
	owner.supervision.Drain = 2 * time.Second
	if err := owner.Close(); err != nil || owner.target.owner.Load() != nil || !owner.lease.Closed() || component.calls.Load() != 1 {
		t.Fatalf("the settled close did not release ownership exactly once: %v", err)
	}
}

func closeWhileStoreIsBlocked(t *testing.T, owner *runtimeOwner) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- owner.Close() }()
	timeout, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	select {
	case err := <-done:
		return err
	case <-timeout.Done():
		t.Fatal("close waited for the blocked store")
		return timeout.Err()
	}
}

type blockedShutdownLedger struct {
	provider.AtomicStore

	release <-chan struct{}
	reads   atomic.Int32
	closes  atomic.Int32
}

func (store *blockedShutdownLedger) LoadRecords(ctx context.Context) (map[string]provider.OperationRecord, error) {
	store.reads.Add(1)
	<-store.release
	return store.AtomicStore.LoadRecords(ctx)
}

func (store *blockedShutdownLedger) Close() error {
	store.closes.Add(1)
	return store.AtomicStore.Close()
}

func TestRuntimeCloseWaitsForOutstandingLedgerInspection(t *testing.T) {
	owner, store := emptyOwner(t)
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	component := &blockedShutdownLedger{AtomicStore: store, release: release}
	owner.store = component
	owner.supervision.Drain = 100 * time.Millisecond
	for range 2 {
		if err := closeWhileStoreIsBlocked(t, owner); err == nil || component.reads.Load() != 1 ||
			component.closes.Load() != 0 || owner.target.owner.Load() != owner || owner.lease.Closed() {
			t.Fatalf("close continued while its ledger inspection was pending: %v", err)
		}
	}
	unblock()
	owner.supervision.Drain = 2 * time.Second
	if err := owner.Close(); err != nil || component.closes.Load() != 1 || owner.target.owner.Load() != nil {
		t.Fatalf("completed ledger inspection did not release ownership: %v", err)
	}
}

type retryCloseAdapter struct {
	execution.Adapter

	calls int
}

func (adapter *retryCloseAdapter) Close() error {
	adapter.calls++
	if adapter.calls == 1 {
		return errors.New("fixture adapter close failed")
	}
	return adapter.Adapter.Close()
}

func TestRuntimeCloseSkipsPreviouslyClosedResourcesAfterFailure(t *testing.T) {
	owner, store := emptyOwner(t)
	release := make(chan struct{})
	close(release)
	component := &blockedStoreClose{AtomicStore: store, release: release}
	adapter := &retryCloseAdapter{Adapter: owner.adapter}
	owner.store, owner.adapter = component, adapter
	if err := owner.Close(); err == nil || err.Error() != "operational: runtime-adapter-close" || owner.lease.Closed() {
		t.Fatalf("adapter close failure released the lease: %v", err)
	}
	if err := owner.Close(); err != nil || adapter.calls != 2 || component.calls.Load() != 1 || !owner.lease.Closed() {
		t.Fatalf("retry repeated a completed store close: %v", err)
	}
}

func TestRuntimeCloseRetainsUncertainEffectsForTheirOriginalLedger(t *testing.T) {
	owner, store := emptyOwner(t)
	running := pendingStore(t, stateRunning).records[interruptedID]
	record, _, err := owner.terminalRecord(running, settlement{state: stateIndeterminate})
	if err != nil {
		t.Fatal(err)
	}
	store.records[interruptedID] = record
	if closeErr := owner.Close(); closeErr != nil || owner.target.owner.Load() != owner || !owner.lease.Closed() {
		t.Fatalf("close lost the unresolved target claim or held the old lease: %v", closeErr)
	}

	other := pendingStore(t, stateRunning)
	options := Options{Profile: profile.P1, Store: &reopenMountStore{startupStore: other, path: "different-ledger"},
		Lease: &ownerLease{}, Authority: startupAuthority{}, Clock: testStartupClock}
	if next, openErr := newRuntimeOwner(t.Context(), owner.target, options); openErr == nil || next != nil || other.admitCalls != 0 {
		t.Fatalf("a different ledger reopened the unresolved target: %v", openErr)
	}
	options.Store = store
	options.RunScope = "run:other"
	if next, openErr := newRuntimeOwner(t.Context(), owner.target, options); openErr == nil || next != nil {
		t.Fatalf("a different run reopened the unresolved target: %v", openErr)
	}
	options.RunScope = owner.scope
	verifyFailedTargetReopen(t, owner, store, options)
	reopened, err := newRuntimeOwner(t.Context(), owner.target, options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := reopened.Close(); err != nil {
			t.Error(err)
		}
	})
	verifyReopenedReservation(t, reopened)
}

type refusingShutdownLedger struct {
	*startupStore

	calls int
}

func (store *refusingShutdownLedger) AdmitRuntime(context.Context, string, string) error {
	store.calls++
	return errors.New("retained ledger unavailable")
}

func verifyFailedTargetReopen(t *testing.T, owner *runtimeOwner, store *startupStore, options Options) {
	t.Helper()
	refusing := &refusingShutdownLedger{startupStore: store}
	options.Store = refusing
	if next, err := newRuntimeOwner(t.Context(), owner.target, options); err == nil || next != nil ||
		refusing.calls != 1 || owner.target.owner.Load() != owner {
		t.Fatalf("failed same-ledger reopen released the old target claim: %v", err)
	}
}

func verifyReopenedReservation(t *testing.T, owner *runtimeOwner) {
	t.Helper()
	identity := startupIdentity("operator")
	status, err := owner.Operation(t.Context(), identity, interruptedID)
	state, _ := status.State.Value()
	if err != nil || state != stateIndeterminate {
		t.Fatalf("reopened ledger lost its unresolved operation: %q, %v", state, err)
	}
	effect := effectRequest{kind: provisioningDomain, key: "blocked-after-reopen",
		commitment: requestCommitment{valueFree: digest.SHA256([]byte("next fixture effect"))}}
	_, _, claimErr := owner.submitEffect(t.Context(), identity, effect)
	if category, _ := fault.CategoryOf(claimErr); category != fault.Conflict {
		t.Fatalf("reopened ledger did not block a fresh effect: %v", claimErr)
	}
	if _, err := owner.ResolveIndeterminateOperation(t.Context(), identity, ResolutionRequest{
		OperationID: interruptedID, Disposition: AcceptCurrentSnapshot, IdempotencyKey: "resolve-reopened",
	}); err != nil {
		t.Fatal(err)
	}
	if err := owner.Close(); err != nil || owner.target.owner.Load() != nil {
		t.Fatalf("resolved ledger retained a target claim after close: %v", err)
	}
}
