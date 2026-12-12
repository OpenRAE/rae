package control

import "slices"

// executionBinding is the compiled interaction footprint of one action.
// The batch scheduler and hosted tool grants use the same conflict rule.
type executionBinding struct {
	Action                 string      `json:"action_contract_address"`
	SharedState            []string    `json:"shared_state_refs"`
	RelatedActions         []string    `json:"related_action_contract_addresses"`
	CommutativeSharedState []string    `json:"commutative_shared_state_refs"`
	CommutativeActions     []string    `json:"commutative_related_action_contract_addresses"`
	SharedStateRules       [][2]string `json:"shared_state_merge_rules"`
	RelatedActionRules     [][2]string `json:"related_action_merge_rules"`
}

// interactionsConflict reports whether two actions may not overlap. Actions
// conflict when their footprints relate them or share state, unless both
// declare commutativity or the same governed merge rule. A missing footprint
// declares no interaction.
func interactionsConflict(left, right *executionBinding) bool {
	if left == nil || right == nil {
		return false
	}
	return relatedActionsConflict(left, right) || sharedStateConflicts(left, right)
}

func relatedActionsConflict(left, right *executionBinding) bool {
	if !slices.Contains(left.RelatedActions, right.Action) && !slices.Contains(right.RelatedActions, left.Action) {
		return false
	}
	if slices.Contains(left.CommutativeActions, right.Action) && slices.Contains(right.CommutativeActions, left.Action) {
		return false
	}
	rule, declared := mergeRule(left.RelatedActionRules, right.Action)
	other, otherDeclared := mergeRule(right.RelatedActionRules, left.Action)
	return !declared || !otherDeclared || rule != other
}

func sharedStateConflicts(left, right *executionBinding) bool {
	for _, ref := range left.SharedState {
		if !slices.Contains(right.SharedState, ref) {
			continue
		}
		if slices.Contains(left.CommutativeSharedState, ref) && slices.Contains(right.CommutativeSharedState, ref) {
			continue
		}
		rule, declared := mergeRule(left.SharedStateRules, ref)
		other, otherDeclared := mergeRule(right.SharedStateRules, ref)
		if !declared || !otherDeclared || rule != other {
			return true
		}
	}
	return false
}

// mergeRule returns the last rule for key, as a Python dict built from pairs does.
func mergeRule(rules [][2]string, key string) (string, bool) {
	rule, found := "", false
	for _, pair := range rules {
		if pair[0] == key {
			rule, found = pair[1], true
		}
	}
	return rule, found
}

// actionBinding resolves the single footprint of the action at index. It
// returns nil when the action declares no footprint.
func (policy scheduledPolicy) actionBinding(index int64) (*executionBinding, error) {
	if len(policy.Actions) == 0 || index < 0 {
		return nil, schedulingUnavailable()
	}
	action := policy.Actions[index%int64(len(policy.Actions))]
	var found *executionBinding
	for i := range policy.Execution {
		if policy.Execution[i].Action != action {
			continue
		}
		if found != nil {
			return nil, schedulingUnavailable()
		}
		found = &policy.Execution[i]
	}
	return found, nil
}
