package control

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type supervisedBackend struct {
	backend.OperationProvider

	cancel    func(binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error)
	reconcile func(binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error)
}

func (b supervisedBackend) CancelOperation(_ context.Context, control binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	return b.cancel(control)
}

func (b supervisedBackend) ReconcileOperation(_ context.Context, control binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	return b.reconcile(control)
}

func bindTestInvocation(t *testing.T, store *startupStore) {
	t.Helper()
	raw, err := os.ReadFile("../../../../contracts/fixtures/control-plane/backend-operation-request-v1/valid/accepted.json")
	if err != nil {
		t.Fatal(err)
	}
	var carrier binding.BackendOperationRequestV1
	if decodeErr := json.Unmarshal(raw, &carrier); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	digest, err := supervisionRequestDigest(carrier)
	if err != nil || digest != "sha256:3182586fa3572b311637fe36d00e2bfb0ba5e1ba680dcd05aed5784bd8c79d5b" {
		t.Fatalf("reference request digest = %q, %v", digest, err)
	}
	original := pendingStore(t, "running").records[interruptedID]
	bound, _ := carrier.Binding.Value()
	authority, _ := original.Receipt().Context.Value()
	if updateErr := setField(&bound.Context, authority); updateErr != nil {
		t.Fatal(updateErr)
	}
	if updateErr := setField(&bound.OperationId, interruptedID); updateErr != nil {
		t.Fatal(updateErr)
	}
	if updateErr := setField(&carrier.Binding, bound); updateErr != nil {
		t.Fatal(updateErr)
	}
	data := provider.OperationData(original)
	data.Invocation = &provider.InvocationState{Request: carrier, Consumed: true, Reserved: true}
	record, err := provider.NewOperationRecord(data)
	if err != nil {
		t.Fatal(err)
	}
	store.records[interruptedID] = record
}

func TestRuntimeSupervisionRetainsOneUseControl(t *testing.T) {
	for _, hasDisposition := range []bool{true, false} {
		name := "known"
		if !hasDisposition {
			name = "lost"
		}
		t.Run(name, func(t *testing.T) {
			checkSupervisionOneUse(t, hasDisposition)
		})
	}
}

func TestRuntimeCancellationLeavesUnverifiedResponsesPending(t *testing.T) {
	for _, row := range []struct {
		name, kind, control string
	}{
		{"response for another control", "control", "foreign-control"},
		{"reconciliation returned for cancellation", "reconciliation", "cancel-pending"},
		{"outcome returned for cancellation", "outcome", ""},
		{"response with a foreign control digest", "control", "cancel-pending"},
	} {
		t.Run(row.name, func(t *testing.T) {
			owner, store := emptyOwner(t)
			bindTestInvocation(t, store)
			calls := 0
			owner.target.components.Operations = supervisedBackend{cancel: func(binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
				calls++
				inv := provider.OperationData(store.records[interruptedID]).Invocation
				return makeProviderResponse(inv.Request, 1, map[string]any{
					keyKind: row.kind, "control_id": row.control, "control_digest": digest.SHA256([]byte("foreign control")), "disposition": "accepted",
				})
			}}
			actor := startupIdentity("supervisor")
			const controlID = "cancel-pending"
			request := SupervisionRequest{OperationID: interruptedID, ControlID: controlID, Action: Cancel}
			for range 2 {
				if _, err := owner.SuperviseOperation(t.Context(), actor, request); err != nil {
					t.Fatal(err)
				}
			}
			result, err := owner.ControlResponse(t.Context(), actor, interruptedID, controlID)
			inv := provider.OperationData(store.records[interruptedID]).Invocation
			if err != nil || result != nil || calls != 1 || len(inv.Responses) != 0 ||
				!slices.Equal(inv.Delivered, []string{controlID}) || store.snapshot.Revision != 12 {
				t.Fatalf("unverified response altered cancellation state: %d calls, %v, %v", calls, result, err)
			}
		})
	}
}

func checkSupervisionOneUse(t *testing.T, hasDisposition bool) {
	t.Helper()
	owner, store := emptyOwner(t)
	bindTestInvocation(t, store)
	store.acknowledge = false
	calls := 0
	owner.target.components.Operations = supervisedBackend{cancel: func(control binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
		calls++
		return supervisedCancellationResponse(store, control, hasDisposition)
	}}
	actor := startupIdentity("supervisor")
	request := SupervisionRequest{OperationID: interruptedID, ControlID: "once", Action: Cancel}
	control, err := owner.SuperviseOperation(t.Context(), actor, request)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := owner.SuperviseOperation(t.Context(), actor, request)
	if err != nil || calls != 1 || !sameWire(control, replayed) {
		t.Fatalf("control replay = %d deliveries, %v", calls, err)
	}
	response, err := owner.ControlResponse(t.Context(), actor, interruptedID, request.ControlID)
	if err != nil || (response != nil) != hasDisposition {
		t.Fatalf("control disposition = %v, %v", response, err)
	}
	if _, err := owner.SuperviseOperation(t.Context(), startupIdentity("other"), request); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("foreign retry = %v", err)
	}
	request.Action = Reconcile
	if _, err := owner.SuperviseOperation(t.Context(), actor, request); !errors.Is(err, provider.ErrConflict) || calls != 1 {
		t.Fatalf("changed action = %v", err)
	}
	if store.snapshot.Revision != 12 || store.events[0].Identity != actor.ActorRef() {
		t.Fatal("supervision changed the snapshot or lost audit attribution")
	}
}

func supervisedCancellationResponse(store *startupStore, control binding.BackendOperationControlV1, hasDisposition bool) (binding.BackendOperationResponseV1, error) {
	bound, _ := control.Binding.Value()
	operation, _ := bound.OperationId.Value()
	current := provider.OperationData(store.records[operation]).Invocation
	id, _ := control.ControlId.Value()
	if !slices.Contains(current.Delivered, id) || len(current.Controls) != 1 {
		return binding.BackendOperationResponseV1{}, errors.New("control dispatched before consumption")
	}
	if !hasDisposition {
		return binding.BackendOperationResponseV1{}, errors.New("no backend disposition")
	}
	controlDigest, err := commitmentOf(control)
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	requestDigest, _ := control.RequestDigest.Value()
	var response binding.BackendOperationResponseV1
	err = encodeTo(map[string]any{
		"schema_version": "backend-operation-response/v1", "binding": bound,
		"request_digest": requestDigest, "sequence": len(current.Responses) + 1,
		"message": map[string]any{"kind": "control", "control_id": id, "control_digest": controlDigest, "disposition": "accepted"},
	}, &response)
	return response, err
}

func TestRuntimeReconciliationRetainsEvidenceWithoutReleasingTheEffect(t *testing.T) {
	owner, store := emptyOwner(t)
	bindTestInvocation(t, store)
	record := store.records[interruptedID]
	unknown := effectRefusal(stateIndeterminate, "test-unknown-effect", "The fixture lost its operation result.")
	if _, err := owner.commit(t.Context(), store.snapshot, record, unknown); err != nil {
		t.Fatal(err)
	}
	calls := 0
	owner.target.components.Operations = supervisedBackend{reconcile: func(control binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
		calls++
		return supervisedReconciliationResponse(store, control)
	}}
	actor := startupIdentity("supervisor")
	request := SupervisionRequest{OperationID: interruptedID, ControlID: "recover-known-effect", Action: Reconcile}
	for range 2 {
		if _, err := owner.SuperviseOperation(t.Context(), actor, request); err != nil {
			t.Fatal(err)
		}
	}
	response, err := owner.ControlResponse(t.Context(), actor, interruptedID, request.ControlID)
	current := provider.OperationData(store.records[interruptedID])
	state, _ := current.Status.State.Value()
	if err != nil || response == nil || calls != 1 || state != stateIndeterminate || !current.Invocation.Reserved || store.snapshot.Revision != 12 {
		t.Fatalf("reconciliation yielded %d deliveries at revision %d with state %q: %v", calls, store.snapshot.Revision, state, err)
	}
	message, valid := supervisionResponseMessage(*response)
	if !valid || message.Kind != reconciliationAction || message.ControlID != request.ControlID {
		t.Fatal("readback did not return the retained reconciliation evidence")
	}
}

func supervisedReconciliationResponse(store *startupStore, control binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	current := provider.OperationData(store.records[interruptedID]).Invocation
	id, _ := control.ControlId.Value()
	if !slices.Contains(current.Delivered, id) {
		return binding.BackendOperationResponseV1{}, errors.New("reconciliation started before consuming the control")
	}
	controlDigest, err := commitmentOf(control)
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	return makeProviderResponse(current.Request, len(current.Responses)+1, map[string]any{
		"kind": "reconciliation", "control_id": id, "control_digest": controlDigest,
		"effects": map[string]any{"effect": "absent", "cessation_established": true, "residual_scope": []string{},
			"evidence_refs": []map[string]string{{"contract_id": "runtime-snapshot-v1",
				"artifact_id": "effect-absence", "digest": digest.SHA256([]byte("observed absence"))}}},
	})
}

func TestRuntimeSupervisionRejectsExpiredAndForeignCarriers(t *testing.T) {
	owner, store := emptyOwner(t)
	bindTestInvocation(t, store)
	invocation := provider.OperationData(store.records[interruptedID]).Invocation
	actor := startupIdentity("operator")
	for _, problem := range []string{"expired", "actor", "binding"} {
		t.Run(problem, func(t *testing.T) {
			checkInvalidSupervisionCarrier(t, owner, store, actor, invocation.Request, problem)
		})
	}
}

func checkInvalidSupervisionCarrier(t *testing.T, owner *runtimeOwner, store *startupStore, actor Identity, request binding.BackendOperationRequestV1, problem string) {
	t.Helper()
	control, err := owner.newSupervisionControl(actor, supervisionProposal{id: "external", action: Observe}, request)
	if err != nil {
		t.Fatal(err)
	}
	switch problem {
	case "expired":
		budget, _ := control.Budget.Value()
		if err = setField(&budget.StartedAt, referenceTimestamp(testStartupClock().Add(-time.Minute))); err == nil {
			err = setField(&control.Budget, budget)
		}
	case "actor":
		err = setField(&control.ActorId, "other")
	case "binding":
		err = setField(&control.RequestDigest, "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, err := owner.SubmitOperationControl(t.Context(), actor, control); err == nil || len(store.events) != 0 {
		t.Fatalf("invalid control updated the ledger: %v", err)
	}
}
