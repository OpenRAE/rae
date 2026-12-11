package control

import "testing"

func TestRuntimeControlWorldEffectDoesNotRetryAnUncertainRelease(t *testing.T) {
	owner, store, plan := plannerRuntimeSource(t, releaseFixtureSource)
	fixture, command := prepareReleaseFixture(t, owner, plan)
	trusted := fixture.resolved
	fixture.resolved = releaseEvidence(t, owner, "different-scenario")
	installReleaseFixture(t, owner, store, fixture)
	const participant = "participants.student"
	actor := policyTestIdentity{startupIdentity("teacher"), participant, "teacher"}
	evaluation, pending := worldEffectFixture(t, owner, store, actor, command)
	before := store.snapshot.Revision
	first, err := owner.dispatchPendingControlEffect(t.Context(), participant, evaluation, pending, nil)
	if err != nil || first.Disposition != stateIndeterminate || first.ReceiptRef == "" || fixture.admitted != 1 || store.snapshot.Revision != before {
		t.Fatalf("world result without trusted evidence escaped reservation: %q, %v", first.Disposition, err)
	}
	scope := evaluation.origin.AdmissionContext()
	origin, _ := evaluation.origin.Receipt().OperationId.Value()
	scope.OperationKind, scope.ParentOperationID = participantControlKind, &origin
	claim, err := store.FindByIdempotency(t.Context(), controlEffectPrefix+pending.key, &scope)
	if err != nil || claim == nil {
		t.Fatalf("uncertain world result lost the effect claim: %v", err)
	}
	state, _ := claim.Status().State.Value()
	if state != stateRunning || retainedEffectOutcomeRef(claim) != "" {
		t.Fatal("effect recorded a terminal realization without evidence")
	}
	fixture.resolved = trusted
	replay, err := owner.dispatchPendingControlEffect(t.Context(), participant, evaluation, pending, nil)
	if err != nil || replay.Disposition != stateIndeterminate || replay.ReceiptRef != first.ReceiptRef ||
		fixture.admitted != 1 || store.snapshot.Revision != before {
		t.Fatalf("replay attempted another world release without a terminal receipt: %q, %v", replay.Disposition, err)
	}
}

func TestRuntimeControlWorldEffectRetainsTheRefusalForAForeignTarget(t *testing.T) {
	owner, store, plan := plannerRuntimeSource(t, releaseFixtureSource)
	fixture, command := prepareReleaseFixture(t, owner, plan)
	installReleaseFixture(t, owner, store, fixture)
	if err := setField(&command.TargetScope, "target:unrelated"); err != nil {
		t.Fatal(err)
	}
	const participant = "participants.student"
	actor := policyTestIdentity{startupIdentity("teacher"), participant, "teacher"}
	evaluation, pending := worldEffectFixture(t, owner, store, actor, command)
	before := store.snapshot.Revision
	first, err := owner.dispatchPendingControlEffect(t.Context(), participant, evaluation, pending, nil)
	if err != nil || first.Disposition != stateFailed || first.ReceiptRef == "" || fixture.admitted != 0 || store.snapshot.Revision != before+1 {
		t.Fatalf("foreign target did not retain a local refusal: %q, %v", first.Disposition, err)
	}
	replay, err := owner.dispatchPendingControlEffect(t.Context(), participant, evaluation, pending, nil)
	if err != nil || replay.Disposition != stateFailed || replay.ReceiptRef != first.ReceiptRef || fixture.admitted != 0 || store.snapshot.Revision != before+1 {
		t.Fatalf("replay recomputed a retained refusal: %q, %v", replay.Disposition, err)
	}
}
