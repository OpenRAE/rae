package control

import (
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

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
