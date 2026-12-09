package control

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type participantSelectionFixture struct {
	Snapshot          binding.RuntimeSnapshotV1                   `json:"snapshot"`
	Surface           binding.ParticipantDecisionSurfaceV2        `json:"surface"`
	Manifest          binding.ParticipantImplementationManifestV1 `json:"manifest"`
	Implementation    map[string]any                              `json:"implementation"`
	ResolvedSelection map[string]any                              `json:"resolved_selection"`
	ActionInstance    string                                      `json:"action_instance_id"`
	Selection         struct {
		SurfaceID      string `json:"surface_id"`
		DecisionEpoch  int64  `json:"decision_epoch"`
		ViewDigest     string `json:"participant_view_digest"`
		DeliveryRef    string `json:"delivery_ref"`
		ActionContract string `json:"action_contract_address"`
		ArgumentShape  string `json:"argument_shape_ref"`
		Proposal       string `json:"proposal_ref"`
	} `json:"selection"`
}

type referenceSelectionResolver struct {
	selection admission.Fragment
	calls     int
	change    bool
	failure   error
}

//nolint:ireturn // The fixture uses the sealed participant action request.
func (r *referenceSelectionResolver) ResolveParticipantSelection(_ context.Context, _ binding.ParticipantDecisionSurfaceV2,
	_ ParticipantDecisionSelection, action runtimecontract.ParticipantActionRequest) (runtimecontract.ParticipantActionRequest, error) {
	r.calls++
	if r.failure != nil {
		return nil, r.failure
	}
	input, err := runtimecontract.ParticipantActionInputFor(action)
	if err != nil {
		return nil, err
	}
	input.ValidatedSelection = r.selection
	if r.change {
		input.ActionInstanceID = "action:replaced-by-resolver"
	}
	return runtimecontract.BindParticipantAction(input)
}

func TestParticipantServiceAdmitsReferenceDecisionSelectionAtLiveCut(t *testing.T) {
	fixture := prepareReferenceSelection(t, "agent")
	owner, store, service := fixture.owner, fixture.store, fixture.service
	identity, request, resolver := fixture.identity, fixture.request, fixture.resolver
	checkSelectionReadiness(t, owner, service, identity, request, resolver)
	checkStaleSelectionRefusesBeforeResolver(t, service, identity, request, resolver)
	checkSelectionCannotChangeSubmittedAction(t, service, identity, request, resolver)
	checkSelectionFailureKeepsCallbackDetailsPrivate(t, owner, store, identity, request)
	receipt, err := service.AdmitSelection(t.Context(), identity, request)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	state, _ := store.records[id].Status().State.Value()
	if state != stateSucceeded || resolver.calls != 2 {
		t.Fatalf("selection state = %s with %d authority calls", state, resolver.calls)
	}
}

type referenceSelectionFixture struct {
	owner    *runtimeOwner
	store    *startupStore
	service  ParticipantService
	identity policyTestIdentity
	request  ParticipantSelectionRequest
	resolver *referenceSelectionResolver
}

func prepareReferenceSelection(t *testing.T, implementationKind string) referenceSelectionFixture {
	t.Helper()
	owner, store := emptyOwner(t)
	var reference participantSelectionFixture
	readMaterializationFixture(t, "../../contract/admission/testdata/participant-decision-runtime-reference.json", &reference)
	if err := setField(&reference.Manifest.ImplementationKind, implementationKind); err != nil {
		t.Fatal(err)
	}
	store.snapshot.Snapshot = reference.Snapshot
	runtime, err := stub.NewParticipantRuntimeWithConfiguration(stub.Configuration{Clock: testStartupClock})
	if err != nil {
		t.Fatal(err)
	}
	owner.target.components.Participant = runtime
	implementation, err := admission.AdmitFragment(owner.validator, admission.ParticipantImplementationSelection, reference.Implementation, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	selection, err := admission.AdmitFragment(owner.validator, admission.ValidatedActionSelection, reference.ResolvedSelection, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	assurance, _ := reference.Surface.Assurance.Value()
	boundary, _ := assurance.ObservationBoundaryAddress.Value()
	input, err := runtimecontract.BindParticipantAction(runtimecontract.ParticipantActionInput{
		ParticipantAddress: governedTestParticipant, ActionContractAddress: reference.Selection.ActionContract,
		ObservationBoundaryAddress: boundary, ActionInstanceID: reference.ActionInstance,
		ImplementationManifest: reference.Manifest, ImplementationSelection: implementation,
		StateTransitionKind: "participant_action_admitted",
	})
	if err != nil {
		t.Fatal(err)
	}
	resolver := &referenceSelectionResolver{selection: selection}
	service, err := ParticipantServiceFor(owner, resolver)
	if err != nil {
		t.Fatal(err)
	}
	identity := policyTestIdentity{startupIdentity("operator"), governedTestParticipant, "controller:red"}
	request := ParticipantSelectionRequest{Surface: reference.Surface, Action: input, IdempotencyKey: "typed-v2-selection",
		Selection: ParticipantDecisionSelection{SurfaceID: reference.Selection.SurfaceID, ParticipantViewDigest: reference.Selection.ViewDigest,
			DeliveryRef: reference.Selection.DeliveryRef, ActionContractAddress: reference.Selection.ActionContract,
			ArgumentShapeRef: reference.Selection.ArgumentShape, ProposalRef: reference.Selection.Proposal, DecisionEpoch: reference.Selection.DecisionEpoch}}
	return referenceSelectionFixture{owner: owner, store: store, service: service, identity: identity, request: request, resolver: resolver}
}

func TestRuntimeParticipantSelectionPreservesActionAcrossImplementationKinds(t *testing.T) {
	agent := observeImplementationKind(t, "agent")
	proxy := observeImplementationKind(t, "human-control-proxy")
	if !sameWire(agent, proxy) {
		t.Fatal("changing the admitted implementation kind changed the selected action history")
	}
}

func observeImplementationKind(t *testing.T, kind string) json.RawMessage {
	t.Helper()
	fixture := prepareReferenceSelection(t, kind)
	prior, _ := fixture.store.snapshot.Snapshot.ParticipantBehaviorHistory.Value()
	priorHistory := prior[governedTestParticipant]
	input, err := runtimecontract.ParticipantActionInputFor(fixture.request.Action)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := fixture.service.AdmitSelection(t.Context(), fixture.identity, fixture.request)
	if err != nil {
		t.Fatalf("%s could not admit the recorded selection: %v", kind, err)
	}
	id, _ := receipt.OperationId.Value()
	state, _ := fixture.store.records[id].Status().State.Value()
	histories, _ := fixture.store.snapshot.Snapshot.ParticipantBehaviorHistory.Value()
	history := histories[governedTestParticipant]
	want := []string{"action_attempted", "state_transition_recorded", "observation_emitted"}
	if state != stateSucceeded || fixture.resolver.calls != 1 || len(history) != len(priorHistory)+len(want) ||
		len(priorHistory) != 0 && !sameWire(history[:len(priorHistory)], priorHistory) {
		t.Fatalf("%s did not retain exactly one new action at the delivered cut: state %s, %d events", kind, state, len(history))
	}
	for i, event := range history[len(priorHistory):] {
		kind, _ := event.EventType.Value()
		instance, _ := event.ActionInstanceId.Value()
		contract, _ := event.ActionContractAddress.Value()
		if string(kind) != want[i] || instance != input.ActionInstanceID || !sameCarrier(contract, input.ActionContractAddress) {
			t.Fatalf("new action event %d does not bind to %s: %s %s %s", i, input.ActionInstanceID, kind, instance, contract)
		}
	}
	return marshalControlWitness(history)
}

func checkSelectionFailureKeepsCallbackDetailsPrivate(t *testing.T, owner *runtimeOwner, store *startupStore,
	identity policyTestIdentity, request ParticipantSelectionRequest) {
	t.Helper()
	const private = "synthetic-private-callback-detail"
	assurance, _ := request.Surface.Assurance.Value()
	audience, _ := assurance.AudienceScopeRef.Value()
	request.Evidence = &CrossingEvidence{AudienceScopeRef: audience, AuthorizationScope: "scope:selection"}
	actor := admissionBoundaryIdentity{startupIdentity: identity.startupIdentity, scopes: identity.AuthorizationScopes(),
		audiences: []ParticipantAudienceBinding{{identity.participant, audience}}}
	resolver := &referenceSelectionResolver{failure: errors.New(private)}
	service, err := ParticipantServiceFor(owner, resolver)
	if err != nil {
		t.Fatal(err)
	}
	owner.crossing = &crossingFixture{}
	defer func() { owner.crossing = nil }()
	before, records, audit := store.snapshot, len(store.records), len(store.events)
	receipt, err := service.AdmitSelection(t.Context(), actor, request)
	category, _ := fault.CategoryOf(err)
	if category != fault.Conflict || strings.Contains(err.Error(), private) || receipt.OperationId.Present() || resolver.calls != 1 {
		t.Fatalf("selection did not safely refuse the failed callback: %v", err)
	}
	if !sameWire(store.snapshot, before) || len(store.records) != records || len(store.events) != audit {
		t.Fatal("a failed selection changed the ledger, audit, or crossing history")
	}
}

func checkSelectionReadiness(t *testing.T, owner *runtimeOwner, service ParticipantService, identity policyTestIdentity,
	request ParticipantSelectionRequest, resolver *referenceSelectionResolver) {
	t.Helper()
	withoutResolver, err := ParticipantServiceFor(owner, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertSelectionRefused(t, withoutResolver, identity, request, fault.Conflict)
	assertSelectionRefused(t, service, nil, request, fault.Authorization)
	foreign := identity
	foreign.participant = "participant.foreign"
	assertSelectionRefused(t, service, foreign, request, fault.Authorization)
	owner.authority = &admissionBoundaryAuthority{}
	assertSelectionRefused(t, service, identity, request, fault.Authorization)
	owner.authority = startupAuthority{}
	malformed := request
	malformed.Action = nil
	assertSelectionRefused(t, service, identity, malformed, fault.Conflict)
	malformed = request
	malformed.Surface = binding.ParticipantDecisionSurfaceV2{}
	assertSelectionRefused(t, service, identity, malformed, fault.Conflict)
	malformed = request
	malformed.Selection.Arguments = map[string]json.RawMessage{"unsafe": json.RawMessage(`01`)}
	assertSelectionRefused(t, service, identity, malformed, fault.Conflict)
	checkSelectionBoundToRuntimeCut(t, owner, service, identity, request)
	if resolver.calls != 0 {
		t.Fatal("an invalid selection reached the resolver")
	}
}

func checkSelectionBoundToRuntimeCut(t *testing.T, owner *runtimeOwner, service ParticipantService, identity policyTestIdentity,
	request ParticipantSelectionRequest) {
	t.Helper()
	input, err := runtimecontract.ParticipantActionInputFor(request.Action)
	if err != nil {
		t.Fatal(err)
	}
	if err := owner.checkLiveSelection(binding.RuntimeSnapshotV1{}, request, input); !errors.Is(err, provider.ErrStaleBaseSnapshot) {
		t.Fatalf("selection without the referenced observation returned %v", err)
	}
	store := owner.store
	outage := errors.New("selection snapshot unavailable")
	owner.store = unavailableSnapshotStore{AtomicStore: store, err: outage}
	if _, err := service.AdmitSelection(t.Context(), identity, request); !errors.Is(err, outage) {
		t.Fatalf("selection without a snapshot returned %v", err)
	}
	owner.store = store
	owner.crossing = &crossingFixture{}
	assertSelectionRefused(t, service, identity, request, fault.Authorization)
	wrongAudience := governedTestIdentity{identity}
	request.Evidence = &CrossingEvidence{AudienceScopeRef: "audience:red"}
	assertSelectionRefused(t, service, wrongAudience, request, fault.Conflict)
	owner.crossing = nil
}

func assertSelectionRefused(t *testing.T, service ParticipantService, identity Identity, request ParticipantSelectionRequest, expected fault.Category) {
	t.Helper()
	receipt, err := service.AdmitSelection(t.Context(), identity, request)
	category, _ := fault.CategoryOf(err)
	if category != expected || receipt.OperationId.Present() {
		t.Fatalf("selection returned %v, want refusal in category %s", err, expected)
	}
}

func checkSelectionCannotChangeSubmittedAction(t *testing.T, service ParticipantService, identity Identity, request ParticipantSelectionRequest,
	resolver *referenceSelectionResolver) {
	t.Helper()
	for _, identity := range []Identity{startupIdentity("operator"), identity} {
		candidate := request
		candidate.Evidence = &CrossingEvidence{AudienceScopeRef: "audience:foreign"}
		if _, err := service.AdmitSelection(t.Context(), identity, candidate); err == nil || resolver.calls != 0 {
			t.Fatalf("selection accepted evidence outside installed crossing authority: %v", err)
		}
	}
	resolver.change = true
	if _, err := service.AdmitSelection(t.Context(), identity, request); err == nil || resolver.calls != 1 {
		t.Fatalf("selection resolver replaced the original action: %v", err)
	}
	resolver.change = false
}

func checkStaleSelectionRefusesBeforeResolver(t *testing.T, service ParticipantService, identity Identity, request ParticipantSelectionRequest,
	resolver *referenceSelectionResolver) {
	t.Helper()
	request.Selection.DecisionEpoch++
	if _, err := service.AdmitSelection(t.Context(), identity, request); err == nil || resolver.calls != 0 {
		t.Fatalf("stale decision reached the authority resolver: %v", err)
	}
}
