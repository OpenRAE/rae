package provider

import (
	"encoding/json"
	"maps"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

const (
	deliveryInvocationContract  = "participant-delivery-invocation/v1"
	deliveryInvocationKeyPrefix = "delivery-invocation:"
	compositionPhaseKind        = "composition-phase"
)

// deliveryInvocationPayload returns the payload of a delivery invocation record, or nil.
func deliveryInvocationPayload(raw json.RawMessage) map[string]any {
	var envelope struct {
		Contract string          `json:"contract_id"`
		Payload  json.RawMessage `json:"payload"`
	}
	if raw == nil || decodeDecisionFields(raw, &envelope) != nil || envelope.Contract != deliveryInvocationContract {
		return nil
	}
	value, err := ingress.Parse(envelope.Payload, recordLimits(), ingress.Object)
	if err != nil {
		return nil
	}
	payload, _ := value.(map[string]any)
	return payload
}

// validDeliveryInvocationRecord checks a runtime-owned delivery invocation.
// The binding names this operation and its retry key names the delivery.
// The outcome appears only with a terminal state.
func validDeliveryInvocationRecord(owner *admission.Validator, input operationWire, context OperationAdmissionContext) bool {
	payload := deliveryInvocationPayload(input.ParticipantResult)
	binding, _ := payload["binding"].(map[string]any)
	if binding == nil || context.OperationKind != compositionPhaseKind || input.Invocation != nil || input.Workflow != nil || input.Inject != nil {
		return false
	}
	raw, err := json.Marshal(binding)
	if err != nil || owner.CheckPortable("participant-delivery-invocation-context-v1", raw, recordLimits()) != nil {
		return false
	}
	operation, _ := input.Receipt.OperationId.Value()
	delivery, _ := binding["delivery_operation_ref"].(string)
	if binding["invocation_id"] != operation || input.IdempotencyKey != deliveryInvocationKeyPrefix+delivery {
		return false
	}
	state, _ := input.Status.State.Value()
	outcome, settled := payload["outcome"]
	members := 1
	if settled {
		members++
	}
	if settled == (state == stateAccepted || state == stateRunning) || len(payload) != members {
		return false
	}
	if !settled || outcome == nil {
		return true
	}
	raw, err = json.Marshal(outcome)
	return err == nil && owner.CheckPortable("participant-delivery-invocation-outcome-v1", raw, recordLimits()) == nil
}

// deliveryInvocationExtends keeps the delivery invocation binding of a record fixed.
func deliveryInvocationExtends(before, after json.RawMessage) bool {
	prior, next := deliveryInvocationPayload(before), deliveryInvocationPayload(after)
	if prior == nil && next == nil {
		return true
	}
	return prior != nil && next != nil && sameWire(prior["binding"], next["binding"])
}

// deliveryOriginMatches reports whether a tool claim names the delivery invocation of parent.
func deliveryOriginMatches(binding, claim map[string]any) bool {
	selection, _ := binding["implementation_selection"].(map[string]any)
	delivery, _ := binding["delivery"].(map[string]any)
	return claim != nil && selection != nil && delivery != nil &&
		claim["invocation_action_instance_id"] == binding["invocation_id"] && claim["participant_address"] == delivery["participant_address"] &&
		claim["episode_id"] == delivery["episode_id"] && claim["participant_implementation_ref"] == selection["manifest_ref"] &&
		claim["execution_scope_ref"] == binding["execution_scope_ref"] && sameWire(claim["execution_generation"], binding["execution_generation"])
}

// validDeliveryTool checks the retained admission of a delivery tool action.
// The admission passes every portable admission check, binds this operation
// and the claim coordinates and has no result.
func validDeliveryTool(value any, claim map[string]any, operation string) bool {
	retained, _ := value.(map[string]any)
	ordinal, ok := retained["admission_ordinal"].(json.Number)
	number, err := ordinal.Int64()
	if !ok || err != nil || number < 0 || len(retained) != 2 {
		return false
	}
	request, ok := retainedDeliveryAdmission(retained["admission"])
	if !ok {
		return false
	}
	input := request.Input()
	selection, _ := input.ImplementationSelection.Document().(map[string]any)
	claimed, _ := claim["execution_generation"].(json.Number)
	generation, err := claimed.Int64()
	return err == nil && input.ExecutionScopeRef != nil && input.ActionInstanceID == operation && input.ParticipantAddress == claim["participant_address"] &&
		*input.ExecutionScopeRef == claim["execution_scope_ref"] && *input.ExecutionGeneration == generation &&
		selection["manifest_ref"] == claim["participant_implementation_ref"] && input.ActionResult == nil
}

// retainedDeliveryAdmission admits the retained wire form of one admission request.
//
//nolint:ireturn // The admitted request is the portable role interface of contract/runtime.
func retainedDeliveryAdmission(value any) (runtimecontract.ParticipantActionRequest, bool) {
	raw, err := json.Marshal(value)
	if err != nil || value == nil {
		return nil, false
	}
	request, err := runtimecontract.UnmarshalParticipantAction(raw)
	return request, err == nil
}

// deliveryToolExtends keeps a retained delivery tool binding fixed. Only the
// dispatch from accepted to running can bind new temporal evidence.
func deliveryToolExtends(before, after OperationRecordData) bool {
	prior, next := toolActionPayload(before.ParticipantResult), toolActionPayload(after.ParticipantResult)
	original, hasOriginal := prior["delivery_tool"].(map[string]any)
	updated, hasUpdated := next["delivery_tool"].(map[string]any)
	if !hasOriginal && !hasUpdated {
		return true
	}
	if !hasOriginal || !hasUpdated || !sameWire(original["admission_ordinal"], updated["admission_ordinal"]) {
		return false
	}
	from, _ := before.Status.State.Value()
	to, _ := after.Status.State.Value()
	first, _ := original["admission"].(map[string]any)
	second, _ := updated["admission"].(map[string]any)
	if from == stateAccepted && to == stateRunning && first != nil && second != nil {
		bound := maps.Clone(second)
		bound["temporal_evidence"] = first["temporal_evidence"]
		return sameWire(first, bound)
	}
	return sameWire(first, second)
}

// deliveryParentAllows checks a tool claim against a delivery invocation
// parent. The claim must come from that invocation and retain its admission.
// It reports false when parent is not a delivery invocation.
func deliveryParentAllows(parent, candidate OperationRecord) (bool, bool) {
	binding, _ := deliveryInvocationPayload(OperationData(parent).ParticipantResult)["binding"].(map[string]any)
	if binding == nil {
		return false, false
	}
	payload := toolActionPayload(OperationData(candidate).ParticipantResult)
	_, retained := payload["delivery_tool"]
	scope, context := candidate.AdmissionContext(), parent.AdmissionContext()
	state, _ := parent.Status().State.Value()
	return true, retained && deliveryOriginMatches(binding, toolActionClaimFields(payload)) && state == stateRunning &&
		context.OperationKind == compositionPhaseKind && context.ActorID == scope.ActorID && context.TargetScope == scope.TargetScope &&
		context.RunScope == scope.RunScope && sameWire(context.AuthorizationScope, scope.AuthorizationScope)
}
