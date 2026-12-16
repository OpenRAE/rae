package conformance

import "github.com/OpenRAE/rae/implementations/go/contract/binding"

func executionControlFixture(snapshot binding.RuntimeSnapshotV1, action string) (binding.RuntimeSnapshotV1, error) {
	lifecycle, ok := map[string]string{executionPause: stateRunning, executionResume: "paused", executionDrain: stateRunning, executionReset: stateQuiescent, executionTeardown: stateQuiescent}[action]
	if !ok {
		return binding.RuntimeSnapshotV1{}, invalid()
	}
	doc := snapshotDocument(snapshot)
	state := mapValue(mapValue(doc, "participant_execution_services"), executionProbeScope)
	if state == nil {
		return binding.RuntimeSnapshotV1{}, invalid()
	}
	state["desired_lifecycle"], state["observed_lifecycle"] = lifecycle, lifecycle
	state["readiness"] = "not_ready"
	if lifecycle == stateRunning {
		state["readiness"] = "ready"
	}
	state["accepting_new_work"], state[stateQuiescent], state["draining"] = lifecycle == stateRunning, true, false
	return defaultedSnapshot(doc)
}
