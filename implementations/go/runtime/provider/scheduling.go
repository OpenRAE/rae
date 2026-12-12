package provider

import (
	"encoding/json"
	"strings"
)

// Scheduling links are private operation-ledger evidence. They are separate
// from published result contracts and remain immutable through settlement.
func validSchedulingLink(input operationWire, context OperationAdmissionContext, contract string, raw json.RawMessage) bool {
	var link struct {
		Commitment  string  `json:"request_commitment"`
		Policy      string  `json:"policy_address"`
		Participant string  `json:"participant_address"`
		Episode     string  `json:"episode_id"`
		Instance    string  `json:"action_instance_id"`
		Generation  *int64  `json:"execution_generation"`
		Parent      *string `json:"parent_operation_id"`
	}
	if decodeDecisionFields(raw, &link) != nil || link.Commitment != context.RequestCommitment || !validDigest(link.Commitment) || !sameOptional(link.Parent, context.ParentOperationID) {
		return false
	}
	if contract == schedulingPassV1 {
		return context.OperationKind == compositionPhaseKind && link.Policy == "" && link.Participant == "" && link.Episode == "" && link.Instance == "" && link.Generation == nil
	}
	return context.OperationKind == participantActionKind && context.ParentOperationID != nil && strings.HasPrefix(input.IdempotencyKey, "scheduled:") && strings.HasPrefix(link.Policy, "participant.autonomous-execution.") && strings.HasPrefix(link.Participant, "participant.behavior.") && link.Episode != "" && link.Instance != "" && link.Generation != nil && *link.Generation >= 0
}

func schedulingLinkContract(raw json.RawMessage) bool {
	var envelope struct {
		Contract string `json:"contract_id"`
	}
	return json.Unmarshal(raw, &envelope) == nil && (envelope.Contract == "participant-scheduling-dispatch/v1" || envelope.Contract == schedulingPassV1)
}
