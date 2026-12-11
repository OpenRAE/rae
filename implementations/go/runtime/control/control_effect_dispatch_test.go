package control

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeControlV1OrdersIdenticalEffectRequestsOnce(t *testing.T) {
	var evaluation controlEvaluation
	readMaterializationFixture(t, "../../contract/admission/testdata/control-resolution-v1.json", &evaluation)
	requests := controlEvaluationRequests(evaluation)
	if len(requests) != 1 {
		t.Fatal("the v1 fixture must authorize one effect")
	}
	for _, row := range evaluation.Results {
		if sameWire(row.Payload, requests[0]) {
			evaluation.Results = append(evaluation.Results, row)
			break
		}
	}
	ordered, err := orderedControlEffects(controlEvaluationRequests(evaluation))
	if err != nil || len(ordered) != 1 {
		t.Fatalf("identical v1 results did not resolve to one effect: %v", err)
	}
	document, err := transportObject(requests[0])
	if err != nil {
		t.Fatal(err)
	}
	document["originating_principal_ref"] = "another-controller"
	evaluation.Results[len(evaluation.Results)-1].Payload = marshalControlWitness(document)
	if _, err := orderedControlEffects(controlEvaluationRequests(evaluation)); err == nil {
		t.Fatal("conflicting v1 requests were treated as identical")
	}
}

func TestRuntimeParticipantEffectClaimBindsOriginAndCommitsOnce(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant = "participants.student"
	actor := admissionBoundaryIdentity{startupIdentity: "operator", scopes: []string{operatorScope, "participant-control:" + participant + ":teacher", "participant-control:participants.other:teacher"},
		audiences: []ParticipantAudienceBinding{{participant, "audience:student"}, {"participants.other", "audience:other"}}}
	origin, err := owner.controlCandidate(actor, participant, map[string]any{"fixture": "effect-origin"}, nil, "origin-effect", store.snapshot)
	if err != nil {
		t.Fatal(err)
	}
	originID, _ := origin.Receipt().OperationId.Value()
	store.records[originID] = origin
	var reference map[string]json.RawMessage
	readMaterializationFixture(t, "../../../../contracts/fixtures/participant-runtime/participant-control-evaluation-v2/valid/later-phase-denial.json", &reference)
	var plan struct {
		Effects []json.RawMessage `json:"effects"`
	}
	if decodeErr := json.Unmarshal(reference["effect_plan"], &plan); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	effects, err := orderedControlEffects(plan.Effects)
	if err != nil || len(effects) != 1 {
		t.Fatalf("fixture effects %d, %v", len(effects), err)
	}
	effects[0].document["originating_principal_ref"] = origin.AdmissionContext().ActorID
	verifyRuntimeEffectClaim(t, owner, store, origin, effects[0], participant)
	checkAppliedControlEffectSupportsLaterCut(t, owner, store, origin, reference, effects[0])
}

func verifyRuntimeEffectClaim(t *testing.T, owner *runtimeOwner, store *startupStore, origin provider.OperationRecord, intent pendingControlEffect, participant string) {
	t.Helper()
	claim, fresh, err := owner.claimControlEffect(t.Context(), origin, intent, nil)
	if err != nil || !fresh {
		t.Fatalf("new effect claim: fresh=%t, %v", fresh, err)
	}
	claimID, _ := claim.Receipt().OperationId.Value()
	originID, _ := origin.Receipt().OperationId.Value()
	scope := claim.AdmissionContext()
	if scope.ParentOperationID == nil || *scope.ParentOperationID != originID || scope.ActorID != origin.AdmissionContext().ActorID ||
		!slices.Equal(scope.AuthorizationScope, origin.AdmissionContext().AuthorizationScope) {
		t.Fatal("durable claim lost origin authority")
	}
	principal := controlEffectPrincipal(scope, participant, claimID)
	if !participantAudienceAllows(principal, participant, "audience:student") || participantAudienceAllows(principal, "participants.other", "audience:other") ||
		participantControllerAllowed(principal, "participants.other", "teacher") {
		t.Fatal("owner principal escaped its participant")
	}
	outcome, err := owner.controlEffectRealization(intent, controlEffectApplied, claimID)
	if err != nil {
		t.Fatal(err)
	}
	before := store.snapshot.Revision
	for range 2 {
		if commitErr := owner.retainControlEffectOutcome(t.Context(), participant, controlEvaluation{Version: controlEvaluationV2Wire}, claim, outcome); commitErr != nil {
			t.Fatal(commitErr)
		}
	}
	retained, fresh, err := owner.claimControlEffect(t.Context(), origin, intent, nil)
	if err != nil || fresh || retainedEffectOutcomeRef(retained) != claimID || store.snapshot.Revision != before+1 {
		t.Fatalf("receipt replay: fresh=%t, %v", fresh, err)
	}
	readback, found, err := owner.retainedControlEffectOutcome(t.Context(), origin, intent)
	if err != nil || !found || readback.Disposition != controlEffectApplied || readback.ReceiptRef != claimID {
		t.Fatalf("terminal receipt readback: %+v, %t, %v", readback, found, err)
	}
	changed := intent
	changed.document = maps.Clone(intent.document)
	changed.document["effect_id"] = "replacement-effect"
	if _, _, err := owner.claimControlEffect(t.Context(), origin, changed, nil); !errors.Is(err, provider.ErrIdempotencyConflict) {
		t.Fatalf("changed effect replay: %v", err)
	}
}

func checkAppliedControlEffectSupportsLaterCut(t *testing.T, owner *runtimeOwner, store *startupStore, origin provider.OperationRecord,
	row map[string]json.RawMessage, intent pendingControlEffect) {
	t.Helper()
	document, err := transportObject(row[keyRequest])
	if err != nil {
		t.Fatal(err)
	}
	request, err := admission.AdmitFragment(owner.validator, admission.ParticipantControlRequest, document, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	var prior controlEvaluation
	if err := json.Unmarshal(marshalControlWitness(row), &prior); err != nil {
		t.Fatal(err)
	}
	prior.origin, prior.request, prior.row = origin, request, row
	prior.Commit.Status, prior.Commit.Dispatchable = controlCommitted, []string{intent.request.ID}
	prior.Commit.Receipt.Reference, _ = origin.Receipt().OperationId.Value()
	known := map[string]controlEvaluation{prior.ID: prior}
	context := maps.Clone(controlChild(document, keyContext))
	context["effects_consumed"] = json.Number("1")
	if proof, err := priorControlEffectProof(context, []map[string]any{intent.document}, known, store.records); err != nil || proof.outcomes[intent.request.ID] == nil {
		t.Fatalf("later evaluation could not read its predecessor proof: %v", err)
	}
	context["trigger_root"] = "foreign-root"
	if proof, err := priorControlEffectProof(context, []map[string]any{intent.document}, known, store.records); err != nil || len(proof.outcomes) != 0 {
		t.Fatalf("foreign causal root yielded a predecessor outcome: %v", err)
	}
}

func TestRuntimeControlContinuationSchedulesAfterExactPredecessors(t *testing.T) {
	first := map[string]any{keyEffectID: "first", keyPhase: controlRequiredPredecessor}
	second := map[string]any{keyEffectID: "second", keyPhase: controlRequiredPredecessor, "predecessor_effect_ids": []any{"first"}}
	followup := map[string]any{keyEffectID: "followup", keyPhase: "success-dependent",
		"parent_outcome": controlEffectApplied, "predecessor_effect_ids": []any{"second"}}
	for _, row := range []struct {
		name                string
		applied             map[string]bool
		admitted, completed bool
		disposition         string
		runnable            []string
	}{
		{"initial", nil, false, false, policyWithhold, []string{"first"}},
		{"first applied", map[string]bool{"first": true}, false, false, policyWithhold, []string{"second"}},
		{"foreign receipt", map[string]bool{"first": true, "unrelated": true}, true, true, policyWithhold, []string{"second"}},
		{"parent admitted", map[string]bool{"first": true, "second": true}, true, false, policyPermit, nil},
		{"parent applied", map[string]bool{"first": true, "second": true}, true, true, policyPermit, []string{"followup"}},
	} {
		t.Run(row.name, func(t *testing.T) {
			disposition, runnable := scheduleControlEffects([]map[string]any{second, followup, first},
				policyPermit, row.applied, row.admitted, row.completed)
			if disposition != row.disposition || !slices.Equal(runnable, row.runnable) {
				t.Fatalf("disposition %q and effects %v, want %q and %v", disposition, runnable, row.disposition, row.runnable)
			}
		})
	}
}

func TestRuntimeParticipantEffectRecoversTheWorldOwnerOnce(t *testing.T) {
	owner, store, plan := plannerRuntimeSource(t, releaseFixtureSource)
	fixture, command := prepareReleaseFixture(t, owner, plan)
	installReleaseFixture(t, owner, store, fixture)
	const participant = "participants.student"
	actor := policyTestIdentity{startupIdentity("operator"), participant, "controller:teacher"}
	origin, err := owner.controlCandidate(actor, participant, map[string]any{"fixture": "world-origin"}, nil, "origin-world", store.snapshot)
	if err != nil {
		t.Fatal(err)
	}
	originID, _ := origin.Receipt().OperationId.Value()
	store.records[originID] = origin
	intent := pendingControlEffect{document: map[string]any{"target": map[string]any{keyKind: string(InjectEffect), "world_request": command}}, key: controlWitnessDigest}
	claim, fresh, err := owner.claimControlEffect(t.Context(), origin, intent, nil)
	if err != nil || !fresh {
		t.Fatalf("effect claim: %t, %v", fresh, err)
	}
	if recoveryErr := owner.recover(t.Context(), store.snapshot, store.records, []provider.OperationRecord{claim}); recoveryErr != nil {
		t.Fatal(recoveryErr)
	}
	current, fresh, err := owner.claimControlEffect(t.Context(), origin, intent, nil)
	if err != nil || fresh || !provider.RecordsEqual(current, claim) {
		t.Fatalf("recovered effect claim: %t, %v", fresh, err)
	}
	checkControlEffectWorldOwner(t, owner, store, fixture, current, boundControlEffect{
		operation: EffectOperation{Kind: InjectEffect, InjectRequest: &command}, v2: true,
	}, participant)
}

func checkControlEffectWorldOwner(t *testing.T, owner *runtimeOwner, store *startupStore, fixture *releaseResolverFixture,
	claim provider.OperationRecord, effect boundControlEffect, participant string) {
	t.Helper()
	claimID, _ := claim.Receipt().OperationId.Value()
	for range 2 {
		disposition, ref, err := owner.observeControlEffect(t.Context(), participant, effect, claim)
		if err != nil || disposition != controlEffectApplied || ref == "" {
			t.Fatalf("effect readback: %q, %q, %v", disposition, ref, err)
		}
		scope := store.records[ref].AdmissionContext()
		if scope.ParentOperationID == nil || *scope.ParentOperationID != claimID || scope.ActorID != claim.AdmissionContext().ActorID {
			t.Fatal("world operation lost its effect claim or actor")
		}
	}
	if fixture.admitted != 1 || fixture.fresh != 1 {
		t.Fatalf("world admission count %d, execution revalidation count %d", fixture.admitted, fixture.fresh)
	}
}
