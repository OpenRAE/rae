package control

import (
	"context"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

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

func TestRuntimeV2StageCannotPublishAgainstRefreshedSnapshot(t *testing.T) {
	owner := governedProductionTestOwner(t)
	identity, request, _, component := prepareGovernedTestAction(t, owner, "", nil)
	resolver := installLiveAdviceFixture(t, owner, liveAdviceOptions{retainMonitorResult: true})
	close(resolver.release)
	store := owner.store
	ctx := t.Context()
	before, err := store.LoadSnapshotState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	records, err := store.LoadRecords(ctx)
	if err != nil {
		t.Fatal(err)
	}
	audit, err := store.ReadAudit(ctx)
	if err != nil {
		t.Fatal(err)
	}
	next := before.Snapshot
	if decodeErr := next.Metadata.UnmarshalJSON([]byte(`{"supervisor":"retained"}`)); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	readback := make(chan struct{})
	resolver.monitorBeforeReturn = func(ctx context.Context) error {
		// Model an independent supervisory write while the stage owns its old invocation.
		saved, saveErr := store.SaveSnapshot(ctx, next, before.Revision)
		if saveErr != nil {
			return saveErr
		}
		refreshed, readErr := store.LoadSnapshotState(ctx)
		if readErr != nil || !sameWire(refreshed, saved) {
			return errors.New("supervisory snapshot could not be read back")
		}
		close(readback)
		return nil
	}
	receipt, err := owner.Submit(ctx, identity, request)
	if !errors.Is(err, provider.ErrStaleBaseSnapshot) || receipt.OperationId.Present() || component.calls != 0 {
		t.Fatalf("the old stage result escaped the snapshot guard: %v", err)
	}
	select {
	case <-readback:
	default:
		t.Fatal("the v2 stage did not reload the supervisory snapshot")
	}
	after, err := store.LoadSnapshotState(ctx)
	if err != nil || !sameWire(after, provider.SnapshotState{Snapshot: next, Revision: before.Revision + 1}) {
		t.Fatalf("the stage changed the supervisor's newer snapshot: %v", err)
	}
	checkRefusedGovernedLedger(t, store, records, audit)
}
