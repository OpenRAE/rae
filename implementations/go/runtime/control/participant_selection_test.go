package control

import (
	"context"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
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
}

//nolint:ireturn // The fixture uses the sealed participant action request.
func (r *referenceSelectionResolver) ResolveParticipantSelection(_ context.Context, _ binding.ParticipantDecisionSurfaceV2,
	_ ParticipantDecisionSelection, action runtimecontract.ParticipantActionRequest) (runtimecontract.ParticipantActionRequest, error) {
	r.calls++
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
	owner, store := emptyOwner(t)
	var reference participantSelectionFixture
	readMaterializationFixture(t, "../../contract/admission/testdata/participant-decision-runtime-reference.json", &reference)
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
	checkStaleSelectionRefusesBeforeResolver(t, service, identity, request, resolver)
	checkSelectionCannotChangeSubmittedAction(t, service, identity, request, resolver)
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
