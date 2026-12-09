package control

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	runtimestore "github.com/OpenRAE/rae/implementations/go/runtime/store"
)

const governedTestParticipant = "participant.behavior.red-agent"

type governedTestIdentity struct{ policyTestIdentity }

func (governedTestIdentity) ParticipantAudienceSubjects() []ParticipantAudienceBinding {
	return []ParticipantAudienceBinding{{governedTestParticipant, "audience:red"}}
}

type governedTestPolicy struct {
	crossingFixture

	authority  []string
	actionGate string
}

func (f *governedTestPolicy) Resolve(ctx context.Context, intent CrossingIntent, state binding.RuntimeSnapshotV1) (CrossingResolution, error) {
	f.authority = intent.AuthorityBasisRefs
	answer, err := f.crossingFixture.Resolve(ctx, intent, state)
	answer.Gates.ActionAdmission, answer.Gates.Visibility = "permit", "not-applicable"
	if f.actionGate != "" {
		answer.Gates.ActionAdmission = f.actionGate
	}
	return answer, err
}

func (f *governedTestPolicy) ValidationContext(ctx context.Context, state binding.RuntimeSnapshotV1, participant string) (CrossingValidation, error) {
	result, err := f.crossingFixture.ValidationContext(ctx, state, participant)
	result.KnownAuthorityBasisRefs = f.authority
	return result, err
}

type governedTestBackend struct {
	backend.ParticipantRuntime

	store provider.AtomicStore
	calls int
	fail  bool
}

func (b *governedTestBackend) AdmitAction(ctx context.Context, request runtimecontract.ParticipantActionRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	b.calls++
	history, _ := snapshot.ParticipantCrossingHistory.Value()
	persisted, err := b.store.LoadSnapshotState(ctx)
	if err != nil || len(history[governedTestParticipant]) != 2 || !sameCarrier(persisted.Snapshot, snapshot) {
		return runtimecontract.ApplyResult{}, provider.ErrConflict
	}
	if b.fail {
		return runtimecontract.ApplyResult{Snapshot: snapshot, Success: false}, nil
	}
	return b.ParticipantRuntime.AdmitAction(ctx, request, snapshot)
}

func TestRuntimeGovernedActionStoresAuthorizationBeforeDispatch(t *testing.T) {
	checkGovernedActionDecision(t, "", stateSucceeded, 1, 15, nil)
}

func TestRuntimeGovernedActionRetainsRefusalWithoutDispatch(t *testing.T) {
	for _, gate := range []string{policyDeny, policyUnknown} {
		t.Run(gate, func(t *testing.T) {
			checkGovernedActionDecision(t, gate, stateFailed, 0, 14, nil)
		})
	}
}

func TestRuntimeGovernedActionRetainsBackendRefusalAfterAuthorization(t *testing.T) {
	checkGovernedActionDecision(t, "", stateFailed, 1, 14, func(_ *runtimeOwner, component *governedTestBackend) { component.fail = true })
}

func TestRuntimeGovernedActionRefusesWhenItsFinalSinkIsUnverified(t *testing.T) {
	checkGovernedActionDecision(t, "", stateFailed, 0, 14, func(owner *runtimeOwner, _ *governedTestBackend) {
		owner.requireFlow = true
	})
}

func checkGovernedActionDecision(t *testing.T, gate, wantState string, wantCalls int, wantRevision int64,
	configure func(*runtimeOwner, *governedTestBackend)) {
	t.Helper()
	owner, _ := emptyOwner(t)
	checkGovernedStore(t, owner, gate, wantState, wantCalls, wantRevision, configure)
}

func TestRuntimeGovernedAuthorizationUsesProductionStore(t *testing.T) {
	ledger := runtimestore.NewMemory()
	plane, err := New(&runtimeTarget{name: "stub"}, Options{
		Store: ledger, Authority: startupAuthority{}, Clock: testStartupClock, Supervision: productionStoreSupervision(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := plane.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	owner, ok := plane.(*runtimeOwner)
	if !ok {
		t.Fatal("wrong control plane implementation")
	}
	checkGovernedStore(t, owner, "", stateSucceeded, 1, 3, nil)
}

func checkGovernedStore(t *testing.T, owner *runtimeOwner, gate, wantState string, wantCalls int, wantRevision int64,
	configure func(*runtimeOwner, *governedTestBackend)) {
	t.Helper()
	store := owner.store
	owner.participantModel = compiledParticipantFixture(t, "compiled-participant-reference-2.json", "participant_behavior_runtime_carries_act607_authority_scope_metadata")
	owner.target.manifest = crossingManifest(t, "participant_ingress_admission")
	runtime, err := stub.NewParticipantRuntimeWithConfiguration(stub.Configuration{Clock: testStartupClock})
	if err != nil {
		t.Fatal(err)
	}
	component := &governedTestBackend{ParticipantRuntime: runtime, store: store}
	owner.target.components.Participant = component
	if configure != nil {
		configure(owner, component)
	}
	baseIdentity := policyTestIdentity{startupIdentity("operator"), governedTestParticipant, "controller:red"}
	identity := governedTestIdentity{baseIdentity}
	episode, err := ParticipantCommand(ParticipantCommandInput{Initialize: &runtimecontract.EpisodeInitializeRequest{
		ParticipantAddress: governedTestParticipant, EpisodeID: new("episode:governed"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, submitErr := owner.Submit(t.Context(), identity, Request{Command: episode}); submitErr != nil {
		t.Fatal(submitErr)
	}
	policy, err := admission.AdmitFragment(owner.validator, admission.CrossingPolicy, map[string]any{
		"policy_id": "policy:red", "policy_revision": "1", "policy_digest": "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"policy_decision_ref": "policy-decision:red", "decision_cut_ref": "policy-cut:red", "effective_order": json.Number("1"),
		"valid_from_order": json.Number("1"), "valid_until_order": json.Number("50"),
	}, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	resolver := &governedTestPolicy{policy: policy, actionGate: gate}
	owner.crossing = resolver
	evidence := CrossingEvidence{AudienceScopeRef: "audience:red", AuthorizationScope: "scope:red",
		ProvenanceRefs: []string{"provenance:crossing-review"}, EvidenceRefs: []string{"evidence:crossing-review"},
		RequiredEvidenceRefs: []string{"requirement:crossing-review"}, ObjectMarkingRefs: []string{"marking:red"},
		LossAndLimitations: []string{"limitation:backend-action"}}
	command, err := GovernedParticipantActionCommand(governedActionFixture(t, owner.validator), evidence)
	if err != nil {
		t.Fatal(err)
	}
	request := Request{Command: command, IdempotencyKey: "governed-action"}
	if _, submitErr := owner.Submit(t.Context(), baseIdentity, request); submitErr == nil || component.calls != 0 {
		t.Fatal("action without an audience binding reached the backend")
	}
	receipt, err := owner.Submit(t.Context(), identity, request)
	if err != nil {
		t.Fatal(err)
	}
	checkGovernedCut(t, component, receipt, gate, wantState, wantCalls, wantRevision)
	if owner.requireFlow {
		checkGovernedFlowAudit(t, store)
	}
	retained, err := owner.Submit(t.Context(), identity, request)
	current, snapshotErr := store.LoadSnapshotState(t.Context())
	if err != nil || snapshotErr != nil || !sameCarrier(receipt, retained) || resolver.calls != 1 || component.calls != wantCalls || current.Revision != wantRevision {
		t.Fatalf("action replay used a new decision or backend call: %v", err)
	}
	if wantState == stateSucceeded {
		checkGovernedReplayAfterLaterCrossing(t, owner, identity, request, resolver, component)
	}
}

func checkGovernedReplayAfterLaterCrossing(t *testing.T, owner *runtimeOwner, identity Identity, original Request, resolver *governedTestPolicy,
	component *governedTestBackend) {
	t.Helper()
	later := original
	later.IdempotencyKey = "later-action"
	resolver.actionGate = policyDeny
	if _, err := owner.Submit(t.Context(), identity, later); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Submit(t.Context(), identity, original); !errors.Is(err, provider.ErrIdempotencyConflict) || component.calls != 1 {
		t.Fatalf("later crossing let the first action replay or dispatch again: %v", err)
	}
}

func checkGovernedCut(t *testing.T, component *governedTestBackend, receipt binding.OperationReceiptV1, gate, wantState string, wantCalls int, wantRevision int64) {
	t.Helper()
	store := component.store
	id, _ := receipt.OperationId.Value()
	records, err := store.LoadRecords(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	record := records[id]
	cut, err := store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	state, _ := record.Status().State.Value()
	if string(state) != wantState || component.calls != wantCalls || cut.Revision != wantRevision {
		t.Fatalf("action = %q after %d calls at revision %d", state, component.calls, cut.Revision)
	}
	checkGovernedCrossingHistory(t, cut.Snapshot, record, gate)
}

func checkGovernedFlowAudit(t *testing.T, store provider.AtomicStore) {
	t.Helper()
	events, err := store.ReadAudit(t.Context())
	if err != nil || len(events) == 0 || events[len(events)-1].Details["flow_final_disposition"] != policyUnresolved {
		t.Fatalf("the governed action lost the final-sink audit result: %v", err)
	}
}

func checkGovernedCrossingHistory(t *testing.T, snapshot binding.RuntimeSnapshotV1, record provider.OperationRecord, gate string) {
	t.Helper()
	histories, _ := snapshot.ParticipantCrossingHistory.Value()
	stream := histories[governedTestParticipant]
	if len(stream) != 2 {
		t.Fatalf("expected the crossing request and decision, got %d records", len(stream))
	}
	const key = crossingHistory + ":" + governedTestParticipant
	decisionID, _ := stream[1].EventId.Value()
	if result := record.ResultHistoryHeads()[key]; result == nil || *result != decisionID {
		t.Fatal("terminal operation does not retain the crossing decision head")
	}
	if gate == "" {
		return
	}
	behaviors, _ := snapshot.ParticipantBehaviorHistory.Value()
	if len(behaviors[governedTestParticipant]) != 0 {
		t.Fatal("refused crossing added participant behavior history")
	}
}

//nolint:ireturn // The fixture uses the admitted participant request interface.
func governedActionFixture(t *testing.T, validator *admission.Validator) runtimecontract.ParticipantActionRequest {
	t.Helper()
	raw, err := os.ReadFile("../../contract/runtime/testdata/participant-binding.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Manifest  binding.ParticipantImplementationManifestV1 `json:"manifest"`
		Selection map[string]any                              `json:"selection"`
	}
	if decodeErr := json.Unmarshal(raw, &fixture); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	fixture.Selection["participant_address"] = governedTestParticipant
	selection, err := admission.AdmitFragment(validator, admission.ParticipantImplementationSelection, fixture.Selection, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	request, err := runtimecontract.BindParticipantAction(runtimecontract.ParticipantActionInput{
		ParticipantAddress: governedTestParticipant, ActionContractAddress: "participant.action-contract.scan",
		ObservationBoundaryAddress: "participant.observation-boundary.red-view", ActionInstanceID: "action-1",
		StateTransitionKind: "participant_action_admitted", ImplementationManifest: fixture.Manifest, ImplementationSelection: selection,
	})
	if err != nil {
		t.Fatal(err)
	}
	return request
}
