package control

import (
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeControlWorldDeliveryRecoversAfterWorldRelease(t *testing.T) {
	owner, store, plan := participantDeliveryPlannerFixture(t)
	actor := crossingIdentity{startupIdentity("operator"), []ParticipantAudienceBinding{{directedParticipant, directedAudience}}}
	world, command := prepareDirectedReleaseFixture(t, owner, plan)
	application, spec, resolver := installScheduledDeliveryFixture(t, owner, store, plan, actor, "world-operation-placeholder")
	installReleaseFixture(t, owner, store, world)
	effect := deliveryEffectApplication(t, application)
	effect.operation.InjectRequest, effect.v2 = &command, true
	effect.target = worldEffectTarget(t, command, directedParticipant)
	episode, _ := application.EpisodeId.Value()
	address, _ := application.DeliveryAddress.Value()
	digest, _ := application.DeliveryDigest.Value()
	effect.target[keyEpisodeID], effect.target["delivery_ref"] = episode, witnessReference("inject-delivery", address, digest)
	claim := claimWorldDeliveryEffect(t, owner, store, actor, effect)
	if !owner.controlEffectMatches(t.Context(), effect, controlEffectPrincipal(claim.AdmissionContext(), directedParticipant, "")) {
		t.Fatal("declared delivery did not match the v2 world request")
	}

	id, _ := claim.Receipt().OperationId.Value()
	principal := controlEffectPrincipal(claim.AdmissionContext(), directedParticipant, id)
	worldReceipt, err := owner.SubmitInject(t.Context(), principal, command)
	if err != nil {
		t.Fatal(err)
	}
	worldID, _ := worldReceipt.OperationId.Value()
	fillDirectedCrossingFixture(t, owner, store.snapshot, episode, spec, resolver)
	checkControlWorldDeliveryStop(t, owner, store, effect, claim)
	checkControlWorldDeliveryResume(t, owner, store, effect, claim, worldID, resolver)
	if world.admitted != 1 {
		t.Fatalf("the world owner received %d releases, want 1", world.admitted)
	}
}

func checkControlWorldDeliveryStop(t *testing.T, owner *runtimeOwner, store *startupStore, effect boundControlEffect, claim provider.OperationRecord) {
	t.Helper()
	store.stopped = true
	before := store.snapshot.Revision
	disposition, id, err := owner.observeControlEffect(t.Context(), directedParticipant, effect, claim)
	store.stopped = false
	if err != nil || disposition != stateIndeterminate || id != "" || store.snapshot.Revision != before {
		t.Fatalf("a stopped delivery was treated as applied or terminal: %q, %q, %v", disposition, id, err)
	}
}

//nolint:ireturn // Only a sealed retained operation can own this effect.
func claimWorldDeliveryEffect(t *testing.T, owner *runtimeOwner, store *startupStore, actor Identity, effect boundControlEffect) provider.OperationRecord {
	t.Helper()
	origin, err := owner.controlCandidate(actor, directedParticipant, map[string]any{"fixture": "world-delivery-origin"}, nil, "world-delivery-origin", store.snapshot)
	if err != nil {
		t.Fatal(err)
	}
	originID, _ := origin.Receipt().OperationId.Value()
	store.records[originID] = origin
	intent := pendingControlEffect{document: map[string]any{"target": effect.target}, key: controlWitnessDigest}
	claim, fresh, err := owner.claimControlEffect(t.Context(), origin, intent, &effect)
	if err != nil || !fresh {
		t.Fatalf("claim world and delivery effect: %v", err)
	}
	return claim
}

func checkControlWorldDeliveryResume(t *testing.T, owner *runtimeOwner, store *startupStore, effect boundControlEffect,
	claim provider.OperationRecord, worldID string, resolver *directedDeliveryFixture) {
	t.Helper()
	before := store.snapshot.Revision
	resolved := resolver.calls
	disposition, id, err := owner.observeControlEffect(t.Context(), directedParticipant, effect, claim)
	if err != nil || disposition != controlEffectApplied || id == "" || id == worldID || store.snapshot.Revision != before+1 {
		t.Fatalf("world result did not resume its pending delivery: %q, %q, %v", disposition, id, err)
	}
	for range 2 {
		disposition, replayID, err := owner.observeControlEffect(t.Context(), directedParticipant, effect, claim)
		if err != nil || disposition != controlEffectApplied || id != replayID || resolver.calls != resolved+1 ||
			store.snapshot.Revision != before+1 {
			t.Fatalf("replay did not use both retained owners: %q, %q, %v", disposition, replayID, err)
		}
	}
	application := *effect.operation.InjectApplication
	if err := setField(&application.DeliveryAddress, "unrelated-delivery"); err != nil {
		t.Fatal(err)
	}
	changed := effect
	changed.operation.InjectApplication = &application
	if disposition, _, err := owner.observeControlEffect(t.Context(), directedParticipant, changed, claim); err == nil || disposition == controlEffectApplied {
		t.Fatalf("a changed application reused another delivery: %q, %v", disposition, err)
	}
	checkControlWorldDeliveryRequiresContent(t, owner, store, effect, claim, id)
}

func checkControlWorldDeliveryRequiresContent(t *testing.T, owner *runtimeOwner, store *startupStore, effect boundControlEffect,
	claim provider.OperationRecord, id string) {
	t.Helper()
	data := provider.OperationData(store.records[id])
	data.ParticipantResult = nil
	store.records[id] = sealParentEffectRecord(t, data)
	revision := store.snapshot.Revision
	disposition, observed, err := owner.observeControlEffect(t.Context(), directedParticipant, effect, claim)
	if err != nil || disposition != stateIndeterminate || observed != id || store.snapshot.Revision != revision {
		t.Fatalf("world effect treated delivery without content as applied: %q, %v", disposition, err)
	}
}
