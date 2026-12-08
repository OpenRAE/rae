package control

import (
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeControlDeliveryEffectUsesItsBoundApplication(t *testing.T) {
	owner, store, actor, application, _ := participantScheduledDelivery(t)
	origin, err := owner.controlCandidate(actor, directedParticipant, map[string]any{"fixture": "delivery-origin"}, nil, "delivery-origin", store.snapshot)
	if err != nil {
		t.Fatal(err)
	}
	originID, _ := origin.Receipt().OperationId.Value()
	store.records[originID] = origin
	effect := deliveryEffectApplication(t, application)
	principal := controlEffectPrincipal(origin.AdmissionContext(), directedParticipant, "")
	if !owner.controlEffectMatches(t.Context(), effect, principal) {
		t.Fatal("declared delivery did not match its application")
	}
	effect.target[keyEpisodeID] = "unrelated-episode"
	if owner.controlEffectMatches(t.Context(), effect, principal) {
		t.Fatal("delivery matched an application in another episode")
	}
	effect.target[keyEpisodeID], _ = application.EpisodeId.Value()
	intent := pendingControlEffect{document: map[string]any{"target": effect.target}, key: controlWitnessDigest}
	claim, fresh, err := owner.claimControlEffect(t.Context(), origin, intent, &effect)
	if err != nil || !fresh {
		t.Fatalf("claim a delivery effect: %v", err)
	}
	checkBoundEffectDelivery(t, owner, store, actor, effect, claim)
}

func deliveryEffectApplication(t *testing.T, application binding.ParticipantInjectApplicationV1) boundControlEffect {
	t.Helper()
	doc, err := transportObject(application)
	if err != nil {
		t.Fatal(err)
	}
	return boundControlEffect{
		operation: EffectOperation{Kind: InjectEffect, InjectApplication: &application, CrossingEvidence: &CrossingEvidence{AudienceScopeRef: directedAudience}},
		scope:     map[string]any{"audience_ref": directedAudience},
		target: map[string]any{keyKind: string(InjectEffect), keyParticipantAddress: doc[keyParticipantAddress], keyEpisodeID: doc[keyEpisodeID],
			"delivery_ref": witnessReference("inject-delivery", doc["delivery_address"], controlText(doc, "delivery_digest"))},
	}
}

func checkBoundEffectDelivery(t *testing.T, owner *runtimeOwner, store *startupStore, actor Identity, effect boundControlEffect, claim provider.OperationRecord) {
	t.Helper()
	before := store.snapshot.Revision
	disposition, id, err := owner.observeControlEffect(t.Context(), directedParticipant, effect, claim)
	if err != nil || disposition != controlEffectApplied || id == "" || store.snapshot.Revision != before+1 {
		t.Fatalf("bound delivery was not committed: %q, %q, %v", disposition, id, err)
	}
	payload, err := owner.InjectDelivery(t.Context(), actor, id)
	if err != nil || payload == nil {
		t.Fatalf("owner lacked the verified delivery: %v", err)
	}
	replay, replayID, err := owner.observeControlEffect(t.Context(), directedParticipant, effect, claim)
	if err != nil || replay != disposition || replayID != id || store.snapshot.Revision != before+1 {
		t.Fatalf("delivery ran again after the effect claim: %q, %q, %v", replay, replayID, err)
	}
}
