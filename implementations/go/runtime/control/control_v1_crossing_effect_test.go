package control

import (
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestRuntimeControlV1WithholdsTheExactCrossingForAMandatoryEffect(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant = "participants.student"
	actor := policyTestIdentity{startupIdentity("teacher"), participant, "teacher"}
	evaluation, resolver := installV1EffectEvaluation(t, owner, store, actor)
	document, err := transportObject(json.RawMessage(marshalControlWitness(evaluation.row)))
	if err != nil {
		t.Fatal(err)
	}
	request := controlChild(document, keyRequest)
	context := controlChild(request, keyContext)
	var decision binding.ParticipantCrossingOccurrenceV1
	readMaterializationFixture(t, "../../contract/admission/testdata/control-resolution-crossing.json", &decision)
	cut := CrossingCut{Decision: &decision}
	resolution := controlV1CrossingEffectResolution(t, owner, document, evaluation.request)
	results := controlIndexedRows(document["results"], keySlotID)
	rule := results["rule"]
	effect := controlChild(rule, keyPayload)
	for _, disposition := range []string{policyWithhold, policyDeny} {
		t.Run(disposition, func(t *testing.T) {
			effect["target"] = map[string]any{keyKind: disposition, keySubject: context[keySubject], "crossing_decision": context["crossing"]}
			setV1CrossingEffectAuthority(t, resolver, document, effect, context)
			admitted, err := owner.admitLiveControlV1(t.Context(), resolver, cut, resolution, request, context, []map[string]any{results["fact"], rule})
			if err != nil || admitted.disposition != disposition {
				t.Fatalf("mandatory effect did not refuse its crossing: %q, %v", admitted.disposition, err)
			}
			controlChild(effect, "target")["crossing_decision"] = witnessReference("crossing", "another-crossing", controlWitnessDigest)
			if decision := liveControlV1ParentDisposition(request, []map[string]any{rule}); decision != "" {
				t.Fatalf("effect on another crossing changed this parent: %q", decision)
			}
		})
	}
}

func controlV1CrossingEffectResolution(t *testing.T, owner *runtimeOwner, document map[string]any, request admission.Fragment) ControlResolution {
	t.Helper()
	gate := controlChild(document, "composition")["incumbent_gate_evidence"]
	evidence, err := admission.AdmitFragment(owner.validator, admission.ControlArtifactReference, gate, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	resolution := ControlResolution{Request: request, IncumbentGateDisposition: policyPermit, IncumbentGateEvidence: evidence}
	for _, row := range controlList(document[keySupport]) {
		value, admitErr := admission.AdmitFragment(owner.validator, admission.ParticipantControlSupport, row, snapshotLimits())
		if admitErr != nil {
			t.Fatal(admitErr)
		}
		resolution.Support = append(resolution.Support, value)
	}
	return resolution
}

func setV1CrossingEffectAuthority(t *testing.T, resolver *controlStageFixture, document, effect, context map[string]any) {
	t.Helper()
	digest, err := controlEffectContentDigest(effect)
	if err != nil {
		t.Fatal(err)
	}
	resolver.witness.snapshot.ResolvedResults = stageWitnessIndex(document["results"], keyResultID)
	resolver.witness.snapshot.AuthorizedEffects = map[string][]byte{digest: marshalControlWitness(context)}
}
