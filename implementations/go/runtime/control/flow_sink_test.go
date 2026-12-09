package control

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	runtimestore "github.com/OpenRAE/rae/implementations/go/runtime/store"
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
	t.Run("committed refusal", func(t *testing.T) {
		checkProjectionRefusal(t, false, false)
	})
	t.Run("lost commit acknowledgement", func(t *testing.T) {
		checkProjectionRefusal(t, false, true)
	})
	t.Run("failed atomic commit", func(t *testing.T) {
		checkProjectionRefusal(t, true, false)
	})
}

func TestRuntimeFinalSinkRefusalReplaysAfterSQLiteReopen(t *testing.T) {
	const participant, episode, audience = "participants.blue.rl", "ep-blue-002", "audience:blue"
	identity := crossingIdentity{startupIdentity("operator"), []ParticipantAudienceBinding{{participant, audience}}}
	scope := ParticipantViewScope{IdempotencyKey: "denied-egress-reopen", Evidence: &CrossingEvidence{
		AudienceScopeRef: audience, AuthorizationScope: "scope:blue",
		ProvenanceRefs: []string{"provenance:crossing-review"}, EvidenceRefs: []string{"evidence:crossing-review"},
		RequiredEvidenceRefs: []string{"requirement:crossing-review"}, ObjectMarkingRefs: []string{"marking:blue"},
		LossAndLimitations: []string{"limitation:governed-projection"},
	}}
	directory := t.TempDir()
	policy, sink := &crossingFixture{}, &refusingFlowSink{}
	first := openSQLiteFlowProjection(t, directory, policy, sink)
	initializeParticipantProjectionEpisode(t, first, identity, participant, episode)
	policy.policy = transformationTestPolicy(t, first)
	requireStatusSinkRefusal(t, first, identity, participant, scope)
	before := captureDurableSinkRefusal(t, first, identity, participant)
	if !sink.called || !sink.detached || policy.calls != 1 {
		t.Fatal("the first read did not reach the final sink")
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	reopenedPolicy := &crossingFixture{policy: policy.policy, subject: policy.subject}
	reopenedSink := &refusingFlowSink{}
	reopened := openSQLiteFlowProjection(t, directory, reopenedPolicy, reopenedSink)
	requireStatusSinkRefusal(t, reopened, identity, participant, scope)
	after := captureDurableSinkRefusal(t, reopened, identity, participant)
	if !sameWire(after, before) || reopenedSink.called || reopenedPolicy.calls != 0 {
		t.Fatal("the reopened egress retry changed its operation, snapshot, audit, or policy decision")
	}
}

func openSQLiteFlowProjection(t *testing.T, directory string, policy *crossingFixture, sink *refusingFlowSink) *runtimeOwner {
	t.Helper()
	ledger, err := runtimestore.NewSQLite(directory)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := ledger.Acquire(t.Context(), "target:stub")
	if err != nil {
		t.Fatal(errors.Join(err, ledger.Close()))
	}
	target := &runtimeTarget{name: "stub", manifest: crossingManifest(t, "participant_egress_projection", "participant_transformation")}
	owner, err := newRuntimeOwner(t.Context(), target, Options{
		Profile: profile.P1, Store: ledger, Lease: lease, Authority: startupAuthority{}, Clock: testStartupClock, Supervision: productionStoreSupervision(),
		CrossingPolicy: policy, FlowSink: sink, EnforceFinalSinkFlowControl: new(true),
	})
	if err != nil {
		t.Fatal(errors.Join(err, lease.Close(), ledger.Close()))
	}
	t.Cleanup(func() {
		if err := owner.Close(); err != nil {
			t.Error(err)
		}
	})
	return owner
}

func requireStatusSinkRefusal(t *testing.T, owner *runtimeOwner, identity Identity, participant string, scope ParticipantViewScope) {
	t.Helper()
	service, err := ParticipantServiceFor(owner, nil)
	if err != nil {
		t.Fatal(err)
	}
	view, _, err := service.ReadStatus(t.Context(), identity, participant, scope)
	if category, _ := fault.CategoryOf(err); category != fault.Authorization || view != nil {
		t.Fatalf("status read returned a view or the wrong refusal: %v", err)
	}
}

type durableSinkRefusal struct {
	Snapshot    provider.SnapshotState
	Audit       []provider.AuditEvent
	Status      binding.OperationStatusV1
	Record      json.RawMessage
	RecordCount int
}

func captureDurableSinkRefusal(t *testing.T, owner *runtimeOwner, identity Identity, participant string) durableSinkRefusal {
	t.Helper()
	ctx := t.Context()
	audit, err := owner.store.ReadAudit(ctx)
	if err != nil || len(audit) == 0 || audit[len(audit)-1].Reason != "flow-sink-refused" {
		t.Fatalf("no durable final-sink audit: %v", err)
	}
	operation := audit[len(audit)-1].OperationID
	status, err := owner.Operation(ctx, identity, operation)
	if state, _ := status.State.Value(); err != nil || state != stateFailed {
		t.Fatalf("final-sink operation %s state = %s: %v", operation, state, err)
	}
	records, err := owner.store.LoadRecords(ctx)
	if err != nil || records[operation] == nil || provider.OperationData(records[operation]).ParticipantResult != nil {
		t.Fatalf("durable final-sink refusal was missing or released a payload: %v", err)
	}
	snapshot, err := owner.store.LoadSnapshotState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	histories, _ := snapshot.Snapshot.ParticipantCrossingHistory.Value()
	if len(histories[participant]) != 2 {
		t.Fatal("the refused egress did not leave exactly one crossing")
	}
	return durableSinkRefusal{Snapshot: snapshot, Audit: audit, Status: status, Record: records[operation].JSON(), RecordCount: len(records)}
}

func TestRuntimeProjectionClaimRaceKeepsTheIncumbentRefusal(t *testing.T) {
	owner, store := emptyOwner(t)
	owner.target.manifest = crossingManifest(t, "participant_egress_projection", "participant_transformation", "participant_directed_inject_delivery")
	owner.flow, owner.requireFlow = &refusingFlowSink{}, true
	baseline := store.snapshot
	actor := startupIdentity("operator")
	var content binding.ParticipantInjectDeliveryV1
	loadInjectFixture(t, "participant-inject-delivery-v1/valid/basic.json", &content)
	projection := prepareCrossingDeliveryFixture(t, owner, baseline, &content)
	claim, err := owner.projectionClaim(actor, projection.intent, "sink-claim-race")
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := owner.projectionCandidate(claim, baseline, projection.intent.ParticipantAddress)
	if err != nil {
		t.Fatal(err)
	}
	raw, refused, err := owner.deliverCrossingProjection(t.Context(), actor, baseline, projection.intent, candidate, projection.projection, nil)
	if category, _ := fault.CategoryOf(err); category != fault.Authorization || raw != nil {
		t.Fatalf("expected the incumbent sink refusal: %v", err)
	}

	incumbent, _ := refused.OperationId.Value()
	before, auditCount := store.snapshot, len(store.events)
	owner.requireFlow = false
	raceStore := &projectionClaimRaceStore{startupStore: store}
	owner.store = raceStore
	raw, returned, err := owner.deliverCrossingProjection(t.Context(), actor, baseline, projection.intent, candidate, projection.projection, nil)
	category, _ := fault.CategoryOf(err)
	returnedID, _ := returned.OperationId.Value()
	if category != fault.Authorization || raw != nil || returnedID != incumbent || raceStore.claims != 1 ||
		!sameWire(store.snapshot, before) || len(store.events) != auditCount {
		t.Fatalf("a prepared permit displaced the incumbent crossing refusal: %v", err)
	}
}

type projectionClaimRaceStore struct {
	*startupStore

	claims int
}

//nolint:ireturn // The store interface returns a sealed operation record.
func (*projectionClaimRaceStore) FindByIdempotency(context.Context, string, *provider.OperationAdmissionContext) (provider.OperationRecord, error) {
	return nil, nil //nolint:nilnil // Simulate the read before the competing claim commits.
}

//nolint:ireturn // Only an exact retained provider record carries the claim authority.
func (store *projectionClaimRaceStore) ClaimRecord(ctx context.Context, candidate provider.OperationRecord, options provider.ClaimOptions) (provider.OperationRecord, error) {
	store.claims++
	return store.startupStore.ClaimRecord(ctx, candidate, options)
}

type refusingProjectionStore struct {
	*startupStore

	attempts int
}

func (store *refusingProjectionStore) CommitParticipantTransition(context.Context, provider.Transition) (provider.SnapshotState, error) {
	store.attempts++
	return provider.SnapshotState{}, errors.New("synthetic atomic write failure")
}

func checkProjectionRefusal(t *testing.T, failCommit, loseAcknowledgement bool) {
	t.Helper()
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
	refusingStore := &refusingProjectionStore{startupStore: store}
	if failCommit {
		owner.store = refusingStore
	}
	store.acknowledge = !loseAcknowledgement
	raw, receipt, err := owner.deliverCrossingProjection(t.Context(), actor, baseline, projection.intent, candidate, projection.projection, nil)
	if failCommit {
		assertProjectionRefusalWasNotPublished(t, owner, refusingStore, baseline, raw, receipt, err)
		return
	}
	if category, _ := fault.CategoryOf(err); category != fault.Authorization || raw != nil || !flow.called || !flow.detached {
		t.Fatalf("the unverified sink released a projection: %v", err)
	}
	assertFlowRefusalWasRetained(t, store, projection.intent, receipt)
}

func assertProjectionRefusalWasNotPublished(t *testing.T, owner *runtimeOwner, store *refusingProjectionStore,
	baseline provider.SnapshotState, raw []byte, receipt binding.OperationReceiptV1, err error) {
	t.Helper()
	category, _ := fault.CategoryOf(err)
	_, hasReceipt := receipt.OperationId.Value()
	if category != fault.EvidenceIntegrity || raw != nil || hasReceipt || !owner.poisoned.Load() {
		t.Fatalf("failed projection commit published an output or failed to stop admission: %v", err)
	}
	if store.attempts != 1 || len(store.events) != 0 || !sameWire(store.snapshot, baseline) || len(store.records) != 1 {
		t.Fatal("failed commit changed the snapshot or wrote a terminal audit event")
	}
	for _, record := range store.records {
		state, _ := record.Status().State.Value()
		if state != stateRunning || provider.OperationData(record).ParticipantResult != nil {
			t.Fatalf("failed commit published a result with operation state %q", state)
		}
	}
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
	details := store.events[0].Details
	if details["flow_final_disposition"] != policyUnresolved || details["flow_sink_decision_id"] != "" || details["flow_relation_document_id"] != "" {
		t.Fatal("an unresolved sink refusal retained a decision reference")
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
