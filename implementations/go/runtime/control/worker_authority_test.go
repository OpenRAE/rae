package control

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type workerDispatcher struct {
	execution.Dispatcher

	admitted               execution.DeliveryBinding
	controls, requests     int
	foreign, wrongWorkflow bool
}

func (*workerDispatcher) WorkerIdentity() string { return "worker:remote" }

func (d *workerDispatcher) Binding(request binding.BackendOperationRequestV1) (execution.DeliveryBinding, error) {
	bound, _ := request.Binding.Value()
	id, _ := bound.OperationId.Value()
	invocation, _ := bound.InvocationId.Value()
	deployment, _ := bound.DeploymentId.Value()
	worker, _ := bound.WorkerId.Value()
	owner, _ := bound.OwnerGeneration.Value()
	generation, _ := bound.ExecutionGeneration.Value()
	ownerGeneration, _ := owner.Int64()
	executionGeneration, _ := generation.Int64()
	budget, _ := request.Budget.Value()
	remaining, _ := budget.RemainingMs.Value()
	milliseconds, _ := remaining.Int64()
	requestDigest, err := supervisionRequestDigest(request)
	if err != nil {
		return execution.DeliveryBinding{}, err
	}
	d.admitted = execution.DeliveryBinding{Namespace: "test", WorkflowQueue: "jobs", WorkflowID: "workflow:fixture",
		Reference: execution.EngineReference{
			SchemaVersion: "raes-engine-operation/v1", OperationID: id, InvocationID: invocation,
			DeploymentID: deployment, WorkerID: worker, OwnerGeneration: ownerGeneration, ExecutionGeneration: executionGeneration,
			RequestDigest: requestDigest, EffectQueue: "effects", ControlQueue: "controls",
			ExecutionBudget: time.Duration(milliseconds) * time.Millisecond, ControlBudget: time.Second,
		}}
	if d.foreign {
		d.admitted.Reference.OwnerGeneration++
	}
	return d.admitted, nil
}

func (d *workerDispatcher) Submit(context.Context, binding.BackendOperationRequestV1) (string, error) {
	d.requests++
	if d.wrongWorkflow {
		return "workflow:unrelated", nil
	}
	return d.admitted.WorkflowID, nil
}

func (d *workerDispatcher) DeliverControl(context.Context, binding.BackendOperationRequestV1, binding.BackendOperationControlV1) error {
	d.controls++
	return nil
}

func (*workerDispatcher) Close() error { return nil }

func TestRuntimeWorkerGrantsAreConsumedBeforeDelivery(t *testing.T) {
	t.Run("known completion", func(t *testing.T) { testWorkerGrants(t, stateCancelled) })
	t.Run("lost completion", func(t *testing.T) { testWorkerGrants(t, stateIndeterminate) })
	t.Run("refused start", func(t *testing.T) { testWorkerGrants(t, "refused") })
}

func TestRuntimeRefusesForeignWorkerDeliveryBeforeClaim(t *testing.T) {
	owner, store := emptyOwner(t)
	dispatcher := &workerDispatcher{foreign: true}
	owner.distributed, owner.workerID = dispatcher, dispatcher.WorkerIdentity()
	owner.evidence, owner.generation = providerExecutionEvidence{}, 1
	installProviderResultBackend(t, owner, store, false)
	receipt, err := owner.submitProviderEffect(t.Context(), startupIdentity("operator"), workerEffectFixture())
	accepted, present := receipt.Accepted.Value()
	if err != nil || !present || accepted || len(store.records) != 0 || dispatcher.requests != 0 {
		t.Fatalf("runtime claimed or dispatched a foreign worker binding: accepted %t, %v", accepted, err)
	}
}

func TestRuntimeWorkerDeliveryExpiresAClaimWithoutItsAcknowledgement(t *testing.T) {
	owner, store := emptyOwner(t)
	dispatcher := &workerDispatcher{wrongWorkflow: true}
	owner.distributed, owner.workerID = dispatcher, dispatcher.WorkerIdentity()
	owner.evidence, owner.generation = providerExecutionEvidence{}, 1
	installProviderResultBackend(t, owner, store, false)
	receipt, err := owner.submitProviderEffect(t.Context(), startupIdentity("operator"), workerEffectFixture())
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	data := provider.OperationData(store.records[id])
	state, _ := data.Status.State.Value()
	if state != stateCancelled || data.Invocation == nil || data.Invocation.Reserved || data.Invocation.Consumed ||
		dispatcher.requests != 1 || owner.hasPendingDelivery() || store.snapshot.Revision != 12 {
		t.Fatalf("mismatched delivery acknowledgement retained an effect in state %q", state)
	}
}

type workerDeadlineAdapter struct {
	execution.Adapter

	armErr error
	expire func()
}

func (adapter *workerDeadlineAdapter) ArmDeadline(_ string, _ time.Duration, expire, _ func()) error {
	adapter.expire = expire
	return adapter.armErr
}

func TestRuntimeWorkerDeadlineReleasesOnlyTheUnusedGrant(t *testing.T) {
	for _, row := range []struct {
		name       string
		armErr     error
		deliveries int
	}{
		{"cannot arm", errors.New("fixture cannot arm its worker deadline"), 0},
		{"expires after acknowledgement", nil, 1},
	} {
		t.Run(row.name, func(t *testing.T) {
			owner, store := emptyOwner(t)
			adapter := &workerDeadlineAdapter{Adapter: owner.adapter, armErr: row.armErr}
			owner.adapter = adapter
			dispatcher := &workerDispatcher{}
			owner.distributed, owner.workerID = dispatcher, dispatcher.WorkerIdentity()
			owner.evidence, owner.generation = providerExecutionEvidence{}, 1
			component := installProviderResultBackend(t, owner, store, false)
			receipt, err := owner.submitProviderEffect(t.Context(), startupIdentity("operator"), workerEffectFixture())
			if err != nil || adapter.expire == nil {
				t.Fatalf("worker deadline was never evaluated: %v", err)
			}
			adapter.expire()
			events := len(store.events)
			adapter.expire()
			id, _ := receipt.OperationId.Value()
			data := provider.OperationData(store.records[id])
			state, _ := data.Status.State.Value()
			if state != stateCancelled || data.Invocation == nil || data.Invocation.Consumed || data.Invocation.Reserved ||
				dispatcher.requests != row.deliveries || component.starts != 0 || owner.hasPendingDelivery() ||
				store.snapshot.Revision != 12 || len(store.events) != events {
				t.Fatalf("deadline changed the effect or replayed settlement at revision %d: %s", store.snapshot.Revision, state)
			}
		})
	}
}

func workerEffectFixture() effectRequest {
	return effectRequest{kind: "provisioning", key: "worker-retry",
		commitment: requestCommitment{valueFree: digest.SHA256([]byte("worker-artifact"))},
		plan:       map[string]any{"purpose": "execution", "operations": []any{}}}
}

func testWorkerGrants(t *testing.T, terminal string) {
	t.Helper()
	owner, store := emptyOwner(t)
	dispatcher := &workerDispatcher{}
	owner.distributed, owner.workerID = dispatcher, dispatcher.WorkerIdentity()
	owner.evidence, owner.generation = providerExecutionEvidence{}, 1
	providerBackend := &providerExecutionTestBackend{store: store}
	owner.target.components.Operations = providerBackend
	if err := encodeTo(map[string]any{
		"schema_version": "backend-operation-capabilities/v1", "backend_id": owner.target.name,
		"revision": digest.SHA256([]byte("worker-capabilities")), "supported_operation_kinds": []string{"provisioning"},
		"guarantees": []string{"effect-observation", "cessation-evidence"},
	}, &providerBackend.caps); err != nil {
		t.Fatal(err)
	}
	operator := startupIdentity("operator")
	receipt, err := owner.submitProviderEffect(t.Context(), operator, workerEffectFixture())
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	cleanupWorkerDelivery(t, owner, id)
	if record := store.records[id]; record == nil || provider.OperationData(record).Invocation.Consumed {
		t.Fatal("engine receipt granted an effect")
	}
	checkRetainedWorkerDelivery(t, store.records[id])
	worker, err := owner.WorkerAuthority(t.Context(), sequenceWorker(dispatcher.WorkerIdentity()))
	if err != nil {
		t.Fatal(err)
	}
	ref := dispatcher.admitted.Reference
	tampered := ref
	tampered.OwnerGeneration++
	if _, lookupErr := worker.Request(t.Context(), tampered); lookupErr == nil {
		t.Fatal("stale generation retrieved the invocation")
	}
	if _, authorizeErr := owner.WorkerAuthority(t.Context(), operator); authorizeErr == nil {
		t.Fatal("operator received worker authority")
	}
	request, err := worker.Request(t.Context(), ref)
	if err != nil {
		t.Fatal(err)
	}
	checkWorkerRefusesUnboundDelivery(t, store, worker, ref, request, providerBackend.caps)
	willing, err := providerBackend.CheckOperation(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := worker.Claim(t.Context(), ref, providerBackend.caps, willing)
	if err != nil || grant.RemainingBudget <= 0 || !provider.OperationData(store.records[id]).Invocation.Consumed {
		t.Fatalf("effect grant was not consumed: %v", err)
	}
	if _, claimErr := worker.Claim(t.Context(), ref, providerBackend.caps, willing); !errors.Is(claimErr, provider.ErrConflict) {
		t.Fatalf("worker obtained a second effect grant: %v", claimErr)
	}
	if terminal == "refused" {
		checkWorkerStartRefusal(t, owner, store, worker, ref, request)
		return
	}
	fixture := workerControlFixture{owner: owner, store: store, worker: worker, dispatcher: dispatcher, operator: operator}
	fixture.checkControlAndTerminalState(t, ref, request, providerBackend.caps, willing, terminal == stateCancelled)
}

func checkWorkerStartRefusal(t *testing.T, owner *runtimeOwner, store *startupStore, worker execution.WorkerAuthority,
	ref execution.EngineReference, request binding.BackendOperationRequestV1) {
	t.Helper()
	response, err := makeProviderResponse(request, 3, map[string]any{
		"kind": "acknowledgement", "disposition": "refused", "reason": "unavailable",
	})
	if err != nil {
		t.Fatal(err)
	}
	status, err := worker.Publish(t.Context(), ref, response)
	state, _ := status.State.Value()
	invocation := provider.OperationData(store.records[ref.OperationID]).Invocation
	if err != nil || state != stateIndeterminate || !invocation.Reserved || invocation.ReleaseCommitment != nil ||
		owner.hasPendingDelivery() || store.snapshot.Revision != 12 {
		t.Fatalf("worker refusal released the consumed effect grant: state %q, error %v", state, err)
	}
}

func checkWorkerRefusesUnboundDelivery(t *testing.T, store *startupStore, worker execution.WorkerAuthority,
	ref execution.EngineReference, request binding.BackendOperationRequestV1, capability binding.BackendOperationCapabilitiesV1) {
	t.Helper()
	original := store.records[ref.OperationID]
	missing := ref
	missing.OperationID = "missing-operation"
	if _, err := worker.Request(t.Context(), missing); err == nil {
		t.Fatal("worker read an unknown operation")
	}
	if _, err := worker.Publish(t.Context(), ref, binding.BackendOperationResponseV1{}); err == nil {
		t.Fatal("worker published a response without a message")
	}
	acknowledgement, err := makeProviderResponse(request, 3, map[string]any{"kind": "acknowledgement", "disposition": "accepted", "reason": nil})
	if err != nil {
		t.Fatal(err)
	}
	if _, publishErr := worker.Publish(t.Context(), ref, acknowledgement); !errors.Is(publishErr, provider.ErrConflict) {
		t.Fatalf("worker acknowledgement arrived without a grant: %v", publishErr)
	}
	if updateErr := setField(&capability.Revision, digest.SHA256([]byte("alternate worker capability revision"))); updateErr != nil {
		t.Fatal(updateErr)
	}
	newDigest, err := commitmentOf(capability)
	if err != nil {
		t.Fatal(err)
	}
	approval, err := makeProviderResponse(request, 2, map[string]any{
		"kind": "admission", "disposition": "willing", "capability_digest": newDigest, "reason": nil,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := worker.Claim(t.Context(), ref, capability, approval); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("worker obtained a grant from a different capability revision: %v", err)
	}
	if !provider.RecordsEqual(original, store.records[ref.OperationID]) {
		t.Fatal("refused worker evidence advanced invocation authority")
	}
}

func checkRetainedWorkerDelivery(t *testing.T, record provider.OperationRecord) {
	t.Helper()
	if decoded, err := provider.DecodeOperationRecord(record.JSON()); err != nil || !provider.RecordsEqual(decoded, record) {
		t.Fatalf("valid worker delivery failed to reopen: %v", err)
	}
	for _, row := range []struct {
		name   string
		change func(*execution.DeliveryBinding)
	}{
		{"request digest", func(delivery *execution.DeliveryBinding) {
			delivery.Reference.RequestDigest = digest.SHA256([]byte("other request"))
		}},
		{"owner generation", func(delivery *execution.DeliveryBinding) { delivery.Reference.OwnerGeneration++ }},
		{"worker identity", func(delivery *execution.DeliveryBinding) { delivery.Reference.WorkerID = "worker:other" }},
		{"execution budget", func(delivery *execution.DeliveryBinding) { delivery.Reference.ExecutionBudget += time.Millisecond }},
		{"queue", func(delivery *execution.DeliveryBinding) { delivery.Reference.ControlQueue = "wrong queue" }},
		{"namespace", func(delivery *execution.DeliveryBinding) { delivery.Namespace = "" }},
	} {
		data := provider.OperationData(record)
		row.change(data.Invocation.Delivery)
		raw, err := withWorkerLedgerDelivery(record.JSON(), data.Invocation)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := provider.DecodeOperationRecord(raw); err == nil {
			t.Errorf("reopened invocation accepted a changed %s", row.name)
		}
	}
}

func withWorkerLedgerDelivery(raw []byte, invocation *provider.InvocationState) ([]byte, error) {
	var stored map[string]json.RawMessage
	if err := json.Unmarshal(raw, &stored); err != nil {
		return nil, err
	}
	updated, err := json.Marshal(invocation)
	if err != nil {
		return nil, err
	}
	stored["invocation"] = updated
	return json.Marshal(stored)
}

func cleanupWorkerDelivery(t *testing.T, owner *runtimeOwner, id string) {
	t.Helper()
	t.Cleanup(func() {
		if value, ok := owner.deliveries.Load(id); ok {
			pending, held := value.(providerDelivery)
			if !held {
				t.Error("runtime retained an invalid delivery")
				return
			}
			if expireErr := owner.expireProviderDelivery(context.Background(), pending); expireErr != nil {
				t.Error(expireErr)
			}
		}
	})
}

type workerControlFixture struct {
	owner      *runtimeOwner
	store      *startupStore
	worker     execution.WorkerAuthority
	dispatcher *workerDispatcher
	operator   Identity
}

func (f workerControlFixture) checkControlAndTerminalState(t *testing.T, ref execution.EngineReference, request binding.BackendOperationRequestV1,
	capabilities binding.BackendOperationCapabilitiesV1, willing binding.BackendOperationResponseV1, conclusivelyCancelled bool) {
	t.Helper()
	id := ref.OperationID
	acknowledgement, err := makeProviderResponse(request, 3, map[string]any{"kind": "acknowledgement", "disposition": "accepted", "reason": nil})
	if err != nil {
		t.Fatal(err)
	}
	if _, publishErr := f.worker.Publish(t.Context(), ref, acknowledgement); publishErr != nil {
		t.Fatal(publishErr)
	}
	checkWorkerObservationProgress(t, f.store, f.worker, ref, request)
	if _, superviseOperationErr := f.owner.SuperviseOperation(t.Context(), f.operator, SupervisionRequest{OperationID: id, ControlID: "stop", Action: Cancel}); superviseOperationErr != nil {
		t.Fatal(superviseOperationErr)
	}
	if _, lookupErr := f.worker.ClaimControl(t.Context(), ref, "stop"); lookupErr != nil || f.dispatcher.controls != 1 {
		t.Fatalf("control grant = %v, delivered %d", lookupErr, f.dispatcher.controls)
	}
	if _, lookupErr := f.worker.ClaimControl(t.Context(), ref, "stop"); !errors.Is(lookupErr, provider.ErrConflict) {
		t.Fatalf("worker obtained a second control grant: %v", lookupErr)
	}
	checkExpiredWorkerControl(t, f.owner, f.store, f.worker, f.operator, ref)
	checkWorkerTermination(t, f.store, f.worker, ref, request, conclusivelyCancelled)
	if _, err := f.worker.Claim(t.Context(), ref, capabilities, willing); err == nil {
		t.Fatal("terminal invocation yielded a new grant")
	} else if category, _ := fault.CategoryOf(err); category != fault.Conflict {
		t.Fatal(err)
	}
}

func checkExpiredWorkerControl(t *testing.T, owner *runtimeOwner, store *startupStore, worker execution.WorkerAuthority,
	operator Identity, ref execution.EngineReference) {
	t.Helper()
	const controlID = "expired-reconciliation"
	request := SupervisionRequest{OperationID: ref.OperationID, ControlID: controlID, Action: Reconcile}
	if _, err := owner.SuperviseOperation(t.Context(), operator, request); err != nil {
		t.Fatal(err)
	}
	owner.controlCuts.Store(workerControlKey{ref.OperationID, controlID}, func() time.Duration { return time.Microsecond })
	before := len(store.events)
	if _, err := worker.ClaimControl(t.Context(), ref, controlID); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("expired worker control returned %v", err)
	}
	record := provider.OperationData(store.records[ref.OperationID])
	if slices.Contains(record.Invocation.Delivered, controlID) || len(store.events) != before {
		t.Fatal("expired worker control was consumed")
	}
}

func TestRuntimeWorkerControlReservationsAreBoundedAndExpire(t *testing.T) {
	owner := &runtimeOwner{}
	first := workerControlKey{"operation", "first"}
	remaining := time.Second
	if !owner.reserveWorkerControl(first, func() time.Duration { return remaining }) {
		t.Fatal("first control reservation was refused")
	}
	fresh := func() time.Duration { return time.Second }
	if owner.reserveWorkerControl(first, fresh) {
		t.Fatal("a duplicate reservation replaced the original")
	}
	for index := 1; index < 256; index++ {
		if !owner.reserveWorkerControl(workerControlKey{"operation", strconv.Itoa(index)}, fresh) {
			t.Fatalf("control reservation %d was refused within the configured limit", index+1)
		}
	}
	last := workerControlKey{"operation", "replacement"}
	if owner.reserveWorkerControl(last, fresh) {
		t.Fatal("admitted a 257th pending control")
	}
	remaining = 0
	if !owner.reserveWorkerControl(last, fresh) {
		t.Fatal("an expired reservation prevented a fresh control")
	}
	if _, found := owner.controlCuts.Load(first); found {
		t.Fatal("expired reservation remained in the control table")
	}
}

func checkWorkerTermination(t *testing.T, store *startupStore, worker execution.WorkerAuthority, ref execution.EngineReference,
	request binding.BackendOperationRequestV1, conclusivelyCancelled bool) {
	t.Helper()
	var terminal binding.OperationStatusV1
	want := stateIndeterminate
	var err error
	if conclusivelyCancelled {
		want = stateCancelled
		response, constructErr := makeProviderResponse(request, 5, map[string]any{
			"kind": "outcome", "proposed_state": stateCancelled, "satisfaction": "unsatisfied",
			"release_gates_satisfied": true, "cancellation_established": true,
			"effects": map[string]any{"effect": "absent", "cessation_established": true, "residual_scope": []string{},
				"evidence_refs": []map[string]string{{"contract_id": "runtime-snapshot-v1",
					"artifact_id": "absence", "digest": digest.SHA256([]byte("retained worker result"))}}},
		})
		if constructErr != nil {
			t.Fatal(constructErr)
		}
		terminal, err = worker.Publish(t.Context(), ref, response)
	} else {
		terminal, err = worker.Indeterminate(t.Context(), ref)
	}
	state, _ := terminal.State.Value()
	data := provider.OperationData(store.records[ref.OperationID])
	if err != nil || string(state) != want || store.snapshot.Revision != 12 ||
		data.Invocation.Reserved == conclusivelyCancelled || (data.Invocation.ReleaseCommitment != nil) != conclusivelyCancelled {
		t.Fatalf("distributed effect settled in %q, expected %q: %v", state, want, err)
	}
}

func checkWorkerObservationProgress(t *testing.T, store *startupStore, worker execution.WorkerAuthority,
	ref execution.EngineReference, request binding.BackendOperationRequestV1) {
	t.Helper()
	grant, err := worker.Observation(t.Context(), ref)
	if err != nil || grant.RemainingBudget <= 0 || grant.RemainingBudget > ref.ControlBudget {
		t.Fatalf("worker observation grant exceeded its budget: %v", err)
	}
	id, _ := grant.Control.ControlId.Value()
	action, _ := grant.Control.Action.Value()
	cut := provider.OperationData(store.records[ref.OperationID]).Invocation
	if action != "observe" || len(cut.Automatic) != 1 || cut.Automatic[0] != id || len(cut.Delivered) != 1 || cut.Delivered[0] != id {
		t.Fatal("automatic observation was not consumed before delivery")
	}
	progress, err := makeProviderResponse(request, 4, map[string]any{"kind": "progress", "phase": "executing", "evidence_refs": []any{}})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		status, publishErr := worker.Publish(t.Context(), ref, progress)
		if state, _ := status.State.Value(); publishErr != nil || state != stateRunning {
			t.Fatalf("progress changed the operation's terminal state: %q, %v", state, publishErr)
		}
	}
	conflicting, err := makeProviderResponse(request, 4, map[string]any{"kind": "progress", "phase": "settling", "evidence_refs": []any{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := worker.Publish(t.Context(), ref, conflicting); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("worker replaced a retained response at the same sequence: %v", err)
	}
	retained := provider.OperationData(store.records[ref.OperationID]).Invocation
	if len(retained.Responses) != len(cut.Responses)+1 || !sameWire(retained.Responses[len(retained.Responses)-1], progress) {
		t.Fatal("replayed worker progress created a second retained observation")
	}
}

func TestRuntimeWorkerReadsRetainedReferenceWithoutRenewingAStaleGrant(t *testing.T) {
	owner, ledger := emptyOwner(t)
	dispatcher := &workerDispatcher{}
	owner.distributed, owner.workerID = dispatcher, dispatcher.WorkerIdentity()
	owner.evidence, owner.generation = providerExecutionEvidence{}, 1
	component := installProviderResultBackend(t, owner, ledger, false)
	actor := startupIdentity("operator")
	receipt, err := owner.submitProviderEffect(t.Context(), actor, workerEffectFixture())
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	cleanupWorkerDelivery(t, owner, id)
	authority, err := owner.WorkerAuthority(t.Context(), sequenceWorker(dispatcher.WorkerIdentity()))
	if err != nil {
		t.Fatal(err)
	}
	owner.generation++
	reference := dispatcher.admitted.Reference
	request, err := authority.Request(t.Context(), reference)
	if err != nil {
		t.Fatal("retained readback was unavailable to the current owner worker", err)
	}
	willing, err := component.CheckOperation(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = authority.Claim(t.Context(), reference, component.caps, willing); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("stale claim: %v", err)
	}
	status, err := authority.Indeterminate(t.Context(), reference)
	state, _ := status.State.Value()
	if err != nil || state != stateCancelled || component.starts != 0 {
		t.Fatalf("unused claim settlement: %q, %d starts, %v", state, component.starts, err)
	}
}
