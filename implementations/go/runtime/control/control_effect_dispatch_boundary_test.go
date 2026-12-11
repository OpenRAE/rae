package control

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeControlDispatchRecordsNoEffectForAnUnusableClaim(t *testing.T) {
	owner, store, plan := plannerRuntimeSource(t, releaseFixtureSource)
	fixture, command := prepareReleaseFixture(t, owner, plan)
	installReleaseFixture(t, owner, store, fixture)
	const participant = "participants.student"
	actor := policyTestIdentity{startupIdentity("teacher"), participant, "teacher"}
	evaluation, pending := worldEffectFixture(t, owner, store, actor, command)
	revision := store.snapshot.Revision
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := owner.dispatchPendingControlEffect(cancelled, participant, evaluation, pending, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled drain reached the effect owner: %v", err)
	}
	first, fresh, err := owner.claimControlEffect(t.Context(), evaluation.origin, pending, nil)
	if err != nil || !fresh {
		t.Fatalf("retain unsettled claim: %v", err)
	}
	changed := pending
	changed.document = maps.Clone(pending.document)
	changed.document["target"] = maps.Clone(controlChild(pending.document, "target"))
	controlChild(changed.document, "target")["result_item_ref"] = "changed-result"
	outcome, err := owner.dispatchPendingControlEffect(t.Context(), participant, evaluation, changed, nil)
	if err != nil || outcome.Disposition != stateFailed || fixture.admitted != 0 || store.snapshot.Revision != revision {
		t.Fatalf("changed effect reused an existing claim: %+v, %v", outcome, err)
	}
	id, _ := first.Receipt().OperationId.Value()
	if state, _ := store.records[id].Status().State.Value(); state != stateRunning {
		t.Fatalf("rejected replay modified the original claim: %s", state)
	}
	checkWithheldV1Effect(t, owner, evaluation, pending)
}

func checkWithheldV1Effect(t *testing.T, owner *runtimeOwner, evaluation controlEvaluation, pending pendingControlEffect) {
	t.Helper()
	evaluation.Version = controlEvaluationV1Wire
	pending.request.Predecessors = []string{"provider-predecessor"}
	outcome, err := owner.dispatchPendingControlEffect(t.Context(), "participants.student", evaluation, pending, nil)
	if err != nil || outcome.Disposition != controlEffectWithheld {
		t.Fatalf("a v1 successor without proof was not withheld: %+v, %v", outcome, err)
	}
}

func TestRuntimeControlEffectOrderingRequiresUniqueAcyclicClaims(t *testing.T) {
	owner, store := emptyOwner(t)
	var row map[string]json.RawMessage
	readMaterializationFixture(t, "../../../../contracts/fixtures/participant-runtime/participant-control-evaluation-v2/valid/later-phase-denial.json", &row)
	plan, err := transportObject(row["effect_plan"])
	if err != nil {
		t.Fatal(err)
	}
	effect := controlWitnessFirst(t, plan["effects"])
	first := maps.Clone(effect)
	first[keyEffectID] = "parent"
	effect["predecessor_effect_ids"] = []any{"parent"}
	pending := []json.RawMessage{marshalControlWitness(effect), marshalControlWitness(first)}
	order, err := orderedControlEffects(pending)
	if err != nil || len(order) != 2 || order[0].request.ID != "parent" {
		t.Fatalf("dependent effects were ordered before their predecessor: %v", err)
	}
	if _, orderErr := orderedControlEffects(append(pending, pending[0])); orderErr == nil {
		t.Fatal("duplicate effect identifier entered dispatch order")
	}
	first["predecessor_effect_ids"] = []any{effect[keyEffectID]}
	pending[1] = marshalControlWitness(first)
	if _, orderErr := orderedControlEffects(pending); orderErr == nil {
		t.Fatal("effect cycle entered dispatch order")
	}
	store.stopped = true
	actor := policyTestIdentity{startupIdentity("teacher"), "participants.student", "teacher"}
	origin, err := owner.controlCandidate(actor, actor.participant, effect, nil, "blocked-effect-origin", store.snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := owner.claimControlEffect(t.Context(), origin, order[0], nil); !errors.Is(err, provider.ErrAdmissionStopped) {
		t.Fatalf("new effect claim bypassed an active stop: %v", err)
	}
}
