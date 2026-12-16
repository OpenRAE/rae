package conformance

import (
	"encoding/json"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

const executionProbeScope = "participant.autonomous-execution.conformance"

func participantExecutionSnapshot(target Target) (binding.RuntimeSnapshotV1, error) {
	doc := map[string]any{keySchemaVersion: "runtime-snapshot/v1"}
	capability := participantCapability(target)
	if capability["supports_autonomous_execution"] == true {
		state, err := participantExecutionInitialState(capability)
		if err != nil {
			return binding.RuntimeSnapshotV1{}, err
		}
		doc["participant_execution_services"] = map[string]any{executionProbeScope: state}
	}
	return defaultedSnapshot(doc)
}
func defaultedSnapshot(doc map[string]any) (binding.RuntimeSnapshotV1, error) {
	var snapshot binding.RuntimeSnapshotV1
	if _, present := doc["entries"]; !present {
		doc["entries"] = map[string]any{}
	}
	raw, err := admittedBytes(doc)
	if err != nil {
		return snapshot, err
	}
	schemas, err := liveSchemas()
	if err != nil {
		return snapshot, err
	}
	defaulted, err := schemas.Defaulted("runtime-snapshot-v1", raw, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64})
	if err != nil {
		return snapshot, err
	}
	raw, err = admittedBytes(defaulted)
	if err != nil {
		return snapshot, err
	}
	return snapshot, json.Unmarshal(raw, &snapshot)
}
func participantExecutionInitialState(capability map[string]any) (map[string]any, error) {
	scope := executionProbeScope
	needsStart := slices.Contains(stringsOf(listValue(capability, "supported_execution_control_actions")), "start")
	lifecycle, readiness := stateRunning, "ready"
	if needsStart {
		lifecycle, readiness = "stopped", "not_ready"
	}
	policy, err := sortedProbeDigest(map[string]any{"scope": scope})
	if err != nil {
		return nil, err
	}
	bindings := []any{}
	for _, binding := range objectRows(listValue(capability, "execution_bindings")) {
		bindings = append(bindings, map[string]any{keyAction: binding["action_contract_address"], "targets": binding["target_addresses"]})
	}
	bindingDigest, err := sortedProbeDigest(bindings)
	if err != nil {
		return nil, err
	}
	clock, err := sortedProbeDigest(map[string]any{"clock": "time.clock.conformance"})
	if err != nil {
		return nil, err
	}
	capacity := stringNumber(capability["max_concurrent_actions"])
	if capacity == 0 {
		capacity = 2
	}
	return map[string]any{keySchemaVersion: "participant-execution-service-state/v1", "execution_scope_ref": scope, "policy_address": scope, "desired_lifecycle": lifecycle, "observed_lifecycle": lifecycle, "generation": 0, "observed_generation": 0, "health": "healthy", "readiness": readiness, "accepting_new_work": !needsStart, "draining": false, stateQuiescent: true, "resources_released": false, "policy_digest": policy, "binding_digest": bindingDigest, "time_declaration_digest": clock, "scheduler_state_refs": []string{scope + ".state.participant.conformance", scope + ".state.participant.conformance-2"}, "capacity": capacity, "reserved": 0, "in_flight": 0, "last_transition_ref": "operation:participant-execution:configure:0", keyEvidenceRefs: []string{"conformance:participant-execution:configured"}, "resource_budget_state_refs": []string{}, "pacing_deviation_refs": []string{}}, nil
}

type executionActionResult struct{ success, outcome, history bool }

func executionResultsInert(results []executionActionResult, count int) bool {
	return len(results) != count || slices.ContainsFunc(results, func(result executionActionResult) bool { return !result.success || !result.outcome || !result.history })
}
