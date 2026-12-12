package provider

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

const (
	toolActionContract  = "participant-invocation-tool-action/v1"
	toolActionKeyPrefix = "invocation-tool-action:"
	toolActionIDPrefix  = "participant-tool-action-"
)

var toolCallPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

// toolActionClaimKeys returns the claim-time binding fields of one hosted tool action.
func toolActionClaimKeys() []string {
	return []string{
		"kind", "tool_call_id", "invocation_action_instance_id", "participant_address", "episode_id",
		"participant_implementation_ref", "tool_affordance_address", "action_contract_address",
		"observation_boundary_address", "target_addresses", "execution_scope_ref", "execution_generation",
	}
}

// toolSettlementState returns the terminal record state of one tool settlement.
func toolSettlementState(settlement string) (string, bool) {
	switch settlement {
	case "completed":
		return stateSucceeded, true
	case "withheld":
		return "cancelled", true
	case stateIndeterminate:
		return stateIndeterminate, true
	default:
		return "", false
	}
}

// toolActionID derives the runtime-issued identity of one tool call inside one
// invocation. Episode and generation take part because an outer action
// identity can repeat after a shared-clock reset.
func toolActionID(invocation, episode string, generation int64, toolCall string) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{invocation, episode, strconv.FormatInt(generation, 10), toolCall}, "\x00")))
	return toolActionIDPrefix + hex.EncodeToString(sum[:])
}

// toolActionPayload returns the payload of a hosted tool-action record, or nil.
func toolActionPayload(raw json.RawMessage) map[string]any {
	var envelope struct {
		Contract string          `json:"contract_id"`
		Payload  json.RawMessage `json:"payload"`
	}
	if raw == nil || decodeDecisionFields(raw, &envelope) != nil || envelope.Contract != toolActionContract {
		return nil
	}
	value, err := ingress.Parse(envelope.Payload, recordLimits(), ingress.Object)
	if err != nil {
		return nil
	}
	payload, _ := value.(map[string]any)
	return payload
}

// toolActionClaimFields returns exactly the claim-time fields of payload.
func toolActionClaimFields(payload map[string]any) map[string]any {
	claim := make(map[string]any, len(toolActionClaimKeys()))
	for _, key := range toolActionClaimKeys() {
		value, found := payload[key]
		if !found {
			return nil
		}
		claim[key] = value
	}
	return claim
}

// validToolActionRecord checks a hosted tool-action child record. The claim
// fields bind the request commitment, the derived operation identity and the
// retry key. Settlement fields appear only with their terminal state.
func validToolActionRecord(owner *admission.Validator, input operationWire, context OperationAdmissionContext, raw json.RawMessage) bool {
	payload := toolActionPayload(raw)
	claim := toolActionClaimFields(payload)
	if claim == nil || context.OperationKind != participantActionKind || context.ParentOperationID == nil ||
		input.Invocation != nil || input.Workflow != nil || input.Inject != nil {
		return false
	}
	id, generation, ok := toolActionIdentity(claim)
	operation, _ := input.Receipt.OperationId.Value()
	if !ok || operation != id || input.IdempotencyKey != toolActionKeyPrefix+id {
		return false
	}
	bound, err := canonical(claim)
	if err != nil || context.RequestCommitment != digest.SHA256(bound) || generation < 0 {
		return false
	}
	state, _ := input.Status.State.Value()
	return validToolExtras(owner, payload, string(state), operation)
}

// toolActionIdentity checks the claim field types and derives the identity.
func toolActionIdentity(claim map[string]any) (string, int64, bool) {
	text := map[string]string{}
	for _, key := range toolActionClaimKeys() {
		if key == "target_addresses" || key == "execution_generation" {
			continue
		}
		value, ok := claim[key].(string)
		if !ok || !validText(value, 512) {
			return "", 0, false
		}
		text[key] = value
	}
	number, ok := claim["execution_generation"].(json.Number)
	generation, err := number.Int64()
	if !ok || err != nil || text["kind"] != toolActionContract || !toolCallPattern.MatchString(text["tool_call_id"]) || !validToolTargets(claim["target_addresses"]) {
		return "", 0, false
	}
	return toolActionID(text["invocation_action_instance_id"], text["episode_id"], generation, text["tool_call_id"]), generation, true
}

func validToolTargets(value any) bool {
	targets, ok := value.([]any)
	if !ok || len(targets) == 0 || len(targets) > 1024 {
		return false
	}
	seen := map[string]bool{}
	for _, target := range targets {
		text, ok := target.(string)
		if !ok || !validText(text, 512) || seen[text] {
			return false
		}
		seen[text] = true
	}
	return true
}

// validToolExtras admits only the settlement and delivery fields after the claim.
func validToolExtras(owner *admission.Validator, payload map[string]any, state, operation string) bool {
	extra := 0
	settlement, settled := payload["settlement"].(string)
	result, hasResult := payload["action_result"]
	if settled != hasResult || settled && settledToolState(settlement) != state {
		return false
	}
	if settled {
		extra += 2
		if _, err := admission.AdmitFragment(owner, admission.ParticipantActionResult, result, recordLimits()); err != nil {
			return false
		}
	}
	if delivery, found := payload["delivery_tool"]; found {
		if !validDeliveryTool(delivery, toolActionClaimFields(payload), operation) {
			return false
		}
		extra++
	}
	return len(payload) == len(toolActionClaimKeys())+extra
}

// toolActionExtends keeps the claim of a tool-action record fixed. A
// settlement, once retained, does not change. deliveryToolExtends owns the
// rule for a retained delivery admission.
func toolActionExtends(before, after json.RawMessage) bool {
	prior := toolActionPayload(before)
	if prior == nil {
		return true
	}
	next := toolActionPayload(after)
	if next == nil || !sameWire(toolActionClaimFields(prior), toolActionClaimFields(next)) {
		return false
	}
	_, settled := prior["settlement"]
	return !settled || sameWire(prior, next)
}

// checkToolActionParent requires a hosted tool-action claim to name a running
// composition-phase parent with the same actor, authority, target and run.
// A delivery invocation parent admits only its own tool claims with a
// retained delivery admission.
func checkToolActionParent(candidate OperationRecord, records []OperationRecord) error {
	data := OperationData(candidate)
	if toolActionPayload(data.ParticipantResult) == nil {
		return nil
	}
	scope := candidate.AdmissionContext()
	for _, record := range records {
		if record == nil {
			continue
		}
		id, _ := record.Receipt().OperationId.Value()
		if scope.ParentOperationID == nil || id != *scope.ParentOperationID {
			continue
		}
		if delivery, allowed := deliveryParentAllows(record, candidate); delivery {
			if allowed {
				return nil
			}
			return ErrConflict
		}
		parent := record.AdmissionContext()
		state, _ := record.Status().State.Value()
		if state == stateRunning && parent.OperationKind == compositionPhaseKind && parent.ActorID == scope.ActorID &&
			parent.TargetScope == scope.TargetScope && parent.RunScope == scope.RunScope &&
			sameWire(parent.AuthorizationScope, scope.AuthorizationScope) {
			return nil
		}
		return ErrConflict
	}
	return ErrConflict
}

// settledToolState returns the terminal record state of a settlement, or an
// empty state for an unknown settlement.
func settledToolState(settlement string) string {
	state, _ := toolSettlementState(settlement)
	return state
}
