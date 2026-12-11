package control

import (
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestRuntimeControlContinuationBindsTheRealizedPredecessor(t *testing.T) {
	checkControlContinuationBindsTheRealizedPredecessor(t, false)
}

func TestRuntimeControlContinuationKeepsParentWithheldUntilRequiredEffectsComplete(t *testing.T) {
	checkControlContinuationBindsTheRealizedPredecessor(t, true)
}

func checkControlContinuationBindsTheRealizedPredecessor(t *testing.T, required bool) {
	t.Helper()
	owner, store, plan := plannerRuntimeSource(t, releaseFixtureSource)
	fixture, command := prepareReleaseFixture(t, owner, plan)
	installReleaseFixture(t, owner, store, fixture)
	const participant = "participants.student"
	actor := policyTestIdentity{startupIdentity("teacher"), participant, "teacher"}
	evaluation := installPredecessorEvaluation(t, owner, store, actor, command, required)
	outcomes, err := owner.DispatchParticipantControlEffects(t.Context(), actor, participant)
	if err != nil || len(outcomes) != 2 || outcomes[0].Disposition != controlEffectApplied || outcomes[1].Disposition != policyUnsupported {
		t.Fatalf("drain did not schedule the dependent effect after the exact world result: %+v, %v", outcomes, err)
	}
	histories, _ := store.snapshot.Snapshot.ParticipantControlEvaluationHistory.Value()
	history := histories[participant]
	reopened, _, err := owner.readVerifiedControlHistory(t.Context(), participant, history, store.records)
	if err != nil || len(reopened) != 2 || reopened[1].Continuation == nil || reopened[1].Continuation.SourceID != evaluation.id ||
		len(reopened[1].Effects.Outcomes) != 1 {
		t.Fatalf("continuation lost its committed predecessor proof: %v", err)
	}
	if required {
		plan, err := transportObject(reopened[1].row["effect_plan"])
		if err != nil || plan["parent_disposition"] != policyWithhold {
			t.Fatalf("an incomplete required effect released its parent: %v", err)
		}
	}
	checkLivePredecessorProof(t, owner, store, reopened[0], reopened[1].Effects.Outcomes)
	checkPredecessorProofReadback(t, owner, store, actor, history, outcomes, fixture)
}

func checkLivePredecessorProof(t *testing.T, owner *runtimeOwner, store *startupStore, source controlEvaluation, outcomes []json.RawMessage) {
	t.Helper()
	request := controlWitnessObject(t, source.request.Document())
	scope, err := controlContinuationCurrent(store.snapshot, controlChild(request, keyContext))
	if err != nil {
		t.Fatal(err)
	}
	request[keyContext] = scope
	document, err := transportObject(json.RawMessage(marshalControlWitness(request)))
	if err != nil {
		t.Fatal(err)
	}
	stage := controlStageCut{document: document, origin: source.origin}
	effect, err := transportObject(source.Effects.Requests[0])
	if err != nil {
		t.Fatal(err)
	}
	rows := []controlStageOutput{{result: map[string]any{keyPayload: effect}}}
	if err := owner.loadLivePriorControlEffects(t.Context(), store.snapshot.Snapshot, &stage, rows); err != nil ||
		stage.priorEffects == nil || !sameWire(json.RawMessage(stage.priorEffects.outcomes[controlText(effect, keyEffectID)]), outcomes[0]) {
		t.Fatalf("matching later cut lost the source realization: %v", err)
	}
	checkLaterPredecessorProof(t, owner, store, source, document, outcomes)
	effect["originating_principal_ref"] = "another-controller"
	if err := owner.loadLivePriorControlEffects(t.Context(), store.snapshot.Snapshot, &stage, rows); err == nil {
		t.Fatal("an unrelated controller reused the committed realization")
	}
}

func checkLaterPredecessorProof(t *testing.T, owner *runtimeOwner, store *startupStore, source controlEvaluation,
	requestDocument map[string]any, outcomes []json.RawMessage) {
	t.Helper()
	requestContext := controlChild(requestDocument, keyContext)
	requestContext["attempt"] = json.Number("2")
	applicability := controlChild(requestDocument, "applicability")
	digest, err := commitmentOf(requestContext)
	if err != nil {
		t.Fatal(err)
	}
	applicability[keyContextDigest] = digest
	request, err := admission.AdmitFragment(owner.validator, admission.ParticipantControlRequest, requestDocument, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	next := source
	next.request, next.Effects.Outcomes = request, outcomes
	known := map[string]controlEvaluation{source.ID: source}
	proof, err := readPriorControlEffectProof(next, known, store.records)
	if err != nil || len(proof.outcomes) != 1 || !sameWire(json.RawMessage(proof.outcomes["effect-1"]), outcomes[0]) {
		t.Fatalf("retained later evaluation could not verify its prior realization: %v", err)
	}
}

func installPredecessorEvaluation(t *testing.T, owner *runtimeOwner, store *startupStore, actor policyTestIdentity,
	command binding.InjectTriggerRequestV1, required bool) controlV2Record {
	t.Helper()
	document, cut := continuationSourceFixture(t, owner, store, actor, false)
	requestDoc := controlChild(document, keyRequest)
	effects := addDependentControlEffect(t, document, worldEffectTarget(t, command, actor.participant))
	if required {
		results := controlIndexedRows(document["results"], keySlotID)
		controlChild(results["rule"], keyPayload)[keyDisposition] = policyPermit
		for _, effect := range effects {
			effect[keyPhase], effect["allowed_parent_dispositions"] = controlRequiredPredecessor, []any{}
		}
	}
	request, err := admission.AdmitFragment(owner.validator, admission.ParticipantControlRequest, requestDoc, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	stage := controlStageCut{document: requestDoc, request: request, support: controlList(document[keySupport]),
		required: controlStringSet(controlChild(requestDoc, "applicability")["required_slot_ids"])}
	built, err := buildControlV2(stage, cut, continuationFixtureStages(document), policyPermit)
	if err != nil {
		t.Fatal(err)
	}
	witness := controlStageWitness(t, built, cut)
	bindPredecessorAuthority(t, &witness.snapshot, effects, controlChild(requestDoc, keyContext))
	resolver := &controlWorldEffectResolver{request: command}
	resolver.witness = witness
	owner.participantControl = &participantControlInstallation{input: ControlInstallation{ResolverV2: resolver}}
	installContinuationOrigin(t, store, cut.Record, actor.participant, built.id, built.document)
	return built
}

func addDependentControlEffect(t *testing.T, document, target map[string]any) []map[string]any {
	t.Helper()
	const auditSlot = "audit-slot"
	results := controlIndexedRows(document["results"], keySlotID)
	first := controlChild(results[auditSlot], keyPayload)
	second, err := transportObject(json.RawMessage(marshalControlWitness(first)))
	if err != nil {
		t.Fatal(err)
	}
	first["target"] = target
	second[keyEffectID], second["predecessor_effect_ids"] = "effect-dependent", []any{first[keyEffectID]}
	controlChild(second, "key")["slot"] = "dependent"
	appendDependentEffectStage(t, document, second)
	return []map[string]any{first, second}
}

func appendDependentEffectStage(t *testing.T, document, effect map[string]any) {
	t.Helper()
	const oldSlot, newSlot = "audit-slot", "dependent-audit"
	request := controlChild(document, keyRequest)
	selection, applicability := controlChild(request, "selection"), controlChild(request, "applicability")
	slot := clonePredecessorFixtureRow(t, controlIndexedRows(selection["slots"], keySlotID)[oldSlot])
	slot[keySlotID] = newSlot
	selection["slots"] = append(controlList(selection["slots"]), slot)
	applicability["applicable_slot_ids"] = append(controlList(applicability["applicable_slot_ids"]), newSlot)
	digest, err := commitmentOf(selection)
	if err != nil {
		t.Fatal(err)
	}
	applicability["selection_digest"] = digest
	call := clonePredecessorFixtureRow(t, controlIndexedRows(document["invocations"], keyInvocationID)["invoke-audit"])
	call[keyInvocationID], call["requested_slot_ids"] = "invoke-dependent", []any{newSlot}
	digest, err = commitmentOf(call)
	if err != nil {
		t.Fatal(err)
	}
	result := clonePredecessorFixtureRow(t, controlIndexedRows(document["results"], keySlotID)[oldSlot])
	result[keySlotID], result[keyResultID], result["invocation_digest"], result[keyPayload] = newSlot, "result-dependent", digest, effect
	document["invocations"] = append(controlList(document["invocations"]), call)
	document["results"] = append(controlList(document["results"]), result)
}

func clonePredecessorFixtureRow(t *testing.T, row map[string]any) map[string]any {
	t.Helper()
	out, err := transportObject(json.RawMessage(marshalControlWitness(row)))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func bindPredecessorAuthority(t *testing.T, witness *admission.ControlResolutionSnapshot, effects []map[string]any, scope map[string]any) {
	t.Helper()
	witness.AuthorizedEffects = map[string][]byte{}
	for _, effect := range effects {
		digest, err := controlEffectContentDigest(effect)
		if err != nil {
			t.Fatal(err)
		}
		witness.AuthorizedEffects[digest] = marshalControlWitness(scope)
	}
	target := controlChild(effects[0], "target")
	delivery := controlChild(target, "delivery_ref")
	witness.InjectOwners = map[string]admission.ControlInjectOwner{controlText(delivery, keyReference): {
		Digest: controlText(delivery, keyDigest), Coordinates: marshalControlWitness(target), AudienceScopeRef: controlText(scope, "audience_ref"),
	}}
}

func checkPredecessorProofReadback(t *testing.T, owner *runtimeOwner, store *startupStore, actor policyTestIdentity, history []map[string]json.RawMessage,
	outcomes []EffectRealization, fixture *releaseResolverFixture) {
	t.Helper()
	revision := store.snapshot.Revision
	replay, err := owner.DispatchParticipantControlEffects(t.Context(), actor, actor.participant)
	if err != nil || len(replay) != 2 || replay[0].ReceiptRef != outcomes[0].ReceiptRef || fixture.admitted != 1 || store.snapshot.Revision != revision {
		t.Fatalf("effect replay reexecuted an applied predecessor: %+v, %v", replay, err)
	}
	claimID := store.records[outcomes[0].ReceiptRef].AdmissionContext().ParentOperationID
	if claimID == nil {
		t.Fatal("applied world outcome lost its effect claim")
	}
	delete(store.records, *claimID)
	if _, _, err := owner.readVerifiedControlHistory(t.Context(), actor.participant, history, store.records); err == nil {
		t.Fatal("reopened continuation without the exact predecessor claim")
	}
}
