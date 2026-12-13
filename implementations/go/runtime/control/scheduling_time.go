package control

import (
	"fmt"
	"math"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

// autonomousReadbackInvalid is the refusal code for an invalid autonomous readback.
const autonomousReadbackInvalid = "runtime.participant-autonomous-readback-invalid"

func (p *runtimeOwner) schedulingTimePreflight(snapshot binding.RuntimeSnapshotV1, request TimeRequest) *runtimecontract.ApplyResult {
	if p.scheduling == nil || request.Action != AdvanceTime && request.Action != JumpTime {
		return nil
	}
	_, current, err := schedulingCoordinate(snapshot, request.Clock)
	if err != nil {
		refusal := schedulingRefusal(snapshot, autonomousReadbackInvalid, request.Clock)
		return &refusal
	}
	next := request.Tick
	if request.Action == AdvanceTime {
		if current > math.MaxInt64-request.Tick {
			refusal := schedulingRefusal(snapshot, autonomousReadbackInvalid, request.Clock)
			return &refusal
		}
		next += current
	}
	if next <= current {
		return nil
	}
	return skippedSchedulingCadence(snapshot, request.Clock, current, next)
}

// skippedSchedulingCadence refuses a time move past a due tick of a running
// participant on the clock, or after a missed one.
func skippedSchedulingCadence(snapshot binding.RuntimeSnapshotV1, clock string, current, next int64) *runtimecontract.ApplyResult {
	states, _ := snapshot.ParticipantAutonomousExecutionStates.Value()
	for key, state := range states {
		bound, _ := state.ClockAddress.Value()
		lifecycle, _ := state.LifecycleState.Value()
		due, err := resourceFieldNumber(state.NextTick)
		if err != nil {
			refusal := schedulingRefusal(snapshot, autonomousReadbackInvalid, key)
			return &refusal
		}
		if bound == clock && lifecycle == stateRunning && (due < current || current < due && due < next) {
			refusal := schedulingRefusal(snapshot, "runtime.participant-autonomous-cadence-skipped", key)
			return &refusal
		}
	}
	return nil
}

func (p *runtimeOwner) schedulingClockResetRequests(snapshot binding.RuntimeSnapshotV1, clock string) ([]runtimecontract.EpisodeResetRequest, error) {
	segment, _, err := schedulingCoordinate(snapshot, clock)
	if err != nil || segment == math.MaxInt64 {
		return nil, schedulingUnavailable()
	}
	states, _ := snapshot.ParticipantAutonomousExecutionStates.Value()
	participants := []string{}
	for _, policy := range p.scheduling.policies {
		if policy.Clock != clock {
			continue
		}
		for _, participant := range policy.Participants {
			if _, released := states[schedulingStateKey(policy.Address, participant)]; released && !slices.Contains(participants, participant) {
				participants = append(participants, participant)
			}
		}
	}
	slices.Sort(participants)
	requests := make([]runtimecontract.EpisodeResetRequest, 0, len(participants))
	for _, participant := range participants {
		requests = append(requests, runtimecontract.EpisodeResetRequest{ParticipantAddress: participant, EpisodeID: new(fmt.Sprintf("%s-autonomous-%d", participant, segment+1)), Reason: fmt.Sprintf("shared clock reset to segment %d", segment+1)})
	}
	return requests, nil
}

// resetDeltaMatches reports whether one participant member changed only by
// the reset: a running result of the reset episode, or the reset and running
// events appended to the prior history.
func resetDeltaMatches(field string, prior, next any, request runtimecontract.EpisodeResetRequest) bool {
	if field == episodeResults {
		result, _ := next.(map[string]any)
		return result[keyEpisodeID] == *request.EpisodeID && result[keyStatus] == stateRunning && result["last_control_action"] == "reset"
	}
	old, _ := prior.([]any)
	events, _ := next.([]any)
	if len(events) != len(old)+2 || len(old) > 0 && !sameWire(old, events[:len(old)]) {
		return false
	}
	for i, kind := range []string{"episode_reset", "episode_running"} {
		event, _ := events[len(old)+i].(map[string]any)
		if event[keyEventType] != kind || event[keyEpisodeID] != *request.EpisodeID || event[keyParticipantAddress] != request.ParticipantAddress {
			return false
		}
	}
	return true
}

// schedulingResetProjection validates the coordinated episode deltas, then
// removes those exact deltas so the existing time-only validation can run.
func (p *runtimeOwner) schedulingResetProjection(before, after binding.RuntimeSnapshotV1, clock string) (binding.RuntimeSnapshotV1, error) {
	requests, err := p.schedulingClockResetRequests(before, clock)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, err
	}
	previous, err := transportObject(before)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, err
	}
	candidate, err := transportObject(after)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, err
	}
	for _, request := range requests {
		for _, field := range []string{episodeResults, episodeHistory} {
			prior, _ := previous[field].(map[string]any)
			next, _ := candidate[field].(map[string]any)
			if prior == nil || next == nil || next[request.ParticipantAddress] == nil {
				return binding.RuntimeSnapshotV1{}, timeEvidenceMismatch()
			}
			if !resetDeltaMatches(field, prior[request.ParticipantAddress], next[request.ParticipantAddress], request) {
				return binding.RuntimeSnapshotV1{}, timeEvidenceMismatch()
			}
			next[request.ParticipantAddress] = prior[request.ParticipantAddress]
		}
	}
	var projection binding.RuntimeSnapshotV1
	if err = encodeTo(candidate, &projection); err != nil {
		return binding.RuntimeSnapshotV1{}, err
	}
	return projection, nil
}

func independentSchedulingLifecycle(lifecycle string) bool {
	return slices.Contains([]string{"draining", stateQuiescent, "tearing_down", "terminated", stateFailed}, lifecycle)
}

func (p *runtimeOwner) setSchedulingClockLifecycle(snapshot binding.RuntimeSnapshotV1, clock string, paused bool) (runtimecontract.ApplyResult, error) {
	lifecycle := stateRunning
	if paused {
		lifecycle = statePaused
	}
	affected := p.unreleasedSchedulingScopes(snapshot, clock)
	changed, err := setClockStateLifecycle(&snapshot, clock, lifecycle, affected)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	services, err := setClockServiceLifecycle(&snapshot, affected, lifecycle, paused)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	changed = append(changed, services...)
	slices.Sort(changed)
	return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot, ChangedAddresses: changed}, nil
}

// unreleasedSchedulingScopes returns the policies on the clock with a
// participant that has no autonomous execution state yet.
func (p *runtimeOwner) unreleasedSchedulingScopes(snapshot binding.RuntimeSnapshotV1, clock string) map[string]bool {
	states, _ := snapshot.ParticipantAutonomousExecutionStates.Value()
	affected := map[string]bool{}
	for _, policy := range p.scheduling.policies {
		if policy.Clock != clock {
			continue
		}
		for _, participant := range policy.Participants {
			if _, released := states[schedulingStateKey(policy.Address, participant)]; !released {
				affected[policy.Address] = true
			}
		}
	}
	return affected
}

// setClockStateLifecycle sets the lifecycle of each unfinished execution
// state on the clock and adds its policy to the affected scopes.
func setClockStateLifecycle(snapshot *binding.RuntimeSnapshotV1, clock, lifecycle string, affected map[string]bool) ([]string, error) {
	states := ensuredRows(&snapshot.ParticipantAutonomousExecutionStates)
	changed := []string{}
	for key, state := range states {
		bound, _ := state.ClockAddress.Value()
		current, _ := state.LifecycleState.Value()
		if bound != clock || current == stateCompleted || current == stateFailed {
			continue
		}
		if err := setField(&state.LifecycleState, lifecycle); err != nil {
			return nil, err
		}
		scope, _ := state.PolicyAddress.Value()
		affected[scope] = true
		states[key] = state
		changed = append(changed, key)
	}
	return changed, setField(&snapshot.ParticipantAutonomousExecutionStates, states)
}

// setClockServiceLifecycle moves the execution service of each affected scope
// to the shared-time lifecycle. A service with an independent lifecycle keeps it.
func setClockServiceLifecycle(snapshot *binding.RuntimeSnapshotV1, affected map[string]bool, lifecycle string, paused bool) ([]string, error) {
	readiness := stateReady
	if paused {
		readiness = "not_ready"
	}
	services := ensuredRows(&snapshot.ParticipantExecutionServices)
	changed := []string{}
	for scope := range affected {
		service, exists := services[scope]
		current, _ := service.ObservedLifecycle.Value()
		if !exists || independentSchedulingLifecycle(current) {
			continue
		}
		generation, err := resourceFieldNumber(service.Generation)
		if err != nil {
			return nil, err
		}
		document, err := transportObject(service)
		if err != nil {
			return nil, err
		}
		document["desired_lifecycle"], document["observed_lifecycle"] = lifecycle, lifecycle
		document["readiness"], document["accepting_new_work"] = readiness, !paused
		document["last_transition_ref"] = fmt.Sprintf("operation:%s:shared-time-%s:generation-%d", scope, lifecycle, generation)
		evidence := fmt.Sprintf("evidence:%s:shared-time-%s:generation-%d", scope, lifecycle, generation)
		refs, _ := service.EvidenceRefs.Value()
		if !slices.Contains(refs, evidence) {
			refs = append(refs, evidence)
		}
		document[keyEvidenceRefs] = refs
		if err = encodeTo(document, &service); err != nil {
			return nil, err
		}
		services[scope] = service
		changed = append(changed, scope)
	}
	return changed, setField(&snapshot.ParticipantExecutionServices, services)
}
