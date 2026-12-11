package control

import (
	"context"
	"maps"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

type transformedControlPolicy struct {
	transformedActionPolicy

	intent admission.Fragment
}

//nolint:ireturn // Implements the sealed control intent transformation interface.
func (f *transformedControlPolicy) TransformControl(context.Context, CrossingIntent, admission.Fragment, admission.Fragment) (admission.Fragment, error) {
	f.transforms++
	return f.intent, nil
}

func TestRuntimeCrossingAppliesOnlyTheReadmittedControlIntent(t *testing.T) {
	owner, store := emptyOwner(t)
	actor := installLegacyControlFixture(t, owner)
	owner.target.manifest = crossingManifest(t, "participant_ingress_admission", "participant_transformation")
	evidence := &CrossingEvidence{AudienceScopeRef: "audience:controller", AuthorizationScope: "scope:controller",
		ProvenanceRefs: []string{"provenance:crossing-review"}, EvidenceRefs: []string{"evidence:crossing-review"},
		RequiredEvidenceRefs: []string{"requirement:crossing-review"}, ObjectMarkingRefs: []string{"marking:red"},
		LossAndLimitations: []string{"limitation:bounded-proposal"}}
	incumbent := legacyControlIntentFixture(t, owner, proposalKind)
	input := controlWitnessObject(t, incumbent.Document())
	governed := maps.Clone(input)
	governed["client_correlation_id"], governed["payload_ref"] = "proposal-governed", "payload:redacted"
	subject := transformedControlSubject(t, owner, actor, store, input, governed, evidence)
	policy := &transformedControlPolicy{intent: incumbent}
	policy.policy, policy.result = transformationTestPolicy(t, owner), subject
	owner.crossing = policy
	const key = "readmitted-proposal"
	before := store.snapshot.Revision
	if _, err := owner.RecordParticipantControl(t.Context(), actor, actor.participant, incumbent, evidence, key); err == nil || store.snapshot.Revision != before {
		t.Fatalf("mismatched carrier reached participant control: %v", err)
	}
	var err error
	policy.intent, err = admission.AdmitFragment(owner.validator, admission.ParticipantControlIntent, governed, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	checkTransformedControlCommit(t, owner, store, actor, incumbent, evidence, key)
	if policy.transforms != 2 || policy.calls != 4 {
		t.Fatalf("got %d transformations and %d policy calls, want 2 and 4", policy.transforms, policy.calls)
	}
}

//nolint:ireturn // Only an admitted crossing subject can bind the governed carrier.
func transformedControlSubject(t *testing.T, owner *runtimeOwner, actor policyTestIdentity, store *startupStore,
	input, governed map[string]any, evidence *CrossingEvidence) admission.Fragment {
	t.Helper()
	spec, transition, controller, err := owner.selectControlTransition(actor, actor.participant, input)
	if err != nil {
		t.Fatal(err)
	}
	decl := controlDeclaration(spec, controller, transition, controlText(input, keyEpisodeID))
	request := controlRecordRequest{identity: actor, participant: actor.participant, evidence: evidence, baseline: store.snapshot}
	intent, err := owner.controlCrossingIntent(request, decl, governed, transition.Order)
	if err != nil {
		t.Fatal(err)
	}
	return intent.Subject
}

func checkTransformedControlCommit(t *testing.T, owner *runtimeOwner, store *startupStore, actor policyTestIdentity,
	incumbent admission.Fragment, evidence *CrossingEvidence, key string) {
	t.Helper()
	receipt, err := owner.RecordParticipantControl(t.Context(), actor, actor.participant, incumbent, evidence, key)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	state, _ := store.records[id].Status().State.Value()
	crossings, _ := store.snapshot.Snapshot.ParticipantCrossingHistory.Value()
	controls, _ := store.snapshot.Snapshot.ParticipantControlHistory.Value()
	stream, err := readControlHistory(actor.participant, controls[actor.participant])
	if err != nil || len(stream) != 1 || string(state) != stateSucceeded || len(crossings[actor.participant]) != 5 {
		t.Fatalf("transformation failed with state %q and %d retained controls: %v", state, len(stream), err)
	}
	if stream[0].Details["payload_ref"] != "payload:redacted" {
		t.Fatalf("control history did not use the redacted payload: %+v", stream[0].Details)
	}
	revision := store.snapshot.Revision
	replay, err := owner.RecordParticipantControl(t.Context(), actor, actor.participant, incumbent, evidence, key)
	if err != nil || !sameWire(replay, receipt) || store.snapshot.Revision != revision {
		t.Fatalf("replay recomputed the transformation: %v", err)
	}
}
