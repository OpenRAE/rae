package control

import (
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestRuntimeCrossingContainsExactOpacityProfile(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant, episode, audience = "participant.behavior.red-agent", "ep-blue-002", "audience:red-operator"
	identity := crossingIdentity{startupIdentity("operator"), []ParticipantAudienceBinding{{participant, audience}}}
	initializeParticipantProjectionEpisode(t, owner, identity, participant, episode)
	owner.target.manifest = crossingManifest(t, "participant_egress_projection", "participant_transformation", "participant_directed_inject_delivery")
	var document map[string]any
	readMaterializationFixture(t, "../../contract/admission/testdata/participant-opacity-runtime-reference.json", &document)
	support, err := admission.AdmitFragment(owner.validator, admission.OpacitySupport, document, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	resolver := &crossingFixture{policy: transformationTestPolicy(t, owner), opacity: []admission.Fragment{support}}
	owner.crossing = resolver
	var view binding.ParticipantStatusViewV1
	loadInjectFixture(t, "participant-status-view-v1/valid/running-episode.json", &view)
	if fieldErr := setField(&view.ParticipantAddress, participant); fieldErr != nil {
		t.Fatal(fieldErr)
	}
	if fieldErr := setField(&view.SourceSnapshotRef, "runtime.snapshot.revision.13"); fieldErr != nil {
		t.Fatal(fieldErr)
	}
	evidence := &CrossingEvidence{AudienceScopeRef: audience, AuthorizationScope: "scope:red",
		ProvenanceRefs: []string{"provenance:crossing-review"}, EvidenceRefs: []string{"evidence:crossing-review"},
		RequiredEvidenceRefs: []string{"requirement:crossing-review"}, ObjectMarkingRefs: []string{"marking:red"},
		LossAndLimitations: []string{"limitation:bounded-reference-runtime"}}
	result, err := owner.DeliverParticipantDirectedView(t.Context(), identity, participant, view, evidence, "opaque-view")
	category, _ := fault.CategoryOf(err)
	if result.ViewId.Present() || category != fault.Authorization || store.snapshot.Revision != 14 {
		t.Fatalf("expected a retained refusal, got %v at revision %d", err, store.snapshot.Revision)
	}
	histories, _ := store.snapshot.Snapshot.ParticipantCrossingHistory.Value()
	rows := histories[participant]
	if len(rows) != 3 {
		t.Fatalf("crossing history length = %d", len(rows))
	}
	decisionEnvelope, err := transportObject(rows[1])
	if err != nil {
		t.Fatal(err)
	}
	decision, _ := decisionEnvelope["occurrence"].(map[string]any)
	if decision["reason_code"] != "participant-opacity-contained" || decision["opacity_enforcement"] == nil {
		t.Fatal("decision lacks the contained outcome and exact binding")
	}
	if err := owner.validateRestoredCrossings(t.Context(), store.snapshot.Snapshot, store.records); err != nil {
		t.Fatalf("restart refused the exact supported profile: %v", err)
	}
	resolver.opacity = nil
	if err := owner.validateRestoredCrossings(t.Context(), store.snapshot.Snapshot, store.records); err == nil {
		t.Fatal("restart admitted a binding without trusted support")
	}
}
