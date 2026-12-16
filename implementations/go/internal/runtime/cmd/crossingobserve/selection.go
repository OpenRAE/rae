package main

import (
	"context"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

type observerDecision struct {
	Snapshot       binding.RuntimeSnapshotV1                   `json:"snapshot"`
	Surface        binding.ParticipantDecisionSurfaceV2        `json:"surface"`
	Manifest       binding.ParticipantImplementationManifestV1 `json:"manifest"`
	Implementation map[string]any                              `json:"implementation"`
	Resolved       map[string]any                              `json:"resolved_selection"`
	ActionInstance string                                      `json:"action_instance_id"`
	Selection      struct {
		Surface  string `json:"surface_id"`
		Epoch    int64  `json:"decision_epoch"`
		Digest   string `json:"participant_view_digest"`
		Delivery string `json:"delivery_ref"`
		Contract string `json:"action_contract_address"`
		Shape    string `json:"argument_shape_ref"`
		Proposal string `json:"proposal_ref"`
	} `json:"selection"`
}
type observerSelectionResolver struct{ selection admission.Fragment }

//nolint:ireturn // The callback contract returns a sealed action.
func (r observerSelectionResolver) ResolveParticipantSelection(_ context.Context, _ binding.ParticipantDecisionSurfaceV2, _ control.ParticipantDecisionSelection, action runtimecontract.ParticipantActionRequest) (runtimecontract.ParticipantActionRequest, error) {
	input, err := runtimecontract.ParticipantActionInputFor(action)
	if err != nil {
		return nil, err
	}
	input.ValidatedSelection = r.selection
	return runtimecontract.BindParticipantAction(input)
}
func (f *observerFixture) observeV2(ctx context.Context, mode string) (*crossingObservation, error) {
	var reference observerDecision
	if err := observerDecode(f.input.Decision, &reference); err != nil {
		return nil, err
	}
	validator, err := admission.New()
	if err != nil {
		return nil, err
	}
	implementation, err := admission.AdmitFragment(validator, admission.ParticipantImplementationSelection, reference.Implementation, observerLimits())
	if err != nil {
		return nil, err
	}
	selection, err := admission.AdmitFragment(validator, admission.ValidatedActionSelection, reference.Resolved, observerLimits())
	if err != nil {
		return nil, err
	}
	assurance, _ := reference.Surface.Assurance.Value()
	boundary, _ := assurance.ObservationBoundaryAddress.Value()
	action, err := runtimecontract.BindParticipantAction(runtimecontract.ParticipantActionInput{ParticipantAddress: observerParticipant, ActionContractAddress: reference.Selection.Contract, ObservationBoundaryAddress: boundary, ActionInstanceID: reference.ActionInstance, ImplementationManifest: reference.Manifest, ImplementationSelection: implementation, StateTransitionKind: "participant_action_admitted"})
	if err != nil {
		return nil, err
	}
	service, err := control.ParticipantServiceFor(f.plane, observerSelectionResolver{selection})
	if err != nil {
		return nil, err
	}
	request := control.ParticipantSelectionRequest{Surface: reference.Surface, Action: action, IdempotencyKey: "typed-v2-selection", Selection: control.ParticipantDecisionSelection{SurfaceID: reference.Selection.Surface, DecisionEpoch: reference.Selection.Epoch, ParticipantViewDigest: reference.Selection.Digest, DeliveryRef: reference.Selection.Delivery, ActionContractAddress: reference.Selection.Contract, ArgumentShapeRef: reference.Selection.Shape, ProposalRef: reference.Selection.Proposal}}
	evidence := observerEvidence()
	evidence.AudienceScopeRef = observerTextAudienceParticipantRedAgent
	request.Evidence = &evidence
	var identity control.Identity = f.identity
	switch mode {
	case "valid":
	case "missing-identity":
		identity = nil
	case "wrong-participant":
		identity = observerIdentity{participant: "participant.foreign"}
	case "stale-epoch":
		request.Selection.DecisionEpoch++
	default:
		return nil, errObservation
	}
	observed, err := f.capture(ctx, "plain", "p0", "admit_participant_decision_surface_selection_v2", func(session context.Context) (binding.OperationReceiptV1, error) {
		return service.AdmitSelection(session, identity, request)
	})
	if err == nil {
		observed.Binding["episode"] = "episode-1"
		observed.Binding["audience"] = observerTextAudienceParticipantRedAgent
	}
	return observed, err
}
