package control

import (
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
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
