package conformance

import (
	"context"
	"slices"

	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

func executionControls(target Target) []string {
	return stringsOf(listValue(participantCapability(target), "supported_execution_control_actions"))
}
func completeExecutionControls(controls []string) bool {
	actual := slices.Clone(controls)
	slices.Sort(actual)
	return slices.Equal(actual, []string{executionDrain, executionPause, executionReset, executionResume, "start", executionTeardown})
}
func driveParticipantExecution(ctx context.Context, target Target, plane control.ControlPlane, identity control.Identity) ([]portable.Case, error) {
	if participantCapability(target)["supports_autonomous_execution"] != true {
		return nil, nil
	}
	controls := executionControls(target)
	var cases []portable.Case
	if slices.Contains(controls, "start") {
		started, err := participantExecutionOperation(ctx, plane, identity, "start", 0)
		if err != nil {
			return nil, err
		}
		cases = append(cases, started)
	}
	actions, err := participantExecutionActions(ctx, target, plane, identity)
	if err != nil {
		return nil, err
	}
	cases = append(cases, actions)
	if !completeExecutionControls(controls) {
		return cases, nil
	}
	rest, err := participantExecutionSequence(ctx, plane, identity, []string{executionPause, executionResume, executionDrain, executionReset, executionDrain, executionTeardown})
	return append(cases, rest...), err
}
func participantExecutionSequence(ctx context.Context, plane control.ControlPlane, identity control.Identity, actions []string) ([]portable.Case, error) {
	tasks := make([]caseTask, 0, len(actions))
	for i, action := range actions {
		name := "participant-execution-" + action
		if slices.Contains(actions[:i], action) {
			name += "-after-reset"
		}
		tasks = append(tasks, caseTask{name: name, contract: "participant-execution-service-state-v1", run: func(ctx context.Context) (portable.Case, error) {
			snapshot, err := plane.Snapshot(ctx, identity)
			if err != nil {
				return portable.Case{}, err
			}
			state := mapValue(mapValue(snapshotDocument(snapshot.Snapshot), "participant_execution_services"), executionProbeScope)
			if state == nil {
				return portable.Case{}, invalid()
			}
			result, callErr := participantExecutionOperation(ctx, plane, identity, action, stringNumber(state["generation"]))
			result.Name = name
			return result, callErr
		}})
	}
	return runOrdered(ctx, tasks)
}

func isolatedExecutionControls(ctx context.Context, target Target, owner *probeRuntimeOwner, snapshot binding.RuntimeSnapshotV1, options TargetOptions) ([]portable.Case, error) {
	controls := executionControls(target)
	if len(controls) == 0 || completeExecutionControls(controls) {
		return nil, nil
	}
	var cases []portable.Case
	for _, action := range []string{executionPause, executionResume, executionDrain, executionReset, executionTeardown} {
		if !slices.Contains(controls, action) {
			continue
		}
		result, err := isolatedExecutionControl(ctx, target, owner, snapshot, options, action)
		if err != nil {
			return nil, err
		}
		cases = append(cases, result)
	}
	return cases, nil
}
func isolatedExecutionControl(ctx context.Context, target Target, owner *probeRuntimeOwner, snapshot binding.RuntimeSnapshotV1, options TargetOptions, action string) (result portable.Case, err error) {
	fixture, err := executionControlFixture(snapshot, action)
	if err != nil {
		return result, err
	}
	runtimeOptions := options.Runtime
	runtimeOptions.Store, runtimeOptions.Lease, runtimeOptions.Scheduling = nil, nil, nil
	runtimeOptions.Profile = ""
	plane, err := owner.openSeeded(ctx, target, runtimeOptions, &fixture)
	if err != nil {
		return result, err
	}
	defer finishProbe(ctx, plane, &err, nil)
	state := mapValue(mapValue(snapshotDocument(fixture), "participant_execution_services"), executionProbeScope)
	result, err = participantExecutionOperation(ctx, plane, options.Identity, action, stringNumber(state["generation"]))
	result.Basis = portable.FixtureOnly
	result.FiniteScope = "Only this declared control and its controlled protocol precondition."
	result.ExplicitNonClaims = []string{"native lifecycle fidelity", "a required backend control-plane architecture"}
	return result, err
}
