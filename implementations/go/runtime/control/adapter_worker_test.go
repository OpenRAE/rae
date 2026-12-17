package control

import (
	"testing"
)

func TestAdapterWorkerReferenceKeepsRetainedInvocationAuthority(t *testing.T) {
	owner, ledger := emptyOwner(t)
	dispatcher := &workerDispatcher{}
	owner.distributed, owner.workerID = dispatcher, dispatcher.WorkerIdentity()
	owner.evidence, owner.generation = providerExecutionEvidence{}, 1
	installProviderResultBackend(t, owner, ledger, false)
	receipt, err := owner.submitProviderEffect(t.Context(), startupIdentity("operator"), workerEffectFixture())
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	cleanupWorkerDelivery(t, owner, id)
	reference, err := WorkerReference(t.Context(), owner, sequenceWorker(dispatcher.WorkerIdentity()), id)
	if err != nil || reference != dispatcher.admitted.Reference {
		t.Fatalf("reference differs from retained delivery: %v", err)
	}
	for _, actor := range []Identity{startupIdentity("operator"), sequenceWorker("worker:foreign")} {
		if _, err := WorkerReference(t.Context(), owner, actor, id); err == nil {
			t.Fatal("unbound actor retrieved worker reference")
		}
	}
	originalScope := owner.scope
	owner.scope = "run:foreign"
	defer func() { owner.scope = originalScope }()
	if _, err := WorkerReference(t.Context(), owner, sequenceWorker(dispatcher.WorkerIdentity()), id); err == nil {
		t.Fatal("worker reference crossed run scope")
	}
}

func TestAdapterAdmissionAuditUsesOwnerTargetAndClock(t *testing.T) {
	owner, ledger := emptyOwner(t)
	err := RecordAdmissionAudit(t.Context(), owner, AdmissionAudit{Action: "http-request-validation-failed", Identity: "anonymous", Reason: "request-validation-failed"})
	if err != nil || len(ledger.events) != 1 {
		t.Fatalf("audit was not retained: %v", err)
	}
	event := ledger.events[0]
	if event.Target != owner.targetRef() || event.Timestamp == "" || event.Allowed || event.Reason != "request-validation-failed" {
		t.Fatalf("incorrect audit: %+v", event)
	}
	if err := RecordAdmissionAudit(t.Context(), owner, AdmissionAudit{Action: "bad\naction", Identity: "anonymous"}); err == nil {
		t.Fatal("unsafe audit was admitted")
	}
}

func TestAdapterWorkerObservationPreservesSuppliedControlAuthority(t *testing.T) {
	owner, ledger := emptyOwner(t)
	dispatcher := &workerDispatcher{}
	owner.distributed, owner.workerID = dispatcher, dispatcher.WorkerIdentity()
	owner.evidence, owner.generation = providerExecutionEvidence{}, 1
	component := installProviderResultBackend(t, owner, ledger, false)
	receipt, err := owner.submitProviderEffect(t.Context(), startupIdentity("operator"), workerEffectFixture())
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	cleanupWorkerDelivery(t, owner, id)
	identity := sequenceWorker(dispatcher.WorkerIdentity())
	worker, err := owner.WorkerAuthority(t.Context(), identity)
	if err != nil {
		t.Fatal(err)
	}
	request, err := worker.Request(t.Context(), dispatcher.admitted.Reference)
	if err != nil {
		t.Fatal(err)
	}
	willing, err := component.CheckOperation(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = worker.Claim(t.Context(), dispatcher.admitted.Reference, component.caps, willing); err != nil {
		t.Fatal(err)
	}
	command, err := owner.newSupervisionControl(identity, supervisionProposal{id: "supplied-observation", action: Observe}, request)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := RecordWorkerObservation(t.Context(), owner, identity, command)
	if err != nil || !sameWire(grant.Control, command) || grant.RemainingBudget <= 0 {
		t.Fatalf("supplied observation was changed or refused: %v", err)
	}
	if _, err := RecordWorkerObservation(t.Context(), owner, identity, command); err == nil {
		t.Fatal("observation replay obtained a second grant")
	}
	if _, err := RecordWorkerObservation(t.Context(), owner, startupIdentity("operator"), command); err == nil {
		t.Fatal("unbound actor acquired observation authority")
	}
}
