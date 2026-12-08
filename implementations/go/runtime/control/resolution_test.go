package control

import (
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeStopsNewEffectsWithoutHidingRetainedReceipts(t *testing.T) {
	owner, store, plan := plannerRuntime(t)
	registered, err := owner.RegisterPlannerProducedPlan(t.Context(), plan)
	if err != nil {
		t.Fatal(err)
	}
	command, err := PlanCommand(registered, Provisioning, false)
	if err != nil {
		t.Fatal(err)
	}
	actor := startupIdentity("operator")
	request := Request{Command: command, IdempotencyKey: "create-once"}
	accepted, err := owner.Submit(t.Context(), actor, request)
	if err != nil {
		t.Fatal(err)
	}
	unauthorized := admissionBoundaryIdentity{startupIdentity: "reader", scopes: []string{"role:reader"}}
	if stopErr := owner.StopAdmission(t.Context(), unauthorized); stopErr == nil || store.stopped {
		t.Fatalf("reader changed the run's admission state: %v", stopErr)
	}
	if stopErr := owner.StopAdmission(t.Context(), actor); stopErr != nil || !store.stopped {
		t.Fatalf("stop was not retained: %v", stopErr)
	}
	replayed, err := owner.Submit(t.Context(), actor, request)
	if err != nil || !sameWire(replayed, accepted) {
		t.Fatalf("a stop hid a retained receipt: %v", err)
	}
	request.IdempotencyKey = "new-effect"
	if _, submitErr := owner.Submit(t.Context(), actor, request); !errors.Is(submitErr, provider.ErrAdmissionStopped) || len(store.records) != 1 {
		t.Fatalf("a fresh effect was admitted after the stop: %v", submitErr)
	}
	events, err := owner.Audit(t.Context(), actor)
	if err != nil || len(events) == 0 {
		t.Fatalf("admission stop was lost from the audit: %v", err)
	}
	stop := events[len(events)-1]
	if stop.Action != "stop_effect_admission" || stop.Identity != actor.ActorRef() || stop.Target != owner.targetRef() || !stop.Allowed {
		t.Fatalf("unbound admission stop audit record: %+v", stop)
	}
}

func TestRuntimeResolutionRequiresTheOriginalParticipantScope(t *testing.T) {
	owner, store := emptyOwner(t)
	before := store.snapshot
	actor := policyTestIdentity{startupIdentity("operator"), "participant.alice", "controller:teacher"}
	claim, err := owner.bindClaim(actor, provisioningDomain, "participant-effect",
		requestCommitment{valueFree: digest.SHA256([]byte("participant fixture effect"))})
	if err != nil {
		t.Fatal(err)
	}
	running, err := owner.newClaim(claim, stateRunning)
	if err != nil {
		t.Fatal(err)
	}
	parent, _, err := owner.terminalRecord(running, settlement{state: stateIndeterminate})
	if err != nil {
		t.Fatal(err)
	}
	id, _ := parent.Receipt().OperationId.Value()
	store.records[id] = parent
	request := ResolutionRequest{OperationID: id, Disposition: AcceptCurrentSnapshot, IdempotencyKey: "resolve-participant-effect"}
	if _, refusal := owner.ResolveIndeterminateOperation(t.Context(), actor.startupIdentity, request); refusal == nil {
		t.Fatal("an operator resolved participant work without the original control scope")
	} else if category, _ := fault.CategoryOf(refusal); category != fault.Authorization {
		t.Fatalf("the unscoped resolution was refused for a different reason: %v", refusal)
	}
	if len(store.records) != 1 || len(store.events) != 0 || !sameWire(store.snapshot, before) {
		t.Fatal("refusing the unscoped resolution changed the ledger")
	}
	receipt, err := owner.ResolveIndeterminateOperation(t.Context(), actor, request)
	if err != nil {
		t.Fatal(err)
	}
	resolutionID, _ := receipt.OperationId.Value()
	retained := store.records[resolutionID]
	if retained == nil || !retainedResolution(parent, store.records) || !sameWire(store.snapshot, before) {
		t.Fatal("the scoped resolution did not establish its exact parent")
	}
}
