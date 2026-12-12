package control

import (
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// Every portable snapshot member has an explicit scheduling commit owner.
// Mapping writes conflict by key, including identical second writes.
func schedulingSnapshotOwner(field string) string {
	switch field {
	case keySchemaVersion, "time_model_state", "materialization_attestations", "participant_outcome_history", "mixed_composition_states", "mixed_composition_history", "participant_control_evaluation_history", "participant_autonomous_execution_states", "participant_execution_services", "participant_resource_budget_states", "participant_resource_pool_states", "participant_resource_budget_events":
		return "runtime"
	case "entries", "evaluation_history", "evaluation_results", "information_state_history", "joint_action_records", "metadata", "orchestration_history", "orchestration_results", "participant_behavior_history", "participant_control_history", "participant_crossing_history", "participant_episode_closure_records", "participant_episode_history", "participant_episode_results", "proposition_truth_results", "shared_state_history", "shared_state_records", "time_management_contexts":
		return "mapping"
	case "realization_envelope", "realization_observations", "realization_provenance":
		return "value"
	default:
		return ""
	}
}

func mergeSchedulingSnapshot(before, current, incoming binding.RuntimeSnapshotV1) (binding.RuntimeSnapshotV1, error) {
	base, err := transportObject(before)
	if err != nil {
		return current, err
	}
	latest, err := transportObject(current)
	if err != nil {
		return current, err
	}
	proposal, err := transportObject(incoming)
	if err != nil {
		return current, err
	}
	names := map[string]bool{}
	for _, document := range []map[string]any{base, latest, proposal} {
		for name := range document {
			names[name] = true
		}
	}
	for name := range names {
		if err = mergeSnapshotMember(name, base, latest, proposal); err != nil {
			return current, err
		}
	}
	var result binding.RuntimeSnapshotV1
	if err = encodeTo(latest, &result); err != nil {
		return current, err
	}
	return result, nil
}

// mergeSnapshotMember applies the change of one member from base to proposal
// on latest. A runtime-owned member must not change. A value or mapping
// member merges only where latest still equals base.
func mergeSnapshotMember(name string, base, latest, proposal map[string]any) error {
	old, was := base[name]
	next, will := proposal[name]
	live, is := latest[name]
	switch schedulingSnapshotOwner(name) {
	case "runtime":
		if was != will || !sameWire(old, next) {
			return executionEvidenceMismatch()
		}
	case "value":
		if was == will && sameWire(old, next) {
			return nil
		}
		if was != is || !sameWire(old, live) {
			return provider.ErrConflict
		}
		if will {
			latest[name] = next
		} else {
			delete(latest, name)
		}
	case "mapping":
		previous, _ := old.(map[string]any)
		currentMap, _ := live.(map[string]any)
		changed, _ := next.(map[string]any)
		return mergeSnapshotMapping(name, latest, previous, currentMap, changed)
	default:
		return executionEvidenceMismatch()
	}
	return nil
}

// mergeSnapshotMapping merges the changed keys of one mapping member. A key
// that latest changed since base is a conflict.
func mergeSnapshotMapping(name string, latest, previous, currentMap, changed map[string]any) error {
	keys := map[string]bool{}
	for key := range previous {
		keys[key] = true
	}
	for key := range changed {
		keys[key] = true
	}
	for key := range keys {
		left, had := previous[key]
		right, has := changed[key]
		if had == has && sameWire(left, right) {
			continue
		}
		actual, exists := currentMap[key]
		if had != exists || !sameWire(left, actual) {
			return provider.ErrConflict
		}
		if currentMap == nil {
			currentMap = map[string]any{}
			latest[name] = currentMap
		}
		if has {
			currentMap[key] = right
		} else {
			delete(currentMap, key)
		}
	}
	return nil
}
