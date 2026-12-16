package control

import (
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

// Approval applicability belongs to the installed control model and retained
// history. An optional caller-supplied selection cannot disable this boundary.
// Until this entry can validate linked approval, applicable actions stay closed.
func (p *runtimeOwner) governedMixedControlRequiresApproval(input runtimecontract.ParticipantActionInput, snapshot binding.RuntimeSnapshotV1) bool {
	if p.mixed == nil {
		return false
	}
	if input.ValidatedSelection != nil || len(p.mixed.legacy) != 0 {
		return true
	}
	rows, ok := p.mixed.model.Document()["behavior_specifications"].(map[string]any)
	if !ok || governedModelRequiresApproval(rows, input.ParticipantAddress) {
		return true
	}
	histories, _ := snapshot.ParticipantControlHistory.Value()
	for _, raw := range histories[input.ParticipantAddress] {
		var row retainedControl
		if json.Unmarshal(raw, &row) != nil || governedApprovalKind(row.Details[keyKind]) {
			return true
		}
	}
	return false
}

func governedModelRequiresApproval(rows map[string]any, participant string) bool {
	owned := 0
	for _, row := range rows {
		fields, _ := row.(map[string]any)
		if fields["mixed_control_participant_address"] != participant {
			continue
		}
		owned++
		var spec controlSpecification
		if owned > 1 || encodeTo(row, &spec) != nil || governedTransitionsRequireApproval(spec.Transitions) {
			return true
		}
		if len(spec.Policy) == 0 || string(spec.Policy) == jsonNull {
			continue
		}
		var policy controlPolicy
		if json.Unmarshal(spec.Policy, &policy) != nil {
			return true
		}
		// A reusable permission is not an occurrence. Retained proposals are checked
		// by the caller independently of optional client selection evidence.
		if policy.Form != "reusable-policy" && governedTransitionsRequireApproval(policy.Transitions) {
			return true
		}
	}
	return false
}

func governedTransitionsRequireApproval(transitions []controlTransition) bool {
	for _, transition := range transitions {
		if governedApprovalKind(transition.Kind) {
			return true
		}
	}
	return false
}

func governedApprovalKind(kind any) bool {
	switch kind {
	case proposalKind, "approval", "denial":
		return true
	default:
		return false
	}
}
