package control

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type refusingFlowSink struct {
	called, detached bool
}

func (flow *refusingFlowSink) ResolveFlowSinkDecision(_ context.Context, request FlowSinkRequest) (FlowSinkResolution, error) {
	flow.called = true
	if request.Crossing.Decision == nil || request.SinkKind != "participant-output" ||
		!slices.Equal(request.ExpectedHistoryHeadRefs, crossingHeadRefs(request.Crossing.ExpectedHistoryHeads)) ||
		!slices.IsSorted(request.ExpectedHistoryHeadRefs) {
		return FlowSinkResolution{}, errors.New("incomplete sink input")
	}
	if err := setField(&request.Crossing.Decision.EventId, "changed-by-sink"); err != nil {
		return FlowSinkResolution{}, err
	}
	request.Crossing.ExpectedHistoryHeads["changed-by-sink"] = new("unknown-head")
	request.Intent.EvidenceRefs[0] = "evidence:changed-by-sink"
	flow.detached = true
	return FlowSinkResolution{}, errors.New("sink refused its authorization")
}

func TestRuntimeProjectionRequiresFinalSinkBeforeReleasingContent(t *testing.T) {
	owner, store := emptyOwner(t)
	owner.target.manifest = crossingManifest(t, "participant_egress_projection", "participant_transformation", "participant_directed_inject_delivery")
	flow := &refusingFlowSink{}
	owner.flow, owner.requireFlow = flow, true
	baseline := store.snapshot
	actor := startupIdentity("operator")
	var content binding.ParticipantInjectDeliveryV1
	loadInjectFixture(t, "participant-inject-delivery-v1/valid/basic.json", &content)
	projection := prepareCrossingDeliveryFixture(t, owner, baseline, &content)
	claim, err := owner.projectionClaim(actor, projection.intent, "sink-required")
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := owner.projectionCandidate(claim, baseline, projection.intent.ParticipantAddress)
	if err != nil {
		t.Fatal(err)
	}
	raw, receipt, err := owner.deliverCrossingProjection(t.Context(), actor, baseline, projection.intent, candidate, projection.projection, nil)
	if category, _ := fault.CategoryOf(err); category != fault.Authorization || raw != nil || !flow.called || !flow.detached {
		t.Fatalf("the unverified sink released a projection: %v", err)
	}
	assertFlowRefusalWasRetained(t, store, projection.intent, receipt)
}

func assertFlowRefusalWasRetained(t *testing.T, store *startupStore, intent CrossingIntent, receipt binding.OperationReceiptV1) {
	t.Helper()
	id, _ := receipt.OperationId.Value()
	record := store.records[id]
	if record == nil {
		t.Fatal("sink refusal was lost")
	}
	state, _ := record.Status().State.Value()
	findings, _ := record.Status().Diagnostics.Value()
	if state != stateFailed || len(findings) != 2 || provider.OperationData(record).ParticipantResult != nil {
		t.Fatalf("unverified sink published a result with state %q", state)
	}
	location, _ := findings[0].Address.Value()
	if location != "/participant_crossing_history/"+intent.ParticipantAddress {
		t.Fatalf("sink refusal diagnostic points to %q", location)
	}
	if _, changed := record.DecisionHistoryHeads()["changed-by-sink"]; changed || len(store.events) != 1 || store.events[0].Reason != "flow-sink-refused" {
		t.Fatal("sink edit modified the retained refusal")
	}
	histories, _ := store.snapshot.Snapshot.ParticipantCrossingHistory.Value()
	events := histories[intent.ParticipantAddress]
	if len(events) != 2 || intent.EvidenceRefs[0] != "evidence:crossing-review" {
		t.Fatalf("sink refusal changed evidence or retained %d events", len(events))
	}
	eventID, _ := events[1].EventId.Value()
	if eventID == "changed-by-sink" {
		t.Fatal("sink edit changed a retained crossing decision")
	}
}
