package control

import (
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

type planResultAuthority struct {
	domain     string
	operations map[string]any
	reported   map[string]bool
	success    bool
}

func planResultMatches(plan any, prior binding.RuntimeSnapshotV1, result runtimecontract.ApplyResult) bool {
	var domain string
	switch plan.(type) {
	case binding.ProvisioningPlanV1:
		domain = provisioningDomain
	case binding.OrchestrationPlanV1:
		domain = orchestrationDomain
	case binding.EvaluationPlanV1:
		domain = evaluationDomain
	default:
		return true
	}
	submitted, planErr := transportObject(plan)
	previous, priorErr := transportObject(prior)
	next, resultErr := transportObject(result.Snapshot)
	if planErr != nil || priorErr != nil || resultErr != nil {
		return false
	}
	authority := planResultAuthority{domain: domain, operations: make(map[string]any),
		reported: make(map[string]bool, len(result.ChangedAddresses)), success: result.Success}
	for _, address := range result.ChangedAddresses {
		authority.reported[address] = true
	}
	operations, _ := submitted["operations"].([]any)
	for _, raw := range operations {
		operation, _ := raw.(map[string]any)
		address, _ := operation["address"].(string)
		authority.operations[address] = operation
	}
	return authority.admits(previous, next)
}

func (authority planResultAuthority) admits(before, after map[string]any) bool {
	previous, _ := before["entries"].(map[string]any)
	next, _ := after["entries"].(map[string]any)
	for address := range planResultKeys(previous, next, authority.operations) {
		old, _ := previous[address].(map[string]any)
		newEntry, _ := next[address].(map[string]any)
		if !authority.admitsEntry(address, old, newEntry) {
			return false
		}
	}
	for field := range planResultKeys(before, after) {
		if field != "entries" && !sameSnapshotField(before[field], after[field]) && !authority.admitsField(field, before[field], after[field]) {
			return false
		}
	}
	for address := range authority.reported {
		if !authority.changesAddress(address) {
			return false
		}
	}
	return true
}

func (authority planResultAuthority) admitsEntry(address string, before, after map[string]any) bool {
	operation, _ := authority.operations[address].(map[string]any)
	action, _ := operation["action"].(string)
	changed := !sameResourceEntry(before, after)
	if action == "" {
		return !changed && !authority.reported[address]
	}
	if after != nil && !plannedEntryMatches(address, authority.domain, operation, after) {
		return false
	}
	if action == actionUnchanged {
		return (!authority.success || before != nil) && !changed && !authority.reported[address]
	}
	if authority.success && !completesPlannedEntry(action, before != nil, after != nil) {
		return false
	}
	return authority.reported[address] == (changed || authority.success)
}

func sameResourceEntry(before, after map[string]any) bool {
	if before == nil || after == nil {
		return before == nil && after == nil
	}
	for field := range planResultKeys(before, after) {
		if field != keyStatus && !sameSnapshotField(before[field], after[field]) {
			return false
		}
	}
	return true
}

func plannedEntryMatches(address, domain string, operation, entry map[string]any) bool {
	if entry["address"] != address || entry[keyDomain] != domain || entry["resource_type"] != operation["resource_type"] {
		return false
	}
	for _, field := range []string{keyOrderingDependencies, keyRefreshDependencies, "profile_bindings"} {
		if !sameSnapshotField(operation[field], entry[field]) {
			return false
		}
	}
	planned, _ := operation[keyPayload].(map[string]any)
	actual, _ := entry[keyPayload].(map[string]any)
	return sameWire(planned["name"], actual["name"])
}

func completesPlannedEntry(action string, existed, exists bool) bool {
	switch action {
	case "create":
		return !existed && exists
	case "update":
		return existed && exists
	case actionDelete:
		return existed && !exists
	default:
		return false
	}
}

func (authority planResultAuthority) admitsField(field string, before, after any) bool {
	switch field {
	case "realization_envelope", "realization_observations":
		return authority.domain == provisioningDomain
	case "evaluation_results", "evaluation_history", "proposition_truth_results":
		if authority.domain != evaluationDomain {
			return false
		}
	case "orchestration_results", "orchestration_history":
		if authority.domain != orchestrationDomain {
			return false
		}
	default:
		return false
	}
	previous, _ := before.(map[string]any)
	next, _ := after.(map[string]any)
	for address := range planResultKeys(previous, next) {
		if !sameWire(previous[address], next[address]) && (!authority.changesAddress(address) || !authority.reported[address]) {
			return false
		}
	}
	return true
}

func (authority planResultAuthority) changesAddress(address string) bool {
	operation, _ := authority.operations[address].(map[string]any)
	action, _ := operation["action"].(string)
	return action != "" && action != actionUnchanged
}

func planResultKeys(sets ...map[string]any) map[string]struct{} {
	keys := make(map[string]struct{})
	for _, set := range sets {
		for key := range set {
			keys[key] = struct{}{}
		}
	}
	return keys
}

func sameSnapshotField(before, after any) bool {
	return sameWire(before, after) || before == nil && emptySnapshotCollection(after) || after == nil && emptySnapshotCollection(before)
}

func emptySnapshotCollection(value any) bool {
	switch collection := value.(type) {
	case []any:
		return len(collection) == 0
	case map[string]any:
		return len(collection) == 0
	default:
		return false
	}
}
