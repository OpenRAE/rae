package control

import (
	"context"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
)

// workerFaultScenario admits one provider effect for a remote worker and
// then runs the worker claim, its refusal and the indeterminate report with
// the faults of the plan.
func workerFaultScenario(t *testing.T, plan *faultPlan, outcome map[string]any) error {
	t.Helper()
	store := pendingStore(t, "running")
	clear(store.records)
	owner, err := newRuntimeOwner(t.Context(), &runtimeTarget{name: "stub"}, Options{
		Profile: profile.P1, Store: store, Lease: &ownerLease{}, Authority: startupAuthority{}, Clock: testStartupClock,
	})
	if err != nil {
		t.Fatal(err)
	}
	// An injected store failure leaves the owner closed to new work with
	// its delivery in flight. The close result is not part of this check.
	t.Cleanup(func() { _ = owner.Close() })
	dispatcher := &workerDispatcher{}
	owner.distributed, owner.workerID = dispatcher, dispatcher.WorkerIdentity()
	owner.evidence, owner.generation = providerExecutionEvidence{}, 1
	backend := &providerExecutionTestBackend{store: store}
	owner.target.components.Operations = backend
	if err = encodeTo(map[string]any{
		"schema_version": "backend-operation-capabilities/v1", "backend_id": owner.target.name,
		"revision": digest.SHA256([]byte("worker-capabilities")), "supported_operation_kinds": []string{"provisioning"},
		"guarantees": []string{"effect-observation", "cessation-evidence"},
	}, &backend.caps); err != nil {
		t.Fatal(err)
	}
	receipt, err := owner.submitProviderEffect(t.Context(), startupIdentity("operator"), workerEffectFixture())
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	original, authority := owner.store, owner.authority
	injectFaults(owner, plan)
	t.Cleanup(func() {
		owner.store, owner.authority = original, authority
		if value, ok := owner.deliveries.Load(id); ok {
			if pending, held := value.(providerDelivery); held {
				_ = owner.expireProviderDelivery(context.Background(), pending)
			}
		}
	})
	worker, err := owner.WorkerAuthority(t.Context(), sequenceWorker(dispatcher.WorkerIdentity()))
	if err != nil {
		return err
	}
	ref := dispatcher.admitted.Reference
	request, err := worker.Request(t.Context(), ref)
	if err != nil {
		return err
	}
	willing, err := backend.CheckOperation(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = worker.Claim(t.Context(), ref, backend.caps, willing); err != nil {
		return err
	}
	response, err := makeProviderResponse(request, 3, outcome)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = worker.Publish(t.Context(), ref, response); err != nil {
		return err
	}
	_, err = worker.Indeterminate(t.Context(), ref)
	return err
}

func TestWorkerAuthorityKeepsTheRuntimeBoundaryAtEachStoreAndAuthorityFailure(t *testing.T) {
	refusal := map[string]any{"kind": "acknowledgement", "disposition": "refused", "reason": "unavailable"}
	sweepFaults(t, func(t *testing.T, plan *faultPlan) error {
		t.Helper()
		return workerFaultScenario(t, plan, refusal)
	})
}
