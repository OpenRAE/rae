package control

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type controlWorldEffectResolver struct {
	controlStageFixture

	request binding.InjectTriggerRequestV1
	calls   int
}

func (f *controlWorldEffectResolver) EffectOperation(_ context.Context, effect admission.Fragment, _ admission.ControlResolutionContext) (*EffectOperation, error) {
	f.calls++
	doc, _ := effect.Document().(map[string]any)
	if controlChild(doc, "target")[keyKind] != string(InjectEffect) {
		return nil, provider.ErrConflict
	}
	return &EffectOperation{Kind: InjectEffect, InjectRequest: &f.request}, nil
}

func TestRuntimeControlWorldEffectRequiresExactOwnerRequest(t *testing.T) {
	owner, store, plan := plannerRuntimeSource(t, releaseFixtureSource)
	fixture, command := prepareReleaseFixture(t, owner, plan)
	installReleaseFixture(t, owner, store, fixture)
	const participant = "participants.student"
	actor := policyTestIdentity{startupIdentity("teacher"), participant, "teacher"}
	evaluation, effect := worldEffectFixture(t, owner, store, actor, command)

	changed := maps.Clone(effect.document)
	changedTarget := maps.Clone(controlChild(effect.document, "target"))
	changedTarget["event_ref"] = "events.unrelated"
	changed["target"] = changedTarget
	if _, err := owner.bindControlEffect(t.Context(), evaluation, participant, changed); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("mapped a different scheduled event: %v", err)
	}
	checkWorldEffectDispatch(t, owner, store, fixture, evaluation, effect, participant)
}

func worldEffectFixture(t *testing.T, owner *runtimeOwner, store *startupStore, actor policyTestIdentity,
	command binding.InjectTriggerRequestV1) (controlEvaluation, pendingControlEffect) {
	t.Helper()
	document, cut := continuationSourceFixture(t, owner, store, actor, false)
	request, err := admission.AdmitFragment(owner.validator, admission.ParticipantControlRequest, controlChild(document, keyRequest), snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	effect := controlChild(controlIndexedRows(document["results"], keySlotID)["audit-slot"], keyPayload)
	effect["target"] = worldEffectTarget(t, command, actor.participant)
	pending, err := orderedControlEffects([]json.RawMessage{marshalControlWitness(effect)})
	if err != nil || len(pending) != 1 {
		t.Fatalf("prepare world effect: %v", err)
	}
	operation, _ := cut.Record.Receipt().OperationId.Value()
	store.records[operation] = cut.Record
	return controlEvaluation{Version: controlEvaluationV2Wire, origin: cut.Record, request: request,
		resolver: &controlWorldEffectResolver{request: command}}, pending[0]
}

func worldEffectTarget(t *testing.T, command binding.InjectTriggerRequestV1, participant string) map[string]any {
	t.Helper()
	request, err := transportObject(command)
	if err != nil {
		t.Fatal(err)
	}
	placement := controlChild(request, "placement")
	return map[string]any{keyKind: string(InjectEffect), "world_request": request,
		"inject_ref": request["inject"], "event_ref": placement["event"], "script_ref": placement["script"], "story_ref": placement["story"],
		keyParticipantAddress: participant, keyEpisodeID: "episode-1", "source_item_ref": "source-item", "result_item_ref": "result-item",
		"delivery_ref":   witnessReference("inject-delivery", "delivery-1", controlWitnessDigest),
		"disclosure_ref": witnessReference("disclosure", "disclosure-1", controlWitnessDigest)}
}

func checkWorldEffectDispatch(t *testing.T, owner *runtimeOwner, store *startupStore, fixture *releaseResolverFixture,
	evaluation controlEvaluation, effect pendingControlEffect, participant string) {
	t.Helper()
	first, err := owner.dispatchPendingControlEffect(t.Context(), participant, evaluation, effect, nil)
	if err != nil || first.Disposition != controlEffectApplied || first.ReceiptRef == "" {
		t.Fatalf("bound world effect failed: %+v, %v", first, err)
	}
	ref := store.records[first.ReceiptRef].AdmissionContext().ParentOperationID
	if ref == nil || store.records[*ref].ClaimIdentity().IdempotencyKey != controlEffectPrefix+effect.key {
		t.Fatal("applied world effect lacked its exact durable claim")
	}
	revision := store.snapshot.Revision
	replay, err := owner.dispatchPendingControlEffect(t.Context(), participant, evaluation, effect, nil)
	resolver, _ := evaluation.resolver.(*controlWorldEffectResolver)
	if err != nil || replay.ReceiptRef != first.ReceiptRef || fixture.admitted != 1 || resolver.calls != 2 || store.snapshot.Revision != revision {
		t.Fatalf("effect replay used the resolver or changed the retained outcome: %+v, %v", replay, err)
	}
}
