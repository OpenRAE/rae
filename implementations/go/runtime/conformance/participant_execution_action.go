package conformance

import (
	"context"
	"slices"
	"strconv"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

type executionActionSetup struct {
	runtime  backend.AutonomousParticipantRuntime
	binding  map[string]any
	boundary string
	count    int
}

func executionSetup(target Target) (executionActionSetup, error) {
	capability := participantCapability(target)
	bindings := objectRows(listValue(capability, "execution_bindings"))
	runtime, ok := target.Components.Participant.(backend.AutonomousParticipantRuntime)
	boundaries := stringsOf(listValue(capability, "supported_autonomous_observation_boundaries"))
	if !ok || len(bindings) == 0 || len(boundaries) == 0 {
		return executionActionSetup{}, invalid()
	}
	count := int64(1)
	if capability["supports_bounded_concurrency"] == true {
		count = 2
	}
	for _, limit := range []any{capability["max_concurrent_actions"], capability["max_autonomous_participants"], bindings[0]["max_in_flight"]} {
		n := stringNumber(limit)
		if n == 0 {
			n = 1
		}
		count = min(count, n)
	}
	if count < 1 {
		return executionActionSetup{}, invalid()
	}
	return executionActionSetup{runtime: runtime, binding: bindings[0], boundary: boundaries[0], count: int(count)}, nil
}
func participantExecutionActions(ctx context.Context, target Target, plane control.ControlPlane, identity control.Identity) (portable.Case, error) {
	result := makeCase("participant-execution-bounded-native-actions", "participant-execution-binding-v1", nil)
	result.Expected = []string{"admit-action"}
	setup, err := executionSetup(target)
	if err != nil {
		appendFailure(&result, "conformance.participant-execution-binding-missing", executionProbeScope)
		return result, nil //nolint:nilerr // A missing binding is a failed case, rather than a runner failure.
	}
	result.Expected = slices.Repeat([]string{"admit-action"}, setup.count)
	result.EvidenceRefs = stringsOf(listValue(setup.binding, keyEvidenceRefs))
	results, err := isolated(ctx, func() ([]executionActionResult, error) { return executeParticipantActions(ctx, setup, plane, identity) })
	if canceled(ctx) != nil {
		return result, canceled(ctx)
	}
	switch {
	case err != nil:
		appendFailure(&result, "conformance.participant-execution-action-failed", executionProbeScope)
	case executionResultsInert(results, setup.count):
		appendFailure(&result, "conformance.participant-execution-action-inert", executionProbeScope)
	default:
		result.Accounted = slices.Clone(result.Expected)
	}
	return result, nil
}
func executeParticipantActions(ctx context.Context, setup executionActionSetup, plane control.ControlPlane, identity control.Identity) ([]executionActionResult, error) {
	requests, err := executionRequests(ctx, setup, plane, identity)
	if err != nil {
		return nil, err
	}
	snapshot, err := plane.Snapshot(ctx, identity)
	if err != nil {
		return nil, err
	}
	var results []runtimecontract.ParticipantActionApplyResult
	if setup.count > 1 {
		controlled, ok := setup.runtime.(backend.ControlledAutonomousParticipantRuntime)
		if !ok {
			return nil, invalid()
		}
		results, err = controlled.AdmitActionsConcurrently(ctx, requests, snapshot.Snapshot, setup.count)
	} else {
		var result runtimecontract.ParticipantActionApplyResult
		result, err = setup.runtime.AdmitAutonomousAction(ctx, requests[0], snapshot.Snapshot)
		results = []runtimecontract.ParticipantActionApplyResult{result}
	}
	if err != nil {
		return nil, err
	}
	measured := make([]executionActionResult, 0, len(results))
	for i, result := range results {
		if i >= len(requests) {
			return nil, invalid()
		}
		input, inputErr := runtimecontract.ParticipantActionInputFor(requests[i])
		if inputErr != nil {
			return nil, inputErr
		}
		history := mapValue(snapshotDocument(result.Snapshot), "participant_behavior_history")
		events, _ := history[input.ParticipantAddress].([]any)
		measured = append(measured, executionActionResult{success: result.Success, outcome: admission.CheckFragment(result.ActionResult, admission.ParticipantActionResult) == nil, history: len(events) > 0})
	}
	return measured, nil
}
func executionRequests(ctx context.Context, setup executionActionSetup, plane control.ControlPlane, identity control.Identity) ([]runtimecontract.ParticipantActionRequest, error) {
	participants := []string{"participant.conformance", "participant.conformance-2"}[:setup.count]
	if setup.count > 1 {
		owner := probeOwner{plane: plane}
		if err := owner.initialize(ctx, identity, participants[1], ""); err != nil {
			return nil, err
		}
	}
	temporal, err := executionTemporalContext()
	if err != nil {
		return nil, err
	}
	requests := make([]runtimecontract.ParticipantActionRequest, 0, setup.count)
	for i, participant := range participants {
		snapshot, readErr := plane.Snapshot(ctx, identity)
		if readErr != nil {
			return nil, readErr
		}
		instance := "participant-execution-conformance-" + strconv.Itoa(i)
		bound := backend.AutonomousActionBinding{ParticipantAddress: participant, ActionContractAddress: stringValue(setup.binding, "action_contract_address"), ObservationBoundaryAddress: setup.boundary, ParticipantImplementationRef: stringValue(setup.binding, "participant_implementation_ref"), ActionInstanceID: instance, TemporalContexts: []admission.Fragment{temporal}}
		request, bindErr := setup.runtime.BindAutonomousAction(ctx, bound, snapshot.Snapshot)
		if bindErr != nil {
			return nil, bindErr
		}
		request, bindErr = executionBoundRequest(request, bound, stringsOf(listValue(setup.binding, "target_addresses")))
		if bindErr != nil {
			return nil, bindErr
		}
		requests = append(requests, request)
	}
	return requests, nil
}
func executionBoundRequest(request runtimecontract.ParticipantActionRequest, bound backend.AutonomousActionBinding, targets []string) (runtimecontract.ParticipantActionRequest, error) { //nolint:ireturn // Only the owner admits the sealed action request.
	input, err := runtimecontract.ParticipantActionInputFor(request)
	if err != nil {
		return nil, err
	}
	input.ParticipantAddress = bound.ParticipantAddress
	input.ActionContractAddress = bound.ActionContractAddress
	input.ActionInstanceID = bound.ActionInstanceID
	input.RequiresTerminalOutcome = true
	input.TargetAddresses = slices.Clone(targets)
	input.ExecutionScopeRef = new(executionProbeScope)
	input.ExecutionGeneration = new(int64(0))
	return runtimecontract.BindParticipantAction(input)
}
func executionTemporalContext() (admission.Fragment, error) { //nolint:ireturn // The admission owner provides the sealed temporal fragment.
	owner, err := liveAdmission()
	if err != nil {
		return nil, err
	}
	return admission.AdmitFragment(owner, admission.ParticipantTemporalContext, document(map[string]any{"temporal_contract_id": "time.constraint.conformance", "time_domain": "scenario_time", "clock_authority": "time.clock.conformance", "event_points": []string{"submit", "start", "end", originObserved}, "observation_point": "time.clock.conformance@segment=0,tick=0", "reset_boundary": "time.clock.conformance:segment=0"}), ingress.Limits{MaxBytes: 1 << 20, MaxDepth: 64})
}
