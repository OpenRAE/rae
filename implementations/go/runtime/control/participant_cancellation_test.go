package control

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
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
	receipt, err := owner.publishControlDecision(t.Context(), baseline, CrossingCut{NextSnapshot: next}, candidate, participant, "", proof)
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
	makeCancellationOccurrenceForeign(t, store, participant, event)
	if _, err := owner.ParticipantCancellationStatus(t.Context(), actor, id); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("another participant's occurrence authorized the cancellation: %v", err)
	}
	store.snapshot.Snapshot = baseline.Snapshot
	if _, err := owner.ParticipantCancellationStatus(t.Context(), actor, id); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("cancellation was reported after its occurrence was removed: %v", err)
	}
}

func makeCancellationOccurrenceForeign(t *testing.T, store *startupStore, participant string, event map[string]any) {
	t.Helper()
	event[keyParticipantAddress] = "participant.foreign"
	if err := setField(&store.snapshot.Snapshot.ParticipantControlHistory, map[string][]any{participant: {event}}); err != nil {
		t.Fatal(err)
	}
}

func TestRuntimeCancellationProvesPreventionOnlyWithoutPendingParticipantWork(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant = "participant.alice"
	base := startupIdentity("operator")
	matching := policyTestIdentity{base, participant, "controller:teacher"}
	other := policyTestIdentity{base, "participant.bob", "controller:teacher"}
	for _, row := range []struct {
		name, state     string
		identity        Identity
		alias, prevents bool
	}{
		{"accepted action", stateAccepted, matching, false, false},
		{"running action", stateRunning, matching, false, false},
		{"uncertain action", stateIndeterminate, matching, false, false},
		{"unscoped action", stateRunning, base, false, false},
		{"completed action", stateSucceeded, matching, false, true},
		{"another participant", stateRunning, other, false, true},
		{"unverified ledger index", stateRunning, other, true, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			records := pendingParticipantFixture(t, owner, row.identity, row.state, row.alias)
			link := cancellationLink{Participant: participant, Episode: "episode-1", TargetKind: proposalKind, TargetRef: "proposal:schedule"}
			err := owner.bindCancellationTarget(store.snapshot, records, &link)
			if err != nil || (link.Prevention != nil) != row.prevents || link.TargetOperation != nil {
				t.Fatalf("prevention evidence=%v, want %t: %v", link.Prevention != nil, row.prevents, err)
			}
		})
	}
}

func pendingParticipantFixture(t *testing.T, owner *runtimeOwner, actor Identity, state string, alias bool) map[string]provider.OperationRecord {
	t.Helper()
	claim, err := owner.bindClaim(actor, participantActionKind, "participant-work",
		requestCommitment{valueFree: digest.SHA256([]byte("participant action fixture"))})
	if err != nil {
		t.Fatal(err)
	}
	claim.domain = participantDomain
	initial := stateRunning
	if state == stateAccepted {
		initial = state
	}
	record, err := owner.newClaim(claim, initial)
	if err != nil {
		t.Fatal(err)
	}
	if state != initial {
		record, _, err = owner.terminalRecord(record, settlement{state: state})
		if err != nil {
			t.Fatal(err)
		}
	}
	id, _ := record.Receipt().OperationId.Value()
	if alias {
		id = "different-operation"
	}
	return map[string]provider.OperationRecord{id: record}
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
	history[0]["lifecycle_phase"], history[0]["phase_realization"] = "execution_attempt", "runtime_mediated"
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
	checkCancellationAttemptIsolation(t, owner, baseline, parent, history, link)
	if _, err := owner.cancellationParent(t.Context(), actor, link); err != nil {
		t.Fatal(err)
	}
	invalid := link
	invalid.BindingDigest = new(digest.SHA256([]byte("alternate invocation")))
	if _, err := owner.cancellationParent(t.Context(), actor, invalid); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("a different invocation passed cancellation admission: %v", err)
	}
	store.snapshot = baseline
	controlID := retainAttemptCancellation(t, owner, actor, baseline, link)
	published := store.records[controlID]
	checkCancellationClaimBinding(t, baseline, parent, published)
	checkInterruptedCancellationClaim(t, baseline, parent, published)
	assertCancellationFencesGrant(t, owner, baseline, parent)
	testCancelUnconsumedInvocation(t, owner, actor, controlID, link)
}

func checkCancellationAttemptIsolation(t *testing.T, owner *runtimeOwner, baseline provider.SnapshotState, parent provider.OperationRecord,
	history []map[string]any, link cancellationLink) {
	t.Helper()
	unbound := link
	unbound.TargetOperation, unbound.BindingDigest = nil, nil
	if err := owner.bindCancellationOperation(parent, "aliased-operation", &unbound); !errors.Is(err, provider.ErrConflict) ||
		unbound.TargetOperation != nil {
		t.Fatalf("ledger alias acquired cancellation authority: %v", err)
	}
	id, _ := parent.Receipt().OperationId.Value()
	history[0][keyParticipantAddress] = "participant.foreign"
	if err := setField(&baseline.Snapshot.ParticipantBehaviorHistory, map[string][]map[string]any{link.Participant: history}); err != nil {
		t.Fatal(err)
	}
	if err := owner.bindCancellationTarget(baseline, map[string]provider.OperationRecord{id: parent}, &unbound); !errors.Is(err, provider.ErrConflict) ||
		unbound.TargetOperation != nil {
		t.Fatalf("foreign history acquired cancellation authority: %v", err)
	}
}

func checkCancellationClaimBinding(t *testing.T, baseline provider.SnapshotState, parent, published provider.OperationRecord) {
	t.Helper()
	claim, err := participantWriteClaim(published)
	if err != nil {
		t.Fatal(err)
	}
	data := provider.OperationData(claim)
	var wrapped participantProjection
	var link cancellationLink
	if json.Unmarshal(data.ParticipantResult, &wrapped) != nil || json.Unmarshal(wrapped.Payload, &link) != nil {
		t.Fatal("the running claim lost its cancellation binding")
	}
	checkReorderedCancellationProjection(t, claim, published, link)
	link.BindingDigest = new(digest.SHA256([]byte("different invocation binding")))
	wrapped.Payload, err = json.Marshal(link)
	if err != nil {
		t.Fatal(err)
	}
	data.ParticipantResult, err = json.Marshal(wrapped)
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := provider.NewOperationRecord(data)
	if err != nil {
		t.Fatal(err)
	}
	state := provider.ClaimState{Snapshot: baseline, Records: []provider.OperationRecord{parent}}
	if err := provider.ValidateNewClaim(foreign, state, provider.ClaimOptions{}); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("cancellation for a different invocation bypassed the reservation: %v", err)
	}
}

func checkReorderedCancellationProjection(t *testing.T, claim, published provider.OperationRecord, link cancellationLink) {
	t.Helper()
	data := provider.OperationData(published)
	canonical := data.ParticipantResult
	// Struct encoding writes the link fields in their declaration order.
	payload, err := json.Marshal(link)
	if err != nil {
		t.Fatal(err)
	}
	data.ParticipantResult, err = json.Marshal(participantProjection{Contract: controlCancellationContract, Payload: payload})
	if err != nil || string(canonical) == string(data.ParticipantResult) {
		t.Fatalf("the test projection must use a different JSON field order: %v", err)
	}
	reordered, err := provider.NewOperationRecord(data)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := provider.DecodeOperationRecord(claim.JSON())
	if err != nil {
		t.Fatal(err)
	}
	if !provider.RecordsEqual(published, reordered) || provider.ValidateOperationTransition(restored, reordered) != nil {
		t.Fatal("reordering JSON fields changed the retained cancellation binding")
	}
}

func checkInterruptedCancellationClaim(t *testing.T, baseline provider.SnapshotState, parent, published provider.OperationRecord) {
	t.Helper()
	claim, err := participantWriteClaim(published)
	if err != nil {
		t.Fatal(err)
	}
	store := pendingStore(t, stateRunning)
	clear(store.records)
	store.snapshot = baseline
	controlID, _ := claim.Receipt().OperationId.Value()
	parentID, _ := parent.Receipt().OperationId.Value()
	store.records[parentID], store.records[controlID] = parent, claim
	owner, err := newRuntimeOwner(t.Context(), &runtimeTarget{name: "stub"}, Options{
		Profile: profile.P1, Store: store, Lease: &ownerLease{}, Authority: startupAuthority{}, Clock: testStartupClock,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := owner.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	for _, id := range []string{parentID, controlID} {
		settled := provider.OperationData(store.records[id])
		state, _ := settled.Status.State.Value()
		if state != stateCancelled || settled.ParticipantResult != nil {
			t.Fatalf("interrupted claim %q published a cancellation or stayed open: %q", id, state)
		}
	}
	if !sameWire(store.snapshot, baseline) {
		t.Fatalf("recovery published an uncommitted control occurrence at revision %d", store.snapshot.Revision)
	}
}

func assertCancellationFencesGrant(t *testing.T, owner *runtimeOwner, baseline provider.SnapshotState, parent provider.OperationRecord) {
	t.Helper()
	request := provider.OperationData(parent).Invocation.Request
	approval, err := makeProviderResponse(request, 1, map[string]any{
		"kind": "admission", "disposition": "willing", "reason": nil,
		"capability_digest": digest.SHA256([]byte("approved capability")),
	})
	if err != nil {
		t.Fatal(err)
	}
	attempt := providerAttempt{request: request, baseline: baseline, remaining: beginProviderBudget(owner.supervision.Execution)}
	if consumed, err := owner.consumeProviderClaim(t.Context(), attempt, parent, approval); err != nil || consumed {
		t.Fatalf("a worker used the snapshot preceding cancellation: consumed %t, %v", consumed, err)
	}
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

func retainAttemptCancellation(t *testing.T, owner *runtimeOwner, actor Identity, baseline provider.SnapshotState, link cancellationLink) string {
	t.Helper()
	return retainAttemptCancellationAtKey(t, owner, actor, baseline, link, "cancel-attempt")
}

func retainAttemptCancellationAtKey(t *testing.T, owner *runtimeOwner, actor Identity, baseline provider.SnapshotState, link cancellationLink, key string) string {
	t.Helper()
	var event map[string]any
	readMaterializationFixture(t, "../../../../contracts/fixtures/participant-runtime/participant-control-occurrence-v2/valid/accepted-handoff.json", &event)
	event[keyParticipantAddress], event[keyEpisodeID], event["event_id"] = link.Participant, link.Episode, link.Occurrence
	detail, _ := event["occurrence"].(map[string]any)
	delete(detail, "completion_evidence_ref")
	detail[keyKind], detail["target_kind"], detail["target_ref"], detail["target_revision"] =
		cancellationAction, link.TargetKind, link.TargetRef, link.TargetRevision
	next := baseline.Snapshot
	if err := setField(&next.ParticipantControlHistory, map[string][]any{link.Participant: {event}}); err != nil {
		t.Fatal(err)
	}
	proof, err := owner.sealCancellation(t.Context(), baseline, next, link.Participant, detail, true)
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := owner.controlCandidate(actor, link.Participant, detail, nil, key, baseline)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := owner.publishControlDecision(t.Context(), baseline, CrossingCut{NextSnapshot: next}, candidate, link.Participant, "", proof)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	return id
}

func TestRuntimeParticipantControlEffectSupervisesActiveCancellation(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant, episode = "participant.alice", "ep-0001"
	actor := policyTestIdentity{startupIdentity("operator"), participant, participant}
	parent := runningCancellationInvocation(t, pendingCancellationInvocation(t, owner, store.snapshot, actor))
	parentID, _ := parent.Receipt().OperationId.Value()
	store.records[parentID] = parent
	installActiveCancellationHistory(t, store, participant, parentID)

	origin, err := owner.controlCandidate(actor, participant, map[string]any{"fixture": "interrupt-origin"}, nil, "interrupt-origin", store.snapshot)
	if err != nil {
		t.Fatal(err)
	}
	originID, _ := origin.Receipt().OperationId.Value()
	store.records[originID] = origin
	effect := activeCancellationFixture(t, owner, participant, episode, parentID)
	intent := pendingControlEffect{document: map[string]any{"target": effect.target}, key: controlWitnessDigest}
	owner.inFlight = true
	defer func() { owner.inFlight = false }()
	effect.target["expected_revision"] = "2"
	if _, _, staleErr := owner.claimControlEffect(t.Context(), origin, intent, &effect); !errors.Is(staleErr, provider.ErrConflict) {
		t.Fatalf("cancellation effect acquired an in-flight claim for the wrong invocation revision: %v", staleErr)
	}
	effect.target["expected_revision"] = "1"
	store.stopped = true
	if _, _, stoppedErr := owner.claimControlEffect(t.Context(), origin, intent, &effect); !errors.Is(stoppedErr, provider.ErrAdmissionStopped) {
		t.Fatalf("active cancellation bypassed the durable admission stop: %v", stoppedErr)
	}
	store.stopped = false
	claim, fresh, err := owner.claimControlEffect(t.Context(), origin, intent, &effect)
	if err != nil || !fresh {
		t.Fatalf("active cancellation effect claim was refused: %v", err)
	}
	checkActiveCancellationEffectSupervision(t, owner, store, claim, effect, parentID, episode)
}

func installActiveCancellationHistory(t *testing.T, store *startupStore, participant, parentID string) {
	t.Helper()
	setActiveCancellationHistory(t, &store.snapshot.Snapshot, participant, parentID)
}

func setActiveCancellationHistory(t *testing.T, snapshot *binding.RuntimeSnapshotV1, participant, parentID string) {
	t.Helper()
	var history []map[string]any
	readMaterializationFixture(t, "../../../../contracts/fixtures/control-plane/participant-behavior-history-event-stream-v1/valid/terminal-observation.json", &history)
	history[0]["operation_ref"] = parentID
	history[0]["lifecycle_phase"], history[0]["phase_realization"] = "execution_attempt", "runtime_mediated"
	if err := setField(&snapshot.ParticipantBehaviorHistory, map[string][]map[string]any{participant: history[:1]}); err != nil {
		t.Fatal(err)
	}
}

func activeCancellationFixture(t *testing.T, owner *runtimeOwner, participant, episode, parent string) boundControlEffect {
	t.Helper()
	const policy = "fixture.control-policy"
	intent, err := admission.AdmitFragment(owner.validator, admission.ParticipantControlIntent, map[string]any{
		keyKind: cancellationAction, keyDeclarationRef: "fixture.cancel-edge", keyEpisodeID: episode,
		"client_correlation_id": "cancel-active-effect", keyPolicyRevision: "1.0.0", "expected_state_revision": json.Number("0"),
		keyProvenanceRefs: []any{"fixture.provenance"}, keyEvidenceRefs: []any{"fixture.evidence"},
		keyObjectMarkingRefs: []any{"fixture.marking"}, "limitation_refs": []any{"fixture.limitation"},
		"target_kind": attemptKind, "target_ref": parent, "target_revision": json.Number("1"),
		keyControlApplication: map[string]any{"semantics": reusableControlSemantics, "policy_ref": policy, "prior_state_ref": "fixture.state",
			"expected_history_head": json.Number("0"), "effective_order": json.Number("10")},
	}, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	return boundControlEffect{v2: true, operation: EffectOperation{Kind: InterruptEffect, Intent: intent, ParticipantAddress: &participant},
		scope: map[string]any{keyParticipantAddress: participant, keyEpisodeID: episode},
		target: map[string]any{keyKind: string(InterruptEffect), "operation": string(Cancel), "target_kind": "execution",
			"target_ref": parent, "expected_revision": "1", "lifecycle_authority": map[string]any{keyReference: policy}}}
}

func checkActiveCancellationEffectSupervision(t *testing.T, owner *runtimeOwner, store *startupStore, claim provider.OperationRecord,
	effect boundControlEffect, parent, episode string) {
	t.Helper()
	participant := *effect.operation.ParticipantAddress
	claimID, _ := claim.Receipt().OperationId.Value()
	principal := controlEffectPrincipal(claim.AdmissionContext(), participant, claimID)
	link := cancellationLink{Participant: participant, Episode: episode, Occurrence: "cancel-active-effect", Disposition: stateAccepted,
		TargetKind: attemptKind, TargetRef: parent, TargetRevision: json.Number("1")}
	before := store.snapshot
	cancellationID := retainAttemptCancellationAtKey(t, owner, principal, store.snapshot, link, controlEffectOwnerPrefix+claimID)
	calls := 0
	owner.target.components.Operations = supervisedBackend{cancel: func(control binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
		calls++
		return supervisedCancellationResponse(store, control, true)
	}}
	disposition, observed, err := owner.observeControlEffect(t.Context(), participant, effect, claim)
	state, _ := store.records[parent].Status().State.Value()
	if err != nil || disposition != stateIndeterminate || observed != cancellationID || calls != 1 || state != stateRunning || !owner.inFlight {
		t.Fatalf("active operation did not receive one cancellation before settlement: %q, %q, %d calls, %v", disposition, observed, calls, err)
	}
	if admitted, applied := owner.controlParentState(t.Context(), participant, store.records[cancellationID]); !admitted || applied {
		t.Fatal("an accepted cancellation enabled success-dependent effects before cessation")
	}
	settleObservedCancellationAt(t, owner, store, parent, before)
	disposition, observed, err = owner.observeControlEffect(t.Context(), participant, effect, claim)
	if err != nil || disposition != controlEffectApplied || observed != cancellationID || calls != 1 {
		t.Fatalf("replay did not preserve the evidenced result of the same cancellation: %q, %q, %d calls, %v", disposition, observed, calls, err)
	}
	if admitted, applied := owner.controlParentState(t.Context(), participant, store.records[cancellationID]); !admitted || !applied {
		t.Fatal("evidenced cessation did not allow success-dependent effects")
	}
	realization, err := owner.controlEffectRealization(pendingControlEffect{
		request:  controlEffectRequest{ID: "cancel-effect"},
		document: map[string]any{"evidence": []any{witnessReference("evidence", "cancel-evidence", controlWitnessDigest)}},
	}, disposition, cancellationID)
	if err != nil {
		t.Fatal(err)
	}
	if commitErr := owner.retainControlEffectOutcome(t.Context(), participant, controlEvaluation{Version: controlEvaluationV2Wire}, claim, realization); commitErr != nil {
		t.Fatalf("settle the bound cancellation claim: %v", commitErr)
	}
	if retainedEffectOutcomeRef(store.records[claimID]) != cancellationID {
		t.Fatal("cancellation claim lost its exact realization")
	}
	checkCancellationRealizationWithProductionStore(t, participant, claim, realization)
}

func checkCancellationRealizationWithProductionStore(t *testing.T, participant string, claim provider.OperationRecord, realization EffectRealization) {
	t.Helper()
	ledger, lease := newLocalControlStore(t)
	owner := openProductionControl(t, ledger, lease)
	if err := ledger.SaveRecord(t.Context(), claim); err != nil {
		t.Fatal(err)
	}
	if err := owner.retainControlEffectOutcome(t.Context(), participant, controlEvaluation{Version: controlEvaluationV2Wire}, claim, realization); err != nil {
		t.Fatalf("production store refused the admitted cancellation result: %v", err)
	}
	settled, err := owner.currentControlEffectClaim(t.Context(), claim)
	if err != nil || retainedEffectOutcomeRef(settled) != realization.ReceiptRef {
		t.Fatalf("production store lost the cancellation realization: %v", err)
	}
}

func testCancelUnconsumedInvocation(t *testing.T, owner *runtimeOwner, actor Identity, controlID string, link cancellationLink) {
	t.Helper()
	id := *link.TargetOperation
	status, err := owner.DispatchParticipantCancellation(t.Context(), actor, controlID)
	if err != nil || status.CancellationEffect == nil || *status.CancellationEffect != "prevented" ||
		status.BackendDisposition != nil || !slices.Equal(status.EvidenceRefs, []string{id, link.Occurrence}) {
		t.Fatalf("cancelled invocation did not retain pre-dispatch proof: %+v, %v", status, err)
	}
	replay, err := owner.DispatchParticipantCancellation(t.Context(), actor, controlID)
	if err != nil || !sameWire(replay, status) {
		t.Fatalf("replay changed the cancellation disposition: %+v, %v", replay, err)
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
	settleObservedCancellationAt(t, owner, store, id, store.snapshot)
}

func settleObservedCancellationAt(t *testing.T, owner *runtimeOwner, store *startupStore, id string, original provider.SnapshotState) {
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
	attempt := providerAttempt{request: data.Invocation.Request, baseline: original,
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
