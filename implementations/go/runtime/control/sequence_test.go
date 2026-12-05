package control

import (
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func (s *startupStore) Identity() provider.LedgerIdentity {
	return provider.LedgerIdentity{Kind: "local-ledger", Coordinates: []any{"fixture:" + s.target + "/" + s.run}}
}

type sequenceWorker string

func (i sequenceWorker) ActorRef() string { return string(i) }
func (sequenceWorker) ScopeRef() string   { return "role:backend" }
func (sequenceWorker) TargetRef() string  { return "target:stub" }

func TestRuntimeSequenceBindsWorkerAndAdvancesOnePhase(t *testing.T) {
	owner, store, plan := plannerRuntime(t)
	actor := startupIdentity("operator")
	request := SequenceOptions{Kind: "run", ScopeID: owner.scope, ExecutionID: "once", WorkerID: "worker:one",
		StateQueue: "state", Plan: plan}
	reference, err := owner.BindSequence(t.Context(), actor, request)
	if err != nil {
		t.Fatal(err)
	}
	worker := sequenceWorker(request.WorkerID)
	tampered := reference
	tampered.StateQueue = "changed"
	for _, test := range []struct {
		identity Identity
		changed  bool
	}{{actor, false}, {sequenceWorker("worker:other"), false}, {worker, true}} {
		value := reference
		if test.changed {
			value = tampered
		}
		_, advanceErr := owner.AdvanceSequence(t.Context(), test.identity, value)
		if category, _ := fault.CategoryOf(advanceErr); category != fault.Authorization || len(store.records) != 0 {
			t.Fatalf("invalid sequence reached execution: %v", advanceErr)
		}
	}
	for phase := range 6 {
		state, advanceErr := owner.AdvanceSequence(t.Context(), worker, reference)
		if advanceErr != nil || state != "progress" || len(store.records) != 1 {
			t.Fatalf("phase %d: state %q, records %d, error %v", phase, state, len(store.records), advanceErr)
		}
	}
	state, err := owner.AdvanceSequence(t.Context(), worker, reference)
	if err != nil || state != "succeeded" || len(store.records) != 1 {
		t.Fatalf("terminal sequence: %q, %v", state, err)
	}
	request.WorkerID = "worker:other"
	if _, err := owner.BindSequence(t.Context(), actor, request); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("sequence reused its identity for a different worker: %v", err)
	}
}

func TestRuntimeSequenceRecoveryRequiresItsRetainedBinding(t *testing.T) {
	owner, store, plan := plannerRuntime(t)
	actor, worker := startupIdentity("operator"), sequenceWorker("worker:recovery")
	request := SequenceOptions{Kind: runProgramKind, ScopeID: owner.scope, ExecutionID: "restart-sequence",
		WorkerID: worker.ActorRef(), StateQueue: "runtime-state", Plan: plan}
	reference, err := owner.BindSequence(t.Context(), actor, request)
	if err != nil {
		t.Fatal(err)
	}
	if state, advanceErr := owner.AdvanceSequence(t.Context(), worker, reference); advanceErr != nil || state != stateProgress {
		t.Fatalf("initial sequence step did not commit: %q, %v", state, advanceErr)
	}
	if closeErr := owner.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	reopened, err := newRuntimeOwner(t.Context(), owner.target, Options{
		Profile: profile.P1, Store: store, Lease: &ownerLease{}, Authority: startupAuthority{}, Clock: testStartupClock,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := reopened.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	reopened.workerID = worker.ActorRef()
	verifyReopenedWorkerSequence(t, reopened, store, request, actor, worker, reference)
}

func verifyReopenedWorkerSequence(t *testing.T, owner *runtimeOwner, store *startupStore, request SequenceOptions,
	actor, worker Identity, reference execution.RuntimeSequenceReference) {
	t.Helper()
	authority, err := owner.WorkerAuthority(t.Context(), worker)
	if err != nil {
		t.Fatal(err)
	}
	if _, advanceErr := authority.AdvanceRuntime(t.Context(), reference); advanceErr == nil {
		t.Fatal("worker advanced without a local plan binding")
	}
	changed := request
	changed.StateQueue = "different-state-queue"
	if _, bindErr := owner.BindSequence(t.Context(), actor, changed); !errors.Is(bindErr, provider.ErrConflict) {
		t.Fatalf("changed queue replaced the retained sequence: %v", bindErr)
	}
	rebound, err := owner.BindSequence(t.Context(), actor, request)
	if err != nil || rebound != reference {
		t.Fatalf("reopen changed the engine reference: %v", err)
	}
	revision := store.snapshot.Revision
	if state, advanceErr := authority.AdvanceRuntime(t.Context(), rebound); advanceErr != nil || state != stateProgress ||
		len(store.records) != 1 || store.snapshot.Revision != revision {
		t.Fatalf("worker repeated committed provisioning at revision %d: %q, %v", store.snapshot.Revision, state, advanceErr)
	}
}
