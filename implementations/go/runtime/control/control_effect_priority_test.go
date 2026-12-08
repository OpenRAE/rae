package control

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

type recordingEffectResolver struct {
	controlStageFixture

	kinds []string
}

func (f *recordingEffectResolver) EffectOperation(_ context.Context, effect admission.Fragment, _ admission.ControlResolutionContext) (*EffectOperation, error) {
	doc, _ := effect.Document().(map[string]any)
	f.kinds = append(f.kinds, controlText(controlChild(doc, "target"), keyKind))
	return nil, invalidCommand()
}

func TestRuntimeControlDispatchPrioritizesAdmittedCancellation(t *testing.T) {
	owner, store, plan := plannerRuntimeSource(t, releaseFixtureSource)
	fixture, command := prepareReleaseFixture(t, owner, plan)
	installReleaseFixture(t, owner, store, fixture)
	const participant = "participants.student"
	actor := policyTestIdentity{startupIdentity("teacher"), participant, "teacher"}
	evaluation, pending := worldEffectFixture(t, owner, store, actor, command)
	resolver := &recordingEffectResolver{}
	first := evaluation
	first.resolver, first.Commit.Status = resolver, controlCommitted
	first.Commit.Dispatchable = []string{pending.request.ID}
	first.Effects.Requests = []json.RawMessage{marshalControlWitness(pending.document)}
	last := prioritizedCancellationEvaluation(t, first, pending.document)
	completed := map[string]EffectRealization{}
	var order []string
	if err := owner.dispatchRetainedControls(t.Context(), participant, []controlEvaluation{first, last}, completed, &order); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(resolver.kinds, []string{string(InterruptEffect), string(InjectEffect)}) || len(order) != 2 || fixture.admitted != 0 {
		t.Fatalf("owned cancellation did not reach the resolver first: %v", resolver.kinds)
	}
}

func TestRuntimeControlDrainKeepsRetainedAndPendingOutcomesInRequestOrder(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant = "participants.student"
	actor := policyTestIdentity{startupIdentity("teacher"), participant, "teacher"}
	_, first := installContinuationSource(t, owner, store, actor, false)
	firstEffect, err := transportObject(first.Effects.Requests[0])
	if err != nil {
		t.Fatal(err)
	}
	secondEffect := clonePredecessorFixtureRow(t, firstEffect)
	secondEffect[keyEffectID] = "effect-later"
	controlChild(secondEffect, "key")["slot"] = "later-audit"
	second := first
	second.Effects.Requests = []json.RawMessage{marshalControlWitness(secondEffect)}
	cancellation := prioritizedCancellationEvaluation(t, first, firstEffect)
	evaluations := []controlEvaluation{first, second, cancellation}
	firstKey := controlDrainTestKey(t, first)
	secondKey := controlDrainTestKey(t, second)
	cancelKey := controlDrainTestKey(t, cancellation)
	settled := map[string]EffectRealization{secondKey: {EffectID: "effect-later", Disposition: controlEffectApplied}}
	checkControlDrainOrder(t, evaluations, settled, firstKey, secondKey, cancelKey)
}

func checkControlDrainOrder(t *testing.T, evaluations []controlEvaluation, settled map[string]EffectRealization, first, later, cancel string) {
	t.Helper()
	positions, err := controlDrainPositions(evaluations, settled)
	if err != nil {
		t.Fatal(err)
	}
	settled[first] = EffectRealization{EffectID: "effect-1", Disposition: policyUnsupported}
	settled[cancel] = EffectRealization{EffectID: "effect-cancel", Disposition: controlEffectApplied}
	got := orderedControlDrainOutcomes(positions, settled, []string{later, cancel, first})
	if len(got) != 3 || got[0].EffectID != "effect-cancel" || got[1].EffectID != "effect-1" || got[2].EffectID != "effect-later" {
		t.Fatal("an already settled effect displaced the earlier unresolved request")
	}
	positions, err = controlDrainPositions(evaluations, settled)
	if err != nil {
		t.Fatal(err)
	}
	got = orderedControlDrainOutcomes(positions, settled, []string{later, cancel, first})
	if len(got) != 3 || got[0].EffectID != "effect-1" || got[1].EffectID != "effect-later" || got[2].EffectID != "effect-cancel" {
		t.Fatal("a settled cancellation displaced the declared request order")
	}
}

func controlDrainTestKey(t *testing.T, evaluation controlEvaluation) string {
	t.Helper()
	ordered, err := orderedControlEffects(evaluation.Effects.Requests)
	if err != nil || len(ordered) != 1 {
		t.Fatalf("expected one effect: %v", err)
	}
	return ordered[0].key
}

func prioritizedCancellationEvaluation(t *testing.T, origin controlEvaluation, template map[string]any) controlEvaluation {
	t.Helper()
	effect := clonePredecessorFixtureRow(t, template)
	effect[keyEffectID] = "effect-cancel"
	controlChild(effect, "key")["slot"] = "interrupt"
	effect["target"] = map[string]any{keyKind: string(InterruptEffect), "operation": string(Cancel), "target_kind": "execution",
		"target_ref": "fixture-action", "expected_revision": "1",
		"lifecycle_authority": witnessReference("authority", "fixture-authority", controlWitnessDigest)}
	origin.Commit.Dispatchable = []string{"effect-cancel"}
	origin.Effects.Requests = []json.RawMessage{marshalControlWitness(effect)}
	return origin
}
