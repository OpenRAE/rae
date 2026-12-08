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
