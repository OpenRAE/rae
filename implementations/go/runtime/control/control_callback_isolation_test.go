package control

import "testing"

func TestRuntimeControlProviderCannotRewriteItsRetainedInvocation(t *testing.T) {
	owner := governedProductionTestOwner(t)
	identity, request, _, component := prepareGovernedTestAction(t, owner, "", nil)
	resolver := installLiveAdviceFixture(t, owner, liveAdviceOptions{mutateMonitorInvocation: true})
	close(resolver.release)
	receipt, err := owner.Submit(t.Context(), identity, request)
	if err != nil {
		t.Fatal(err)
	}
	checkGovernedCut(t, component, receipt, "", stateSucceeded, 1, 3)
	snapshot, err := owner.store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	histories, _ := snapshot.Snapshot.ParticipantControlEvaluationHistory.Value()
	history := histories[governedTestParticipant]
	if len(history) != 1 {
		t.Fatalf("committed %d evaluation rows, want 1", len(history))
	}
	evaluation, err := transportObject(history[0])
	if err != nil {
		t.Fatal(err)
	}
	var monitor map[string]any
	for _, invocation := range controlList(evaluation["invocations"]) {
		call, _ := invocation.(map[string]any)
		if controlStringSet(call["requested_slot_ids"])["monitor"] {
			monitor = call
			break
		}
	}
	result := controlIndexedRows(evaluation["results"], keySlotID)["monitor"]
	state := controlChild(controlChild(monitor, "state_input"), "state")
	if !resolver.editedResult.Load() || state["ref"] != "state-1" || result[keyStatus] != stateFailed || result[keyPayload] != nil ||
		controlChild(evaluation, "composition")[keyDisposition] != controlEligible {
		t.Fatal("edited callback input rewrote the retained invocation or authorized its result")
	}
}
