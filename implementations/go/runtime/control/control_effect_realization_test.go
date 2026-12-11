package control

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeControlV1RealizationReopensWithItsClaim(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant = "participants.student"
	actor := policyTestIdentity{startupIdentity("teacher"), participant, "teacher"}
	evaluation, resolver := installV1EffectEvaluation(t, owner, store, actor)
	requests, err := orderedControlEffects(controlEvaluationRequests(evaluation))
	if err != nil || len(requests) != 1 {
		t.Fatalf("load original effect: %v", err)
	}
	intent := requests[0]
	claim, fresh, err := owner.claimControlEffect(t.Context(), evaluation.origin, intent, nil)
	if err != nil || !fresh {
		t.Fatalf("claim effect: %v", err)
	}
	claimID, _ := claim.Receipt().OperationId.Value()
	outcome := checkV1RealizationReceipt(t, owner, resolver, claim, intent, claimID)
	before := store.snapshot.Revision
	if err := owner.retainControlEffectOutcome(t.Context(), participant, evaluation, claim, outcome); err != nil {
		t.Fatalf("commit authenticated realization: %v", err)
	}
	checkV1RealizationReadback(t, owner, store, participant, claimID, before+1)
}

func installV1EffectEvaluation(t *testing.T, owner *runtimeOwner, store *startupStore, actor policyTestIdentity) (controlEvaluation, *controlStageFixture) {
	t.Helper()
	var raw json.RawMessage
	readMaterializationFixture(t, "../../contract/admission/testdata/control-resolution-v1.json", &raw)
	document, err := transportObject(raw)
	if err != nil {
		t.Fatal(err)
	}
	requestDocument := controlChild(document, keyRequest)
	request, err := admission.AdmitFragment(owner.validator, admission.ParticipantControlRequest, requestDocument, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	origin, err := owner.controlCandidate(actor, actor.participant, requestDocument, nil, "v1-effect-origin", store.snapshot)
	if err != nil {
		t.Fatal(err)
	}
	var row map[string]json.RawMessage
	var evaluation controlEvaluation
	if err := json.Unmarshal(raw, &row); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &evaluation); err != nil {
		t.Fatal(err)
	}
	installContinuationOrigin(t, store, origin, actor.participant, evaluation.ID, document)
	operation, _ := origin.Receipt().OperationId.Value()
	var crossing binding.ParticipantCrossingOccurrenceV1
	readMaterializationFixture(t, "../../contract/admission/testdata/control-resolution-crossing.json", &crossing)
	resolver := &controlStageFixture{witness: v1EffectWitness(t, document, crossing)}
	owner.participantControl = &participantControlInstallation{input: ControlInstallation{Resolver: resolver}}
	evaluation.origin, evaluation.resolver, evaluation.request, evaluation.row = store.records[operation], resolver, request, row
	return evaluation, resolver
}

func v1EffectWitness(t *testing.T, document map[string]any, crossing binding.ParticipantCrossingOccurrenceV1) liveControlWitness {
	t.Helper()
	witness := controlStageWitness(t, controlV2Record{document: document}, CrossingCut{Decision: &crossing})
	request := controlChild(document, keyRequest)
	snapshot := &witness.snapshot
	snapshot.IncumbentGateEvidence = marshalControlWitness(controlChild(document, "composition")["incumbent_gate_evidence"])
	snapshot.EffectiveSupport = stageWitnessIndex(document[keySupport], keyInstanceID)
	snapshot.ResolvedResults = stageWitnessIndex(document["results"], keyResultID)
	effect := controlChild(controlIndexedRows(document["results"], keyResultID)["result-rule"], keyPayload)
	digest, err := controlEffectContentDigest(effect)
	if err != nil {
		t.Fatal(err)
	}
	snapshot.AuthorizedEffects = map[string][]byte{digest: marshalControlWitness(request[keyContext])}
	target := controlChild(effect, "target")
	if delivery := controlChild(target, "delivery_ref"); delivery != nil {
		snapshot.InjectOwners = map[string]admission.ControlInjectOwner{controlText(delivery, keyReference): {
			Digest: controlText(delivery, keyDigest), Coordinates: marshalControlWitness(target),
			AudienceScopeRef: controlText(controlChild(request, keyContext), "audience_ref"),
		}}
	}
	return witness
}

func checkV1RealizationReceipt(t *testing.T, owner *runtimeOwner, resolver *controlStageFixture, claim provider.OperationRecord,
	intent pendingControlEffect, claimID string) EffectRealization {
	t.Helper()
	unrelated, err := owner.controlEffectRealization(intent, controlEffectApplied, "unrelated-receipt")
	if err != nil {
		t.Fatal(err)
	}
	if _, authorityErr := controlV1RealizationAuthority(resolver.witness, claim, marshalControlWitness(unrelated.Binding.Document())); !errors.Is(authorityErr, provider.ErrConflict) {
		t.Fatalf("accepted an unrelated receipt: %v", authorityErr)
	}
	outcome, err := owner.controlEffectRealization(intent, controlEffectApplied, claimID)
	if err != nil {
		t.Fatal(err)
	}
	return outcome
}

func checkV1RealizationReadback(t *testing.T, owner *runtimeOwner, store *startupStore, participant, claimID string, revision int64) {
	t.Helper()
	histories, _ := store.snapshot.Snapshot.ParticipantControlEvaluationHistory.Value()
	history := histories[participant]
	if len(history) != 2 || store.snapshot.Revision != revision {
		t.Fatal("applied effect did not commit exactly one realization")
	}
	evaluations, _, err := owner.readVerifiedControlHistory(t.Context(), participant, history, store.records)
	if err != nil || len(evaluations) != 2 || len(evaluations[1].Realizations) != 1 {
		t.Fatalf("read the committed realization: %v", err)
	}
	outcomes, err := owner.retainedControlEffects(t.Context(), participant, history, store.records)
	if err != nil || len(outcomes) != 1 || outcomes[0].ReceiptRef != claimID || outcomes[0].Disposition != controlEffectApplied {
		t.Fatalf("retained outcome did not use its claim: %+v, %v", outcomes, err)
	}
	delete(store.records, claimID)
	if _, _, err := owner.readVerifiedControlHistory(t.Context(), participant, history, store.records); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("reopened realization without its claim: %v", err)
	}
}
