package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type providerExecutionTestBackend struct {
	backend.OperationProvider

	store                    *startupStore
	records                  func(string) provider.OperationRecord
	request                  binding.BackendOperationRequestV1
	caps                     binding.BackendOperationCapabilitiesV1
	resultDigest             string
	checks, starts, observes int
	checkedID                string
	operationChecks          int
	refuseStart              bool
	refuseAdmission          bool
	withdrawAdmission        bool
	terminalAbsent           string
	foreignArtifact          bool
	progressFirst            bool
	observedOutcome          map[string]any
}

// record reads the retained operation from the configured ledger.
//
//nolint:ireturn // Store records use the provider-owned sealed interface.
func (b *providerExecutionTestBackend) record(id string) provider.OperationRecord {
	if b.records != nil {
		return b.records(id)
	}
	return b.store.records[id]
}

func (b *providerExecutionTestBackend) OperationCapabilities(context.Context) (binding.BackendOperationCapabilitiesV1, error) {
	return b.caps, nil
}

func (b *providerExecutionTestBackend) CheckOperation(_ context.Context, request binding.BackendOperationRequestV1) (binding.BackendOperationResponseV1, error) {
	b.checks++
	bound, _ := request.Binding.Value()
	id, _ := bound.OperationId.Value()
	if id != b.checkedID {
		b.checkedID, b.operationChecks = id, 0
	}
	b.operationChecks++
	capabilityDigest, err := commitmentOf(b.caps)
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	if b.refuseAdmission || b.withdrawAdmission && b.operationChecks > 1 {
		return makeProviderResponse(request, b.operationChecks, map[string]any{
			"kind": "admission", "disposition": "refused", "capability_digest": capabilityDigest, "reason": "context-refused",
		})
	}
	return makeProviderResponse(request, b.operationChecks, map[string]any{
		"kind": "admission", "disposition": "willing", "capability_digest": capabilityDigest, "reason": nil,
	})
}

func (b *providerExecutionTestBackend) StartOperation(_ context.Context, request binding.BackendOperationRequestV1) (binding.BackendOperationResponseV1, error) {
	b.starts++
	b.request = request
	bound, _ := request.Binding.Value()
	id, _ := bound.OperationId.Value()
	cut := provider.OperationData(b.record(id))
	if cut.Invocation == nil || !cut.Invocation.Consumed || !cut.Invocation.Reserved {
		return binding.BackendOperationResponseV1{}, errors.New("provider started without retained permission")
	}
	if b.refuseStart {
		return makeProviderResponse(request, 3, map[string]any{"kind": "acknowledgement", "disposition": "refused", "reason": "unavailable"})
	}
	return makeProviderResponse(request, 3, map[string]any{"kind": "acknowledgement", "disposition": "accepted", "reason": nil})
}

func (b *providerExecutionTestBackend) ObserveOperation(_ context.Context, control binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	b.observes++
	bound, _ := control.Binding.Value()
	id, _ := bound.OperationId.Value()
	controlID, _ := control.ControlId.Value()
	cut := provider.OperationData(b.record(id))
	if cut.Invocation == nil || len(cut.Invocation.Delivered) == 0 || cut.Invocation.Delivered[len(cut.Invocation.Delivered)-1] != controlID {
		return binding.BackendOperationResponseV1{}, errors.New("observer called without a consumed control")
	}
	sequence := len(cut.Invocation.Responses) + 1
	if b.progressFirst && len(cut.Invocation.Delivered) == 1 {
		return makeProviderResponse(b.request, sequence, map[string]any{"kind": "progress", "phase": "executing", "evidence_refs": []any{}})
	}
	if b.observedOutcome != nil {
		return makeProviderResponse(b.request, sequence, b.observedOutcome)
	}
	if b.terminalAbsent != "" {
		return makeProviderResponse(b.request, sequence, map[string]any{
			"kind": "outcome", "proposed_state": b.terminalAbsent, "satisfaction": "unsatisfied",
			"release_gates_satisfied": true, "cancellation_established": b.terminalAbsent == "cancelled",
			"effects": map[string]any{
				"effect": "absent", "cessation_established": true, "residual_scope": []string{},
				"evidence_refs": []map[string]string{{"contract_id": "runtime-snapshot-v1",
					"artifact_id": "absence", "digest": digest.SHA256([]byte("absence fixture"))}},
			},
		})
	}
	reference := map[string]string{"contract_id": "runtime-snapshot-v1", "artifact_id": "fixture", "digest": b.resultDigest}
	if b.request.WorkflowStep.Present() {
		_, expected, err := workflowProviderFixtureResponse(b.request)
		if err != nil {
			return binding.BackendOperationResponseV1{}, err
		}
		if b.foreignArtifact {
			expected = b.resultDigest
		}
		reference = map[string]string{"contract_id": "workflow-step-response-v1", "artifact_id": "step-response", "digest": expected}
	}
	return makeProviderResponse(b.request, sequence, map[string]any{
		"kind": "outcome", "proposed_state": "succeeded", "satisfaction": "satisfied",
		"release_gates_satisfied": true, "cancellation_established": false,
		"result": reference,
		"effects": map[string]any{
			"effect": "complete", "cessation_established": true, "residual_scope": []string{},
			"residual_state": nil, "external_fence": nil,
			"evidence_refs": []map[string]string{{"contract_id": "backend-materialization-attestation-v1",
				"artifact_id": "evidence", "digest": digest.SHA256([]byte("effect"))}},
		},
	})
}

func TestRuntimeWorkflowUsesConclusiveProviderOutcome(t *testing.T) {
	for _, fixture := range []struct {
		name  string
		state string
		setup bool
	}{
		{"absent step", "failed", false}, {"cancelled step", "cancelled", false},
		{"absent setup", "failed", true}, {"cancelled setup", "cancelled", true},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			source := workflowTestSource
			if fixture.setup {
				source += "events:\n  setup: {description: Prepare the fixture.}\n"
			}
			owner, store, plan := plannerRuntimeSource(t, source)
			owner.evidence, owner.generation = providerExecutionEvidence{}, 1
			native := installProviderResultBackend(t, owner, store, false)
			native.terminalAbsent = fixture.state
			if err := setField(&native.caps.SupportedOperationKinds, []string{"orchestration"}); err != nil {
				t.Fatal(err)
			}
			component := &workflowTestOrchestrator{Orchestrator: owner.target.components.Orchestrator, store: store}
			if rootState := submitWorkflowFixture(t, owner, component, plan); rootState != fixture.state || len(component.steps) != 0 || native.starts != 1 {
				t.Fatalf("workflow settled in %q with %d provider dispatches and local steps %v", rootState, native.starts, component.steps)
			}
			checkConclusiveWorkflowChild(t, store, native, fixture.state, fixture.setup)
		})
	}
}

func TestRuntimeWorkflowStopsWhenProviderRefusesSetup(t *testing.T) {
	const source = workflowTestSource + "events:\n  setup: {description: Prepare the fixture.}\n"
	owner, store, plan := plannerRuntimeSource(t, source)
	before := store.snapshot
	owner.evidence, owner.generation = providerExecutionEvidence{}, 1
	backend := installProviderResultBackend(t, owner, store, false)
	backend.refuseAdmission = true
	if err := setField(&backend.caps.SupportedOperationKinds, []string{orchestrationDomain}); err != nil {
		t.Fatal(err)
	}
	component := &workflowTestOrchestrator{Orchestrator: owner.target.components.Orchestrator, store: store}
	state := submitWorkflowFixture(t, owner, component, plan)
	if state != stateFailed || backend.checks != 1 || backend.starts != 0 ||
		len(component.steps) != 0 || !sameWire(store.snapshot, before) {
		t.Fatalf("refused setup went on to state %q, with %d backend starts and %v steps", state, backend.starts, component.steps)
	}
}

func checkConclusiveWorkflowChild(t *testing.T, store *startupStore, native *providerExecutionTestBackend, state string, setup bool) {
	t.Helper()
	request := native.request
	bound, _ := request.Binding.Value()
	id, _ := bound.OperationId.Value()
	record := store.records[id]
	if record == nil {
		t.Fatal("the provider invocation has no retained claim")
	}
	cut := provider.OperationData(record)
	phase, _ := cut.Status.State.Value()
	rootID := retainedWorkflowRootID(t, store)
	root := record.AdmissionContext().ParentOperationID
	if root == nil || *root != rootID || cut.Invocation == nil || !cut.Invocation.Consumed || cut.Invocation.Reserved ||
		string(phase) != state || request.WorkflowStep.Present() == setup {
		t.Fatalf("conclusive child did not retain scoped proof with state %q", phase)
	}
}

type workflowProviderFixtureEvidence struct{ providerExecutionEvidence }

func (workflowProviderFixtureEvidence) ResolveWorkflowStep(_ context.Context, request binding.BackendOperationRequestV1,
	_ binding.BackendOperationResponseV1) (binding.WorkflowStepResponseV1, error) {
	response, _, err := workflowProviderFixtureResponse(request)
	return response, err
}

func workflowProviderFixtureResponse(request binding.BackendOperationRequestV1) (binding.WorkflowStepResponseV1, string, error) {
	var response binding.WorkflowStepResponseV1
	raw, _ := request.WorkflowStep.Value()
	var dispatch binding.WorkflowStepDispatchV1
	if err := json.Unmarshal(raw, &dispatch); err != nil {
		return response, "", err
	}
	owner, err := contractOwner()
	if err != nil {
		return response, "", err
	}
	hash, err := admission.WorkflowStepDispatchDigest(owner, raw)
	if err != nil {
		return response, "", err
	}
	id, _ := dispatch.DispatchId.Value()
	kind, _ := dispatch.StepType.Value()
	digests, _ := dispatch.ObservationDigests.Value()
	document := map[string]any{"schema_version": "workflow-step-response/v1", "dispatch_id": id, "dispatch_digest": hash,
		"observations": digests, "attempt_provenance": nil, "outcome": nil}
	if kind == "objective" {
		document["outcome"] = "succeeded"
	}
	if encodeErr := encodeTo(document, &response); encodeErr != nil {
		return response, "", encodeErr
	}
	artifact, err := commitmentOf(document)
	return response, artifact, err
}

func TestRuntimeWorkflowVerifiesProviderResponseArtifact(t *testing.T) {
	for _, fixture := range []struct {
		state   string
		starts  int
		foreign bool
	}{{"succeeded", 2, false}, {"indeterminate", 1, true}} {
		t.Run(fixture.state, func(t *testing.T) {
			owner, store, plan := plannerRuntimeSource(t, workflowTestSource)
			owner.evidence, owner.generation = workflowProviderFixtureEvidence{}, 1
			native := installProviderResultBackend(t, owner, store, false)
			native.foreignArtifact = fixture.foreign
			if err := setField(&native.caps.SupportedOperationKinds, []string{"orchestration"}); err != nil {
				t.Fatal(err)
			}
			component := &workflowTestOrchestrator{Orchestrator: owner.target.components.Orchestrator, store: store}
			state := submitWorkflowFixture(t, owner, component, plan)
			if state != fixture.state || native.starts != fixture.starts || len(component.steps) != 0 {
				t.Fatalf("workflow state %q, provider calls %d, local steps %v", state, native.starts, component.steps)
			}
		})
	}
}

type blockingWorkflowProvider struct {
	*providerExecutionTestBackend

	entered, release chan struct{}
}

func (component blockingWorkflowProvider) StartOperation(ctx context.Context, request binding.BackendOperationRequestV1) (binding.BackendOperationResponseV1, error) {
	response, err := component.providerExecutionTestBackend.StartOperation(ctx, request)
	if err != nil || component.starts != 1 {
		return response, err
	}
	close(component.entered)
	select {
	case <-component.release:
		return response, nil
	case <-ctx.Done():
		return binding.BackendOperationResponseV1{}, ctx.Err()
	}
}

func TestRuntimeCancelsWorkflowWhileProviderStepIsReserved(t *testing.T) {
	owner, store, plan := plannerRuntimeSource(t, workflowTestSource)
	owner.evidence, owner.generation = workflowProviderFixtureEvidence{}, 1
	native := installProviderResultBackend(t, owner, store, true)
	if err := setField(&native.caps.SupportedOperationKinds, []string{orchestrationDomain}); err != nil {
		t.Fatal(err)
	}
	component := blockingWorkflowProvider{native, make(chan struct{}), make(chan struct{})}
	owner.target.components.Operations = component
	actor := startupIdentity("operator")
	command := workflowFixtureCommand(t, owner, plan)
	done := make(chan error, 1)
	go func() {
		_, err := owner.Submit(t.Context(), actor, Request{Command: command})
		done <- err
	}()
	select {
	case <-component.entered:
	case err := <-done:
		t.Fatalf("workflow did not dispatch to the provider: %v", err)
	case <-t.Context().Done():
		t.Fatal("workflow did not dispatch")
	}
	receipt, cancelErr := cancelInFlightWorkflow(t, owner, actor)
	close(component.release)
	runErr := <-done
	root := retainedWorkflowRootID(t, store)
	state, _ := store.records[root].Status().State.Value()
	accepted, _ := receipt.Accepted.Value()
	if cancelErr != nil || runErr != nil || !accepted || state != stateCancelled || native.starts != 1 {
		t.Fatalf("cancel %v, run %v, accepted %t, state %q, provider dispatches %d", cancelErr, runErr, accepted, state, native.starts)
	}
}

func makeProviderResponse(request binding.BackendOperationRequestV1, sequence int, message map[string]any) (binding.BackendOperationResponseV1, error) {
	var response binding.BackendOperationResponseV1
	bound, _ := request.Binding.Value()
	digest, err := supervisionRequestDigest(request)
	if err != nil {
		return response, err
	}
	err = encodeTo(map[string]any{
		"schema_version": "backend-operation-response/v1", "binding": bound,
		"request_digest": digest, "sequence": sequence, "message": message,
	}, &response)
	return response, err
}

type providerExecutionEvidence struct{}

func (providerExecutionEvidence) ValidateEffects(context.Context, binding.BackendOperationRequestV1, binding.BackendOperationResponseV1) (bool, error) {
	return true, nil
}

func (providerExecutionEvidence) ResolveResult(_ context.Context, _ binding.BackendOperationRequestV1, _ binding.BackendOperationResponseV1,
	snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, nil
}

type advisingProviderEvidence struct {
	providerExecutionEvidence

	diagnosticDomain string
}

func (e advisingProviderEvidence) ResolveResult(_ context.Context, _ binding.BackendOperationRequestV1, _ binding.BackendOperationResponseV1,
	snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot, Diagnostics: []diagnostic.Diagnostic{{
		Code: "runtime.fixture-provider-advice", Domain: e.diagnosticDomain, Address: "provider/fixture~location",
		Message: "Provisioning completed with a backend advisory.", Severity: "warning",
	}}}, nil
}

func TestRuntimeProviderConsumptionAndResultCommitment(t *testing.T) {
	for _, test := range []struct {
		name, state, diagnosticDomain string
		revision                      int64
		matchResult                   bool
	}{
		{"matching-result", "succeeded", provisioningDomain, 13, true},
		{"foreign-result", "indeterminate", provisioningDomain, 12, false},
		{"nonportable-diagnostic", "indeterminate", "invalid diagnostic domain", 12, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			checkProviderResultCommitment(t, test.matchResult, test.diagnosticDomain, test.state, test.revision)
		})
	}
}

type residualProviderEvidence struct {
	proposal runtimecontract.ApplyResult
	verified bool
}

func (e residualProviderEvidence) ValidateEffects(context.Context, binding.BackendOperationRequestV1, binding.BackendOperationResponseV1) (bool, error) {
	return e.verified, nil
}

func (e residualProviderEvidence) ResolveResult(context.Context, binding.BackendOperationRequestV1, binding.BackendOperationResponseV1,
	binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return e.proposal, nil
}

func TestRuntimeProviderCancellationRetainsOnlyVerifiedResidualState(t *testing.T) {
	t.Run("verified partial cancellation", func(t *testing.T) {
		checkProviderResidualState(t, true, stateCancelled)
	})
	t.Run("unverified partial cancellation", func(t *testing.T) {
		checkProviderResidualState(t, false, stateIndeterminate)
	})
}

func checkProviderResidualState(t *testing.T, verified bool, expected string) {
	t.Helper()
	owner, store, plan := plannerRuntime(t)
	before := store.snapshot
	provision := plan.Provisioning()
	stubPlan := provision
	if err := setField(&stubPlan.OperationId, "provider-partial-fixture"); err != nil {
		t.Fatal(err)
	}
	detached, err := isolatedSnapshot(before.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	proposal, err := owner.target.components.Provisioner.Apply(t.Context(), stubPlan, detached)
	if err != nil || !proposal.Success || len(proposal.ChangedAddresses) != 1 {
		t.Fatalf("the stub returned success=%t with %d changed addresses: %v", proposal.Success, len(proposal.ChangedAddresses), err)
	}
	proposal.Success = false
	owner.evidence, owner.generation = residualProviderEvidence{proposal: proposal, verified: verified}, 1
	backend := installProviderResultBackend(t, owner, store, false)
	backend.observedOutcome = providerResidualOutcome(t, proposal)
	intent, err := owner.requestCommitment(provisioningDomain, provision, nil)
	if err != nil {
		t.Fatal(err)
	}
	effect := effectRequest{kind: provisioningDomain, key: "provider-partial", commitment: intent, plan: provision}
	receipt, err := owner.submitProviderEffect(t.Context(), startupIdentity("operator"), effect)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	record := store.records[id]
	if record == nil {
		t.Fatal("provider operation did not retain a terminal receipt")
	}
	state, _ := record.Status().State.Value()
	data := provider.OperationData(record)
	if string(state) != expected || data.Invocation == nil || data.Invocation.Reserved == verified ||
		(data.Invocation.ReleaseCommitment != nil) != verified || backend.starts != 1 {
		t.Fatalf("partial cancellation ended in %q after %d starts", state, backend.starts)
	}
	if verified {
		if !sameWire(store.snapshot.Snapshot, proposal.Snapshot) || store.snapshot.Revision != before.Revision+1 {
			t.Fatal("verified partial effects were unavailable for cleanup")
		}
	} else if !sameWire(store.snapshot, before) {
		t.Fatal("unverified partial effects changed the snapshot")
	}
}

func providerResidualOutcome(t *testing.T, proposal runtimecontract.ApplyResult) map[string]any {
	t.Helper()
	var fixture struct {
		Message map[string]any `json:"message"`
	}
	loadInjectFixture(t, "backend-operation-response-v1/valid/partial-cancel-03.json", &fixture)
	commitment, err := commitmentOf(proposal.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	effects, _ := fixture.Message["effects"].(map[string]any)
	artifact, _ := effects["residual_state"].(map[string]any)
	artifact["digest"], effects["residual_scope"] = commitment, proposal.ChangedAddresses
	fixture.Message["result"] = nil
	return fixture.Message
}

func checkProviderResultCommitment(t *testing.T, matching bool, diagnosticDomain, wantState string, wantRevision int64) {
	t.Helper()
	owner, store := emptyOwner(t)
	owner.evidence, owner.generation = advisingProviderEvidence{diagnosticDomain: diagnosticDomain}, 1
	backend := installProviderResultBackend(t, owner, store, matching)
	effect := effectRequest{
		kind: "provisioning", key: "provider-retry",
		commitment: requestCommitment{valueFree: digest.SHA256([]byte("artifact"))},
		plan:       map[string]any{"purpose": "execution", "operations": []any{}},
	}
	identity := startupIdentity("operator")
	receipt, err := owner.submitProviderEffect(t.Context(), identity, effect)
	if err != nil {
		t.Fatal(err)
	}
	accepted, _ := receipt.Accepted.Value()
	id, _ := receipt.OperationId.Value()
	record := store.records[id]
	if !accepted || record == nil {
		t.Fatalf("provider admission = %v, record = %v", accepted, record)
	}
	state, _ := record.Status().State.Value()
	invocation := provider.OperationData(record).Invocation
	if string(state) != wantState || store.snapshot.Revision != wantRevision || invocation.Reserved == (state == "succeeded") {
		t.Fatalf("terminal state %q, revision %d, reserved %v", state, store.snapshot.Revision, invocation.Reserved)
	}
	checkProviderFinding(t, record, wantState == stateSucceeded)
	replayed, err := owner.submitProviderEffect(t.Context(), identity, effect)
	replayedID, _ := replayed.OperationId.Value()
	if err != nil || replayedID != id || backend.checks != 2 || backend.starts != 1 || backend.observes != 1 {
		t.Fatalf("provider replay = %q, checks %d, starts %d, observes %d, %v", replayedID, backend.checks, backend.starts, backend.observes, err)
	}
}

func checkProviderFinding(t *testing.T, record provider.OperationRecord, expected bool) {
	t.Helper()
	findings, _ := record.Status().Diagnostics.Value()
	for _, finding := range findings {
		code, _ := finding.Code.Value()
		if code == "runtime.fixture-provider-advice" {
			address, _ := finding.Address.Value()
			if !expected || address != "/provider~1fixture~0location" {
				t.Fatalf("unverified or unescaped advisory: %q", address)
			}
			return
		}
	}
	if expected {
		t.Fatal("verified provider advisory was missing")
	}
}

func installProviderResultBackend(t *testing.T, owner *runtimeOwner, store *startupStore, matching bool) *providerExecutionTestBackend {
	t.Helper()
	backend := &providerExecutionTestBackend{store: store, resultDigest: digest.SHA256([]byte("unrelated result"))}
	owner.target.components.Operations = backend
	if matching {
		var err error
		backend.resultDigest, err = commitmentOf(store.snapshot.Snapshot)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := encodeTo(map[string]any{
		"schema_version": "backend-operation-capabilities/v1", "backend_id": owner.target.name,
		"revision": digest.SHA256([]byte("capabilities")), "supported_operation_kinds": []string{"provisioning"},
		"guarantees": []string{"effect-observation", "cessation-evidence"},
	}, &backend.caps); err != nil {
		t.Fatal(err)
	}
	return backend
}

func TestRuntimeLostGrantAcknowledgementPreventsDispatch(t *testing.T) {
	owner, store := emptyOwner(t)
	owner.evidence, owner.generation = providerExecutionEvidence{}, 1
	component := installProviderResultBackend(t, owner, store, true)
	store.acknowledge = false
	effect := effectRequest{
		kind: "provisioning", key: "lost-acknowledgement",
		commitment: requestCommitment{valueFree: digest.SHA256([]byte("artifact"))},
		plan:       map[string]any{"purpose": "execution", "operations": []any{}},
	}
	receipt, err := owner.submitProviderEffect(t.Context(), startupIdentity("operator"), effect)
	if err == nil || component.starts != 0 || !owner.poisoned.Load() {
		t.Fatalf("lost grant acknowledgement yielded %d dispatches, stopped = %v, error = %v", component.starts, owner.poisoned.Load(), err)
	}
	id, _ := receipt.OperationId.Value()
	record := store.records[id]
	if record == nil {
		t.Fatal("the store did not retain the consumed grant")
	}
	state, _ := record.Status().State.Value()
	invocation := provider.OperationData(record).Invocation
	if state != "running" || !invocation.Consumed || !invocation.Reserved || store.snapshot.Revision != 12 {
		t.Fatalf("lost grant acknowledgement changed the recovery cut: state %q, revision %d", state, store.snapshot.Revision)
	}
	if _, err := owner.Operation(t.Context(), startupIdentity("operator"), id); err == nil {
		t.Fatal("runtime continued to serve requests after losing dispatch acknowledgement")
	}
}

func TestRuntimeProviderRefusalAfterGrantKeepsReservation(t *testing.T) {
	owner, store := emptyOwner(t)
	owner.evidence, owner.generation = providerExecutionEvidence{}, 1
	component := installProviderResultBackend(t, owner, store, true)
	component.refuseStart = true
	effect := effectRequest{
		kind: "provisioning", key: "first",
		commitment: requestCommitment{valueFree: digest.SHA256([]byte("artifact"))},
		plan:       map[string]any{"purpose": "execution", "operations": []any{}},
	}
	identity := startupIdentity("operator")
	receipt, err := owner.submitProviderEffect(t.Context(), identity, effect)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	record := store.records[id]
	if record == nil {
		t.Fatal("the provider invocation is missing")
	}
	state, _ := record.Status().State.Value()
	invocation := provider.OperationData(record).Invocation
	if state != "indeterminate" || !invocation.Consumed || !invocation.Reserved || store.snapshot.Revision != 12 {
		t.Fatalf("provider refusal settled the effect: state = %q, revision %d", state, store.snapshot.Revision)
	}
	effect.key = "next"
	if _, err := owner.submitProviderEffect(t.Context(), identity, effect); !errors.Is(err, provider.ErrIndeterminateBlocked) || component.starts != 1 {
		t.Fatalf("new work escaped the reservation: %d total starts, error = %v", component.starts, err)
	}
}

func TestRuntimeProviderWithdrawalSettlesBeforeDispatch(t *testing.T) {
	owner, store := emptyOwner(t)
	owner.evidence, owner.generation = providerExecutionEvidence{}, 1
	component := installProviderResultBackend(t, owner, store, true)
	component.withdrawAdmission = true
	actor := startupIdentity("operator")
	effect := effectRequest{kind: provisioningDomain, key: "withdraw-before-dispatch",
		commitment: requestCommitment{valueFree: digest.SHA256([]byte("provider withdrawal fixture"))},
		plan:       map[string]any{"purpose": "execution", "operations": []any{}}}
	baseline := store.snapshot
	receipt, err := owner.submitProviderEffect(t.Context(), actor, effect)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	record := store.records[id]
	if record == nil {
		t.Fatal("the provider withdrawal had no retained receipt")
	}
	state, _ := record.Status().State.Value()
	invocation := provider.OperationData(record).Invocation
	if component.checks != 2 || component.starts != 0 || component.observes != 0 || state != stateCancelled ||
		invocation == nil || invocation.Consumed || invocation.Reserved || !sameWire(store.snapshot, baseline) {
		t.Fatalf("provider withdrawal did not settle without dispatch: state %q, checks %d, starts %d", state, component.checks, component.starts)
	}
	if replay, err := owner.submitProviderEffect(t.Context(), actor, effect); err != nil || !sameWire(replay, receipt) || component.checks != 2 {
		t.Fatalf("replay did not retain the cancelled attempt: %v", err)
	}
}

func TestRuntimeProviderPreconditionsDoNotReserveEffects(t *testing.T) {
	for _, row := range []struct {
		name   string
		change func(*runtimeOwner, *effectRequest)
	}{
		{"missing evidence owner", func(owner *runtimeOwner, _ *effectRequest) { owner.evidence = nil }},
		{"stale revision", func(_ *runtimeOwner, effect *effectRequest) { effect.revision = new(int64(11)) }},
		{"unsupported effect plan", func(_ *runtimeOwner, effect *effectRequest) { effect.plan = map[string]any{"purpose": "preview"} }},
		{"oversized operation identifier", func(_ *runtimeOwner, effect *effectRequest) {
			effect.plan = map[string]any{"operation_id": strings.Repeat("a", 257)}
		}},
		{"nonportable plan", func(_ *runtimeOwner, effect *effectRequest) { effect.plan = make(chan int) }},
	} {
		t.Run(row.name, func(t *testing.T) {
			owner, store := emptyOwner(t)
			owner.evidence, owner.generation = providerExecutionEvidence{}, 1
			component := installProviderResultBackend(t, owner, store, true)
			effect := workerEffectFixture()
			row.change(owner, &effect)
			baseline := store.snapshot
			receipt, err := owner.submitProviderEffect(t.Context(), startupIdentity("operator"), effect)
			if err == nil || receipt.OperationId.Present() || component.checks != 0 || component.starts != 0 ||
				len(store.records) != 0 || len(store.events) != 0 || !sameWire(store.snapshot, baseline) {
				t.Fatalf("provider precondition failure reached the provider or ledger: %v", err)
			}
		})
	}
}

func TestRuntimeProviderObservesProgressUntilVerifiedSettlement(t *testing.T) {
	owner, store := emptyOwner(t)
	owner.evidence, owner.generation = providerExecutionEvidence{}, 1
	component := installProviderResultBackend(t, owner, store, true)
	component.progressFirst = true
	effect := effectRequest{kind: provisioningDomain, key: "provider-progress",
		commitment: requestCommitment{valueFree: digest.SHA256([]byte("plan with progress"))},
		plan:       map[string]any{"purpose": "execution", "operations": []any{}}}
	actor := startupIdentity("operator")
	receipt, err := owner.submitProviderEffect(t.Context(), actor, effect)
	if err != nil || component.starts != 1 || component.observes != 2 || store.snapshot.Revision != 13 {
		t.Fatalf("progress did not settle once: starts %d, observations %d, revision %d, error %v",
			component.starts, component.observes, store.snapshot.Revision, err)
	}
	id, _ := receipt.OperationId.Value()
	data := provider.OperationData(store.records[id])
	state, _ := data.Status.State.Value()
	invocation := data.Invocation
	if state != stateSucceeded || invocation == nil || invocation.Reserved || len(invocation.Responses) != 5 ||
		len(invocation.Delivered) != 2 || invocation.Delivered[0] == invocation.Delivered[1] {
		t.Fatalf("progress history was lost or released early: state %q", state)
	}
	progress, _ := supervisionResponseMessage(invocation.Responses[3])
	outcome, _ := supervisionResponseMessage(invocation.Responses[4])
	if progress.Kind != stateProgress || outcome.Kind != responseOutcome {
		t.Fatalf("provider responses out of order: %q, %q", progress.Kind, outcome.Kind)
	}
	if replay, err := owner.submitProviderEffect(t.Context(), actor, effect); err != nil || !sameWire(replay, receipt) || component.observes != 2 {
		t.Fatalf("replay observed the backend again: %v", err)
	}
}

func TestRuntimeProviderCommandCommitmentProtectsCredentialMaterial(t *testing.T) {
	owner, store := emptyOwner(t)
	reopened, _ := emptyOwner(t)
	const material = "synthetic-fixture-alpha"
	first, original := credentialCommandFixture(t, owner, material)
	changed, different := credentialCommandFixture(t, owner, "synthetic-fixture-beta")
	_, otherOwner := credentialCommandFixture(t, reopened, material)
	if first.commitment.valueFree != changed.commitment.valueFree ||
		first.commitment.exact == "" || first.commitment.exact == changed.commitment.exact ||
		original.digest == different.digest || original.digest == otherOwner.digest {
		t.Fatal("the command did not separate its portable commitment from its owner-local proof")
	}
	owner.evidence, owner.generation = providerExecutionEvidence{}, 1
	installProviderResultBackend(t, owner, store, true)
	receipt, err := owner.submitProviderEffect(t.Context(), startupIdentity("operator"), first)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	record := store.records[id]
	if record == nil {
		t.Fatal("the provider did not retain the operation")
	}
	unkeyed, err := commitmentOf(map[string]any{keyDomain: first.kind, "plan": first.plan})
	if err != nil {
		t.Fatal(err)
	}
	for _, sensitive := range []string{material, first.commitment.exact, unkeyed} {
		if bytes.Contains(record.JSON(), []byte(sensitive)) {
			t.Fatal("the retained record contains credential material or an unkeyed proof")
		}
	}
}

func credentialCommandFixture(t *testing.T, owner *runtimeOwner, material string) (effectRequest, providerCommand) {
	t.Helper()
	request := effectRequest{
		kind: "provisioning", key: "credential-command",
		plan: map[string]any{
			"purpose": "execution", "operations": []any{
				map[string]any{
					"action": "create", "address": "provision.account.test", "resource_type": "account-placement",
					"payload": map[string]any{"spec": map[string]any{"credential_bindings": []any{
						map[string]any{"credential_id": "login", "purpose": "primary-authentication", "auth_method": "password",
							"material": map[string]any{"classification": "secret_fixture", "value": material}},
					}}},
				},
			},
		},
	}
	var err error
	request.commitment, err = owner.requestCommitment(request.kind, request.plan, nil)
	if err != nil {
		t.Fatal(err)
	}
	command, err := owner.providerCommand(request)
	if err != nil {
		t.Fatal(err)
	}
	return request, command
}
