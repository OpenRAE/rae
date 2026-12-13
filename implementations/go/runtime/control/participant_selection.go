package control

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func (s *participantService) AdmitSelection(ctx context.Context, identity Identity, request ParticipantSelectionRequest) (binding.OperationReceiptV1, error) {
	return valueFree(s.admitSelection(ctx, identity, request))
}

func (s *participantService) admitSelection(ctx context.Context, identity Identity, request ParticipantSelectionRequest) (binding.OperationReceiptV1, error) {
	p := s.owner
	if request.Evidence != nil {
		request.Evidence = new(*request.Evidence)
	}
	if err := p.authorize(ctx, identity, participantActionKind); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if !componentPresent(s.decision) || !componentPresent(p.target.components.Participant) {
		return binding.OperationReceiptV1{}, fault.New(fault.Conflict, "runtime-participant-decision-authority-unavailable", nil)
	}
	input, err := runtimecontract.ParticipantActionInputFor(request.Action)
	if err != nil {
		return binding.OperationReceiptV1{}, invalidParticipantSelection()
	}
	if authErr := p.authorizeSelection(identity, input.ParticipantAddress, request.Evidence); authErr != nil {
		return binding.OperationReceiptV1{}, authErr
	}
	cut, err := p.loadSnapshot(ctx)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if checkErr := p.checkLiveSelection(cut.Snapshot, request, input); checkErr != nil {
		return binding.OperationReceiptV1{}, invalidParticipantSelection()
	}
	bound, err := s.resolveSelection(ctx, request, input)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	command, err := participantSelectionCommand(bound, request.Evidence)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	return p.Submit(ctx, identity, Request{Command: command, IdempotencyKey: request.IdempotencyKey, BaseSnapshot: &cut.Snapshot})
}

func (p *runtimeOwner) authorizeSelection(identity Identity, participant string, evidence *CrossingEvidence) error {
	if componentPresent(p.crossing) {
		if evidence == nil {
			return participantViewForbidden()
		}
		_, err := actionController(identity, participant, evidence.AudienceScopeRef)
		return err
	}
	if evidence != nil || !hasParticipantScope(identityScopes(identity), participant) {
		return participantViewForbidden()
	}
	return nil
}

//nolint:ireturn // Only the existing command constructors mint submission authority.
func participantSelectionCommand(action runtimecontract.ParticipantActionRequest, evidence *CrossingEvidence) (Command, error) {
	if evidence != nil {
		return GovernedParticipantActionCommand(action, *evidence)
	}
	return ParticipantCommand(ParticipantCommandInput{Action: action})
}

//nolint:ireturn // The resolver returns the contract-owned sealed action request.
func (s *participantService) resolveSelection(ctx context.Context, request ParticipantSelectionRequest,
	input runtimecontract.ParticipantActionInput) (runtimecontract.ParticipantActionRequest, error) {
	if admission.CheckTransportTree(request.Selection.Arguments, snapshotLimits()) != nil {
		return nil, invalidParticipantSelection()
	}
	raw, err := json.Marshal(request.Selection.Arguments)
	if err != nil || len(raw) > snapshotLimits().MaxBytes {
		return nil, invalidParticipantSelection()
	}
	selection := request.Selection
	selection.Arguments = nil
	if json.Unmarshal(raw, &selection.Arguments) != nil {
		return nil, invalidParticipantSelection()
	}
	var surface binding.ParticipantDecisionSurfaceV2
	if copyErr := encodeTo(request.Surface, &surface); copyErr != nil {
		return nil, invalidParticipantSelection()
	}
	p := s.owner
	// The resolver supplies evidence. The runtime binds the returned carrier to the original action.
	bound, err := boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) (runtimecontract.ParticipantActionRequest, error) {
		return s.decision.ResolveParticipantSelection(ctx, surface, selection, request.Action)
	})
	actual, actualErr := runtimecontract.ParticipantActionInputFor(bound)
	if err != nil || actualErr != nil || !selectionMatchesBinding(selection, actual.ValidatedSelection) {
		return nil, invalidParticipantSelection()
	}
	actual.ValidatedSelection, input.ValidatedSelection = nil, nil
	if actual.RequiresTerminalOutcome != input.RequiresTerminalOutcome ||
		!sameWire(participantFragmentDocument(actual.ActionResult), participantFragmentDocument(input.ActionResult)) ||
		!sameWire(participantActionArguments(actual), participantActionArguments(input)) {
		return nil, invalidParticipantSelection()
	}
	return bound, nil
}

func selectionMatchesBinding(selection ParticipantDecisionSelection, value admission.Fragment) bool {
	if admission.CheckFragment(value, admission.ValidatedActionSelection) != nil {
		return false
	}
	doc, _ := value.Document().(map[string]any)
	return doc[keyActionContractAddress] == selection.ActionContractAddress && doc["argument_shape_ref"] == selection.ArgumentShapeRef &&
		doc["proposal_ref"] == selection.ProposalRef
}

func (p *runtimeOwner) checkLiveSelection(snapshot binding.RuntimeSnapshotV1, request ParticipantSelectionRequest,
	input runtimecontract.ParticipantActionInput) error {
	raw, err := json.Marshal(request.Surface)
	if err != nil || p.validator.CheckPortable("participant-decision-surface-v2", raw, snapshotLimits()) != nil {
		return invalidParticipantSelection()
	}
	surface, err := transportObject(request.Surface)
	if err != nil {
		return invalidParticipantSelection()
	}
	view, _ := surface["participant_view"].(map[string]any)
	assurance, _ := surface["assurance"].(map[string]any)
	delivery, _ := surface["delivery"].(map[string]any)
	selection := request.Selection
	if surface["surface_state"] != "delivered" || delivery == nil || !validReference(selection.ProposalRef) ||
		view["surface_id"] != selection.SurfaceID || view[keyParticipantAddress] != input.ParticipantAddress ||
		!matchesDecisionInteger(view["decision_epoch"], selection.DecisionEpoch) || assurance["participant_view_digest"] != selection.ParticipantViewDigest ||
		delivery["delivery_ref"] != selection.DeliveryRef || input.ActionContractAddress != selection.ActionContractAddress ||
		assurance[keyObservationBoundaryAddress] != input.ObservationBoundaryAddress {
		return invalidParticipantSelection()
	}
	if request.Evidence != nil && assurance[keyAudienceScopeRef] != request.Evidence.AudienceScopeRef {
		return invalidParticipantSelection()
	}
	implementation, _ := participantFragmentDocument(input.ImplementationSelection).(map[string]any)
	versions, _ := implementation["participant_contract_versions"].([]any)
	if implementation["selected_decision_surface_mode"] != view["decision_control_mode"] ||
		!slices.Contains(versions, any("participant-decision-surface-v2")) || !surfaceAllowsSelection(view, selection) {
		return invalidParticipantSelection()
	}
	anchor, err := json.Marshal(assurance["derivation_anchor"])
	if err != nil {
		return invalidParticipantSelection()
	}
	if _, err := processor.ParticipantDecisionAnchorOrder(snapshot, input.ParticipantAddress, anchor, selection.DecisionEpoch); err != nil {
		return provider.ErrStaleBaseSnapshot
	}
	return nil
}

func surfaceAllowsSelection(view map[string]any, selection ParticipantDecisionSelection) bool {
	entries, _ := view["action_entries"].([]any)
	form, _ := view["form"].(map[string]any)
	for _, candidate := range entries {
		entry, _ := candidate.(map[string]any)
		if entry[keyActionContractAddress] != selection.ActionContractAddress {
			continue
		}
		if entry["eligibility"] != controlEligible || entry["support"] != "supported" || entry["selection_shape_ref"] != selection.ArgumentShapeRef {
			return false
		}
		switch form["surface_form"] {
		case "candidate_action_set":
			items, _ := form["candidate_entry_ids"].([]any)
			return slices.Contains(items, entry["entry_id"])
		case "constrained_form":
			return form["action_entry_id"] == entry["entry_id"] && form["argument_shape_ref"] == selection.ArgumentShapeRef
		case "open_ended_generation":
			items, _ := form["allowed_action_contract_addresses"].([]any)
			return slices.Contains(items, any(selection.ActionContractAddress)) && form["argument_shape_ref"] == selection.ArgumentShapeRef
		}
	}
	return false
}

func matchesDecisionInteger(value any, want int64) bool {
	number, ok := value.(json.Number)
	return ok && decisionNumber(number) == want
}

func decisionNumber(value json.Number) int64 {
	n, err := value.Int64()
	if err != nil {
		return -1
	}
	return n
}

func invalidParticipantSelection() error {
	return fault.New(fault.Conflict, "runtime-participant-decision-selection-invalid", nil)
}
