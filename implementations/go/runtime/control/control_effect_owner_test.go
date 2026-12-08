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
	checkControlWorldStageResult(t, owner, evaluation, effect.document, changed)
	checkWorldEffectDispatch(t, owner, store, fixture, evaluation, effect, participant)
}

type advancingControlEffectResolver struct {
	*controlWorldEffectResolver

	store *startupStore
}

func (f advancingControlEffectResolver) EffectOperation(ctx context.Context, effect admission.Fragment, witness admission.ControlResolutionContext) (*EffectOperation, error) {
	operation, err := f.controlWorldEffectResolver.EffectOperation(ctx, effect, witness)
	if err != nil {
		return nil, err
	}
	f.store.snapshot.Revision++
	return operation, nil
}

func TestRuntimeControlEffectRefusesAProviderResponseFromAnEarlierCut(t *testing.T) {
	t.Run("without a claim", func(t *testing.T) { checkStaleControlEffectResponse(t, false) })
	t.Run("with an unsettled claim", func(t *testing.T) { checkStaleControlEffectResponse(t, true) })
}

func checkStaleControlEffectResponse(t *testing.T, preclaimed bool) {
	t.Helper()
	owner, store, plan := plannerRuntimeSource(t, releaseFixtureSource)
	fixture, command := prepareReleaseFixture(t, owner, plan)
	installReleaseFixture(t, owner, store, fixture)
	const participant = "participants.student"
	actor := policyTestIdentity{startupIdentity("teacher"), participant, "teacher"}
	evaluation, effect := worldEffectFixture(t, owner, store, actor, command)
	if preclaimed {
		if _, fresh, err := owner.claimControlEffect(t.Context(), evaluation.origin, effect, nil); err != nil || !fresh {
			t.Fatalf("retain the original effect claim: %v", err)
		}
	}
	resolver := &controlWorldEffectResolver{request: command}
	evaluation.resolver = advancingControlEffectResolver{resolver, store}
	before, records := store.snapshot.Revision, len(store.records)
	outcome, err := owner.dispatchPendingControlEffect(t.Context(), participant, evaluation, effect, nil)
	if err != nil || outcome.Disposition != policyUnsupported || resolver.calls != 1 ||
		store.snapshot.Revision != before+1 || len(store.records) != records || fixture.admitted != 0 {
		t.Fatalf("stale response ended as %q with revision %d, %d claims and %d dispatches: %v",
			outcome.Disposition, store.snapshot.Revision, len(store.records)-records, fixture.admitted, err)
	}
	evaluation.resolver = resolver
	outcome, err = owner.dispatchPendingControlEffect(t.Context(), participant, evaluation, effect, nil)
	if err != nil || outcome.Disposition != controlEffectApplied || resolver.calls != 2 || fixture.admitted != 1 {
		t.Fatalf("a fresh response could not dispatch the effect once: %q, %v", outcome.Disposition, err)
	}
}

func checkControlWorldStageResult(t *testing.T, owner *runtimeOwner, evaluation controlEvaluation, exact, foreign map[string]any) {
	t.Helper()
	stage, resolver, _ := controlStageReference(t, owner, "later-phase-denial")
	stage.origin, stage.request = evaluation.origin, evaluation.request
	world, _ := evaluation.resolver.(*controlWorldEffectResolver)
	world.projection = resolver.projection
	stage.installed.ResolverV2 = world
	const slot = "audit-slot"
	for _, test := range []struct {
		document map[string]any
		reason   string
	}{{exact, ""}, {foreign, policyUnsupported}} {
		resolver.results[slot][keyPayload] = test.document
		call, ready, err := owner.controlStageInvocation(t.Context(), &stage, slot)
		if err != nil || !ready {
			t.Fatalf("prepare world stage: %v", err)
		}
		result, reason := owner.resolveControlStage(t.Context(), &stage, call, slot, ready)
		if reason != test.reason || (result != nil) != (test.reason == "") {
			t.Fatalf("world stage resolution %q, want %q", reason, test.reason)
		}
	}
	// The resolver's earlier direct bind and the stage each check the carrier.
	if world.calls != 3 {
		t.Fatalf("world stage did not check both carriers, calls %d", world.calls)
	}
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
	resolver, _ := evaluation.resolver.(*controlWorldEffectResolver)
	calls := resolver.calls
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
	if err != nil || replay.ReceiptRef != first.ReceiptRef || fixture.admitted != 1 || resolver.calls != calls+1 || store.snapshot.Revision != revision {
		t.Fatalf("effect replay used the resolver or changed the retained outcome: %+v, %v", replay, err)
	}
}
