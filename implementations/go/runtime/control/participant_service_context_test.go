package control

import (
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

func TestParticipantContextTransformationKeepsGeneratedReferencesAtTheSourceCut(t *testing.T) {
	owner, _ := emptyOwner(t)
	const participant, episode = "participants.blue.rl", "episode:blue"
	request := ParticipantContextRequest{ViewRef: "context:latest"}
	document, err := transportObject(owner.contextProjection(participant, 13, request))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	paths := participantRevisionPaths{observation: true, sourceEvidence: true, contentAddressed: true}
	viewID, _ := document["view_id"].(string)
	subject, err := crossingSubjectWithRevisions(owner, contextViewContract, viewID, participant, episode, document, paths)
	if err != nil {
		t.Fatal(err)
	}
	cut := CrossingCut{Intent: CrossingIntent{ParticipantAddress: participant, EpisodeID: episode}, GovernedSubject: subject}
	original := participantProjection{Contract: contextViewContract, Payload: raw, revisionPaths: paths}
	if _, err := owner.checkTransformedView(cut, original, document); err != nil {
		t.Fatalf("the exact transformed content was refused: %v", err)
	}
	layer := controlWitnessFirst(t, document["source_layers"])
	layer["observation_point"] = "runtime.snapshot.revision.12"
	if _, err := owner.checkTransformedView(cut, original, document); err == nil {
		t.Fatal("the view was readmitted with an observation from a different revision")
	}
}

func TestParticipantContextReplaysItsCurrentSourceAfterTheCrossingWrite(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant, episode, audience = "participants.blue.rl", "ep-blue-002", "audience:blue"
	actor := crossingIdentity{startupIdentity("operator"), []ParticipantAudienceBinding{{participant, audience}}}
	initializeParticipantProjectionEpisode(t, owner, actor, participant, episode)
	owner.target.manifest = crossingManifest(t, "participant_egress_projection", "participant_transformation")
	resolver := &participantViewEvidenceFixture{}
	resolver.policy = transformationTestPolicy(t, owner)
	resolver.subjects = map[string]admission.Fragment{}
	owner.crossing = resolver
	service, err := ParticipantServiceFor(owner, nil)
	if err != nil {
		t.Fatal(err)
	}
	scope := ParticipantViewScope{IdempotencyKey: "implicit-context-source"}
	request := ParticipantContextRequest{ViewRef: "context.latest"}
	before := store.snapshot.Revision
	first, source, err := service.ReadContext(t.Context(), actor, participant, request, scope)
	if err != nil || first == nil || source != before || store.snapshot.Revision != before+1 {
		t.Fatalf("read a context anchored to the current source: %d, %v", source, err)
	}
	second, source, err := service.ReadContext(t.Context(), actor, participant, request, scope)
	if err != nil || !sameWire(first, second) || source != before || store.snapshot.Revision != before+1 || resolver.calls != 1 {
		t.Fatalf("the crossing write changed the meaning of its own context read: %d, %v", source, err)
	}
}

func TestParticipantContextCannotNormalizeForeignSourceCoordinates(t *testing.T) {
	owner, _ := emptyOwner(t)
	const participant = "participants.blue.rl"
	paths := participantRevisionPaths{observation: true, sourceEvidence: true}
	for _, test := range []struct {
		name string
		edit func(document, layer map[string]any)
	}{
		{"missing source layer", func(doc, _ map[string]any) { delete(doc, "source_layers") }},
		{"foreign observation", func(doc, _ map[string]any) { doc["observation_point"] = "observation:other" }},
		{"older observation", func(doc, _ map[string]any) { doc["observation_point"] = "runtime.snapshot.revision.12" }},
		{"foreign source", func(_, layer map[string]any) { layer["ref"] = "source:other" }},
		{"older source layer", func(_, layer map[string]any) { layer["ref"] = "runtime.snapshot.revision.12" }},
		{"missing evidence list", func(doc, _ map[string]any) { delete(doc, keyEvidenceRefs) }},
		{"foreign evidence", func(doc, _ map[string]any) { doc[keyEvidenceRefs] = []any{"evidence:other"} }},
		{"older evidence", func(_, layer map[string]any) { layer[keyEvidenceRefs] = []any{"runtime.snapshot.revision.12"} }},
	} {
		t.Run(test.name, func(t *testing.T) {
			document, err := transportObject(owner.contextProjection(participant, 13, ParticipantContextRequest{ViewRef: "context:read"}))
			if err != nil {
				t.Fatal(err)
			}
			test.edit(document, controlWitnessFirst(t, document["source_layers"]))
			if err := normalizeParticipantRevisionPaths(document, paths); err == nil {
				t.Fatal("foreign context evidence acquired the current snapshot identity")
			}
		})
	}
}
