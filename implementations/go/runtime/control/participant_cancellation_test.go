package control

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeCancellationReadbackRequiresRetainedControlOccurrence(t *testing.T) {
	owner, store := emptyOwner(t)
	var event map[string]any
	readMaterializationFixture(t, "../../../../contracts/fixtures/participant-runtime/participant-control-occurrence-v2/valid/accepted-handoff.json", &event)
	participant, _ := event[keyParticipantAddress].(string)
	controller, _ := event["actor_ref"].(string)
	occurrence, _ := event["event_id"].(string)
	detail, _ := event["occurrence"].(map[string]any)
	delete(detail, "completion_evidence_ref")
	detail[keyKind], detail["target_kind"], detail["target_ref"], detail["target_revision"] =
		cancellationAction, proposalKind, "proposal:schedule", json.Number("1")
	actor := policyTestIdentity{startupIdentity("operator"), participant, controller}
	baseline := store.snapshot
	next := baseline.Snapshot
	if err := setField(&next.ParticipantControlHistory, map[string][]any{participant: {event}}); err != nil {
		t.Fatal(err)
	}
	proof, err := owner.sealCancellation(t.Context(), baseline, next, participant, detail, true)
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := owner.controlCandidate(actor, participant, detail, nil, "cancel-proposed-action", baseline)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := owner.publishControlDecision(t.Context(), baseline, next, candidate, participant, "", proof)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	status, err := owner.DispatchParticipantCancellation(t.Context(), actor, id)
	if err != nil || status.CancellationEffect == nil || *status.CancellationEffect != "prevented" || status.BackendControlID != nil ||
		!slices.Equal(status.EvidenceRefs, []string{occurrence}) {
		t.Fatalf("committed pre-dispatch cancellation = %+v, %v", status, err)
	}
	if _, err := owner.ParticipantCancellationStatus(t.Context(), startupIdentity("other"), id); err == nil {
		t.Fatal("cancellation readback crossed its actor scope")
	}
	store.snapshot.Snapshot = baseline.Snapshot
	if _, err := owner.ParticipantCancellationStatus(t.Context(), actor, id); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("cancellation was reported after its occurrence was removed: %v", err)
	}
}

func TestRuntimeCancellationBindsAttemptToItsAdmittedInvocation(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant, episode, action = "participant.alice", "ep-0001", "act-0001"
	actor := policyTestIdentity{startupIdentity("operator"), participant, participant}
	parent := pendingCancellationInvocation(t, owner, store.snapshot, actor)
	id, _ := parent.Receipt().OperationId.Value()
	store.records[id] = parent
	var history []map[string]any
	readMaterializationFixture(t, "../../../../contracts/fixtures/control-plane/participant-behavior-history-event-stream-v1/valid/terminal-observation.json", &history)
	history[0]["operation_ref"] = id
	baseline := store.snapshot
	if err := setField(&baseline.Snapshot.ParticipantBehaviorHistory, map[string][]map[string]any{participant: history}); err != nil {
		t.Fatal(err)
	}
	link := cancellationLink{Participant: participant, Episode: episode, Occurrence: "cancel-authority",
		Disposition: stateAccepted, TargetKind: admittedActionKind, TargetRef: action, TargetRevision: json.Number("1")}
	if err := owner.bindCancellationTarget(baseline, store.records, &link); err != nil ||
		link.TargetOperation == nil || *link.TargetOperation != id || link.BindingDigest == nil || link.Prevention != nil {
		t.Fatalf("cancel request did not bind the retained attempt: %+v, %v", link, err)
	}
	if _, err := owner.cancellationParent(t.Context(), actor, link); err != nil {
		t.Fatal(err)
	}
	invalid := link
	invalid.BindingDigest = new(digest.SHA256([]byte("alternate invocation")))
	if _, err := owner.cancellationParent(t.Context(), actor, invalid); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("a different invocation passed cancellation admission: %v", err)
	}
	testCancelUnconsumedInvocation(t, owner, actor, link)
}

//nolint:ireturn // The fixture uses the provider-owned sealed record.
func pendingCancellationInvocation(t *testing.T, owner *runtimeOwner, baseline provider.SnapshotState, actor Identity) provider.OperationRecord {
	t.Helper()
	owner.generation = 1
	commitment := digest.SHA256([]byte("admitted participant action"))
	claim, err := owner.bindClaim(actor, participantActionKind, "admitted-participant-action", requestCommitment{valueFree: commitment})
	if err != nil {
		t.Fatal(err)
	}
	claim.domain = participantDomain
	candidate, err := owner.newClaim(claim, stateAccepted)
	if err != nil {
		t.Fatal(err)
	}
	request, err := owner.newProviderRequest(candidate, providerCommand{digest: commitment, budget: owner.supervision.Execution}, baseline, nil)
	if err != nil {
		t.Fatal(err)
	}
	data := provider.OperationData(candidate)
	data.Invocation = &provider.InvocationState{Request: request, Reserved: true}
	parent, err := provider.NewOperationRecord(data)
	if err != nil {
		t.Fatal(err)
	}
	return parent
}

func testCancelUnconsumedInvocation(t *testing.T, owner *runtimeOwner, actor Identity, link cancellationLink) {
	t.Helper()
	id := *link.TargetOperation
	if _, err := owner.SuperviseOperation(t.Context(), actor, SupervisionRequest{OperationID: id, ControlID: link.Occurrence, Action: Cancel}); err != nil {
		t.Fatal(err)
	}
	status, err := owner.participantCancellationStatus(t.Context(), actor, "control-operation", link)
	if err != nil || status.CancellationEffect == nil || *status.CancellationEffect != "prevented" ||
		status.BackendDisposition != nil || !slices.Equal(status.EvidenceRefs, []string{id, link.Occurrence}) {
		t.Fatalf("cancelled invocation did not retain pre-dispatch proof: %+v, %v", status, err)
	}
}

func TestRuntimeCancellationDistinguishesBackendAcceptanceFromCessation(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant = "participant.alice"
	actor := policyTestIdentity{startupIdentity("operator"), participant, participant}
	candidate := pendingCancellationInvocation(t, owner, store.snapshot, actor)
	parent := runningCancellationInvocation(t, candidate)
	id, _ := parent.Receipt().OperationId.Value()
	store.records[id] = parent
	owner.target.components.Operations = supervisedBackend{cancel: func(control binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
		return supervisedCancellationResponse(store, control, true)
	}}
	link := cancellationLink{Participant: participant, Disposition: stateAccepted, Occurrence: "stop-after-dispatch"}
	if err := owner.bindCancellationOperation(parent, id, &link); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.SuperviseOperation(t.Context(), actor, SupervisionRequest{OperationID: id, ControlID: link.Occurrence, Action: Cancel}); err != nil {
		t.Fatal(err)
	}
	status, err := owner.participantCancellationStatus(t.Context(), actor, "control-operation", link)
	if err != nil || status.BackendDisposition == nil || *status.BackendDisposition != stateAccepted ||
		status.CancellationEffect != nil || len(status.EvidenceRefs) != 0 {
		t.Fatalf("backend control acknowledgement reported cessation: %+v, %v", status, err)
	}
	settleObservedCancellation(t, owner, store, id)
	status, err = owner.participantCancellationStatus(t.Context(), actor, "control-operation", link)
	if err != nil || status.CancellationEffect == nil || *status.CancellationEffect != "prevented" ||
		!slices.Equal(status.EvidenceRefs, []string{"evidence:ceased"}) {
		t.Fatalf("verified absence was lost after cancellation: %+v, %v", status, err)
	}
}

//nolint:ireturn // The fixture uses the provider-owned sealed record.
func runningCancellationInvocation(t *testing.T, record provider.OperationRecord) provider.OperationRecord {
	t.Helper()
	data := provider.OperationData(record)
	if err := setField(&data.Status.State, stateRunning); err != nil {
		t.Fatal(err)
	}
	data.Invocation.Consumed = true
	acknowledgement, err := makeProviderResponse(data.Invocation.Request, 1, map[string]any{
		"kind": "acknowledgement", "disposition": stateAccepted, "reason": nil,
	})
	if err != nil {
		t.Fatal(err)
	}
	data.Invocation.Responses = []binding.BackendOperationResponseV1{acknowledgement}
	running, err := provider.NewOperationRecord(data)
	if err != nil {
		t.Fatal(err)
	}
	return running
}

func settleObservedCancellation(t *testing.T, owner *runtimeOwner, store *startupStore, id string) {
	t.Helper()
	current := store.records[id]
	data := provider.OperationData(current)
	effects := map[string]any{"effect": "absent", "cessation_established": true,
		"evidence_refs": []any{map[string]any{"contract_id": "runtime-snapshot-v1", "artifact_id": "evidence:ceased",
			"digest": digest.SHA256([]byte("retained cessation evidence"))}},
		"residual_scope": []any{}, "residual_state": nil, "external_fence": nil}
	message := map[string]any{"kind": "outcome", "proposed_state": stateCancelled, "effects": effects,
		"satisfaction": "unsatisfied", "release_gates_satisfied": true, "cancellation_established": true, "result": nil}
	response, err := makeProviderResponse(data.Invocation.Request, 3, message)
	if err != nil {
		t.Fatalf("retain the cancellation outcome: %v", err)
	}
	data.Invocation.Responses = append(data.Invocation.Responses, response)
	if err := owner.updateProviderRecord(t.Context(), store.snapshot, current, data); err != nil {
		t.Fatalf("commit the cancellation outcome: %v", err)
	}
	owner.evidence = providerExecutionEvidence{}
	attempt := providerAttempt{request: data.Invocation.Request, baseline: store.snapshot,
		remaining: beginProviderBudget(owner.supervision.Execution)}
	outcome := owner.admitProviderOutcome(t.Context(), effectRequest{}, attempt, response)
	if outcome.state != stateCancelled || outcome.release == nil {
		t.Fatalf("cancellation outcome was refused: %v", outcome.diagnostics)
	}
	if err := owner.settleProvider(t.Context(), attempt, current, outcome); err != nil {
		t.Fatalf("settle the retained cancellation: %v", err)
	}
}

func TestRuntimeCancellationRequiresRetainedCessationEvidence(t *testing.T) {
	for _, row := range []struct {
		name        string
		state       string
		established bool
		effects     string
		want        string
	}{
		{"prevented", stateCancelled, true, `{"cessation_established":true,"effect":"absent","evidence_refs":[{"artifact_id":"evidence:stop"}]}`, "prevented"},
		{"absence-without-cancellation", stateCancelled, false, `{"cessation_established":true,"effect":"absent","evidence_refs":[{"artifact_id":"evidence:stop"}]}`, ""},
		{"partial", stateCancelled, true, `{"cessation_established":true,"effect":"partial","residual_state":{"artifact_id":"snapshot:after"},"residual_scope":["node:example"],"evidence_refs":[{"artifact_id":"evidence:stop"}]}`, "partial-limitation"},
		{"unbounded-partial", stateCancelled, true, `{"cessation_established":true,"effect":"partial","residual_state":{"artifact_id":"snapshot:after"},"evidence_refs":[{"artifact_id":"evidence:stop"}]}`, ""},
		{"complete", stateSucceeded, true, `{"cessation_established":true,"effect":"complete","evidence_refs":[{"artifact_id":"evidence:stop"}]}`, "too-late"},
		{"missing-evidence", stateCancelled, true, `{"cessation_established":true,"effect":"absent","evidence_refs":[]}`, ""},
		{"not-stopped", stateCancelled, true, `{"cessation_established":false,"effect":"absent","evidence_refs":[{"artifact_id":"evidence:stop"}]}`, ""},
	} {
		t.Run(row.name, func(t *testing.T) {
			var status ParticipantCancellationStatus
			applyRetainedCessation(&status, row.state, json.RawMessage(row.effects), row.established)
			if row.want == "" {
				if status.CancellationEffect != nil || len(status.EvidenceRefs) != 0 {
					t.Fatalf("unsupported cessation was reported: %+v", status)
				}
				return
			}
			if status.CancellationEffect == nil || *status.CancellationEffect != row.want ||
				!slices.Equal(status.EvidenceRefs, []string{"evidence:stop"}) {
				t.Fatalf("cessation effect = %+v, expected %q", status, row.want)
			}
		})
	}
}
