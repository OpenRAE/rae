package control

import (
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

// A committed evaluation runs one scheduler pass when its truth releases a
// waiting participant. A repeated report starts the episode once.
func TestEvaluationReleasesAReportedParticipantOnce(t *testing.T) {
	owner, store := emptyOwner(t)
	installScheduling(t, owner, gatedSchedulingModel(t))
	component, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	owner.target.components.Participant = component
	setup, err := owner.initializeScheduling(t.Context(), schedulingInitializationReference(t))
	if err != nil || !setup.Success {
		t.Fatalf("setup=%v,%v", setup.Diagnostics, err)
	}
	store.snapshot.Snapshot, store.snapshot.Revision = setup.Snapshot, 1
	var evaluation binding.OperationReceiptV1
	if err = setField(&evaluation.OperationId, "f6a0b3f5-1fd5-4a39-9fd4-6bba1d0b61d1"); err != nil {
		t.Fatal(err)
	}
	actor := startupIdentity("operator")
	// A report that leaves the gate undecided runs no pass.
	receipt, err := owner.releaseReportedParticipants(t.Context(), actor, evaluation)
	if err != nil || !sameCarrier(receipt, evaluation) || len(store.records) != 0 {
		t.Fatalf("an undecided gate ran a pass: records=%d err=%v", len(store.records), err)
	}
	store.snapshot.Snapshot = withTrueGate(t, setup.Snapshot)
	store.snapshot.Revision++
	receipt, err = owner.releaseReportedParticipants(t.Context(), actor, evaluation)
	if err != nil {
		t.Fatal(err)
	}
	records := len(store.records)
	episodes, _ := store.snapshot.Snapshot.ParticipantEpisodeResults.Value()
	if _, started := episodes[gateParticipant]; records == 0 || !started {
		t.Fatalf("a true report did not start the released episode: %d records", records)
	}
	// The stub cannot act at the first due tick. That pass failure stays on
	// the pass operation and adds its diagnostics to the evaluation receipt.
	reported, _ := receipt.Diagnostics.Value()
	if id, _ := receipt.OperationId.Value(); id != "f6a0b3f5-1fd5-4a39-9fd4-6bba1d0b61d1" || len(reported) == 0 {
		t.Fatalf("receipt %s lost the failed pass diagnostics", id)
	}
	if _, err = owner.releaseReportedParticipants(t.Context(), actor, evaluation); err != nil || len(store.records) != records {
		t.Fatalf("a repeated report ran another pass: records=%d err=%v", len(store.records), err)
	}
	// Without the scheduling binding, an evaluation runs no pass.
	owner.scheduling = nil
	if receipt, err = owner.releaseReportedParticipants(t.Context(), actor, evaluation); err != nil || !sameCarrier(receipt, evaluation) {
		t.Fatalf("an unscheduled runtime ran a pass: %v", err)
	}
}

// TestEvaluationReleaseNeedsParticipantActionAuthority shows that an identity
// with evaluation authority only cannot release a participant. The refusal
// runs no pass, and the participant keeps waiting.
func TestEvaluationReleaseNeedsParticipantActionAuthority(t *testing.T) {
	owner, store := emptyOwner(t)
	installScheduling(t, owner, gatedSchedulingModel(t))
	component, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	owner.target.components.Participant = component
	setup, err := owner.initializeScheduling(t.Context(), schedulingInitializationReference(t))
	if err != nil || !setup.Success {
		t.Fatalf("setup=%v,%v", setup.Diagnostics, err)
	}
	store.snapshot.Snapshot, store.snapshot.Revision = withTrueGate(t, setup.Snapshot), 1
	var evaluation binding.OperationReceiptV1
	if err = setField(&evaluation.OperationId, "f6a0b3f5-1fd5-4a39-9fd4-6bba1d0b61d1"); err != nil {
		t.Fatal(err)
	}
	owner.authority = refusingAuthority{participantActionKind}
	_, err = owner.releaseReportedParticipants(t.Context(), startupIdentity("operator"), evaluation)
	if category, _ := fault.CategoryOf(err); category != fault.Authorization || len(store.records) != 0 {
		t.Fatalf("err=%v records=%d", err, len(store.records))
	}
	episodes, _ := store.snapshot.Snapshot.ParticipantEpisodeResults.Value()
	if _, started := episodes[gateParticipant]; started {
		t.Fatal("an unauthorized evaluation released the participant")
	}
}
