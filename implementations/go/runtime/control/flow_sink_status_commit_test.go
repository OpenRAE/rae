package control

import (
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

func TestRuntimeStatusReturnsViewAfterFinalSinkPermit(t *testing.T) {
	fixture := prepareStatusFinalSink(t, controlIngressFlowTemplate(t), controlIngressFlowCase{})
	ctx := t.Context()
	view, _, err := fixture.service.ReadStatus(ctx, fixture.identity, fixture.identity.participant, fixture.scope)
	if err != nil || view == nil || fixture.backend.calls != 0 {
		t.Fatalf("permitted final sink did not return the status view: %v", err)
	}
	participant, _ := view.ParticipantAddress.Value()
	if participant != fixture.identity.participant {
		t.Fatalf("permitted final sink returned the view for %q", participant)
	}
	checkApplicableFinalSink(t, fixture.owner, fixture.resolver, "participant-output")
	audit, err := fixture.owner.store.ReadAudit(ctx)
	if err != nil || len(audit) == 0 {
		t.Fatalf("permitted final sink left no audit: %v", err)
	}
	outcome := audit[len(audit)-1]
	if !outcome.Allowed || outcome.Reason != policyPermit || outcome.Details["flow_sink_decision_id"] != "sink-decision.1" ||
		outcome.Details["flow_final_disposition"] != policyPermit {
		t.Fatal("returned status view lacks the permitting final-sink audit coordinates")
	}
}

func TestRuntimeStatusDenialCommitFailurePreservesHistoryAndAudit(t *testing.T) {
	fixture := prepareStatusFinalSink(t, controlIngressFlowTemplate(t), controlIngressFlowCase{capability: policyDeny, want: policyDeny})
	owner := fixture.owner
	store := &refusingParticipantEvaluationStore{AtomicStore: owner.store}
	owner.store = store
	ctx := t.Context()
	prior, err := store.LoadSnapshotState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	audit, err := store.ReadAudit(ctx)
	if err != nil {
		t.Fatal(err)
	}
	view, _, err := fixture.service.ReadStatus(ctx, fixture.identity, fixture.identity.participant, fixture.scope)
	if category, _ := fault.CategoryOf(err); category != fault.EvidenceIntegrity || view != nil ||
		store.attempts != 1 || fixture.backend.calls != 0 || !owner.poisoned.Load() {
		t.Fatalf("a failed final-sink denial commit released a view or left admission open: %v", err)
	}
	checkApplicableFinalSink(t, owner, fixture.resolver, "participant-output")
	denial := store.proposed.Audit
	if denial.Allowed || denial.Reason != flowSinkDeniedReason || denial.Details["flow_final_disposition"] != policyDeny {
		t.Fatal("the failed transaction did not carry the terminal final-sink denial")
	}
	current, err := store.LoadSnapshotState(ctx)
	if err != nil || !sameWire(current, prior) {
		t.Fatalf("the failed final-sink denial changed the persisted snapshot: %v", err)
	}
	events, err := store.ReadAudit(ctx)
	if err != nil || !sameWire(events, audit) {
		t.Fatalf("the failed final-sink denial changed the audit: %v", err)
	}
}
