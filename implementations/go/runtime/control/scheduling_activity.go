package control

import (
	"cmp"
	"encoding/json"
	"math"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/processor"
)

func admitSchedulingControls(inputs []admission.Fragment) (map[string]admission.Fragment, error) {
	if admission.CheckFragmentBudget(inputs, snapshotLimits().MaxBytes) != nil {
		return nil, invalidCommand()
	}
	controls := make(map[string]admission.Fragment)
	for _, input := range inputs {
		if admission.CheckFragment(input, admission.StochasticControl) != nil {
			return nil, invalidCommand()
		}
		document, _ := input.Document().(map[string]any)
		id, _ := document["control_id"].(string)
		if _, duplicate := controls[id]; duplicate {
			return nil, invalidCommand()
		}
		if document["role"] != "agent-policy" {
			continue
		}
		binding, _ := document["executable_binding"].(map[string]any)
		profile, _ := binding["profile_ref"].(map[string]any)
		entropy, _ := binding["root_entropy"].(map[string]any)
		if profile["ref_id"] != "blake3-xof-participant-v1" || entropy["kind"] != "public-seed" {
			return nil, invalidCommand()
		}
		controls[id] = input
	}
	return controls, nil
}

type schedulingWindow struct{ startTick, startMicro, endTick, endMicro int64 }

func (p *runtimeOwner) activityWindows(policy scheduledPolicy, refs []string) ([]schedulingWindow, error) {
	ranges := make([]schedulingWindow, 0, len(refs))
	for _, ref := range refs {
		found := false
		for _, constraint := range p.scheduling.model.View().TimeModel.Constraints {
			if constraint.Address != ref {
				continue
			}
			found = true
			window, err := constraintWindow(constraint, policy.Clock)
			if err != nil {
				return nil, err
			}
			ranges = append(ranges, window)
		}
		if !found {
			return nil, invalidCommand()
		}
	}
	slices.SortFunc(ranges, func(a, b schedulingWindow) int {
		if c := cmp.Compare(a.startTick, b.startTick); c != 0 {
			return c
		}
		return cmp.Compare(a.startMicro, b.startMicro)
	})
	return ranges, nil
}

// constraintWindow reads the tick and microstep bounds of one time constraint
// on the policy clock. An absent microstep is zero.
func constraintWindow(constraint processor.TemporalConstraint, clock string) (schedulingWindow, error) {
	if constraint.StartTick == nil || constraint.EndTick == nil || constraint.ClockAddress != clock {
		return schedulingWindow{}, invalidCommand()
	}
	start, startErr := constraint.StartTick.Int64()
	end, endErr := constraint.EndTick.Int64()
	if startErr != nil || endErr != nil {
		return schedulingWindow{}, invalidCommand()
	}
	startMicro, startErr := optionalMicrostep(constraint.StartMicrostep)
	endMicro, endErr := optionalMicrostep(constraint.EndMicrostep)
	if startErr != nil || endErr != nil {
		return schedulingWindow{}, invalidCommand()
	}
	return schedulingWindow{start, startMicro, end, endMicro}, nil
}

func optionalMicrostep(value *json.Number) (int64, error) {
	if value == nil {
		return 0, nil
	}
	micro, err := value.Int64()
	if err != nil || micro < 0 {
		return 0, invalidCommand()
	}
	return micro, nil
}

func (window schedulingWindow) contains(tick int64) bool {
	return (tick > window.startTick || tick == window.startTick && window.startMicro == 0) && (tick < window.endTick || tick == window.endTick && window.endMicro > 0)
}

func (p *runtimeOwner) activityEligible(policy scheduledPolicy, tick int64) (bool, error) {
	work, err := p.activityWindows(policy, policy.WorkWindows)
	if err != nil {
		return false, err
	}
	pauses, err := p.activityWindows(policy, policy.PauseWindows)
	if err != nil {
		return false, err
	}
	available := slices.ContainsFunc(work, func(window schedulingWindow) bool { return window.contains(tick) })
	return available && !slices.ContainsFunc(pauses, func(window schedulingWindow) bool { return window.contains(tick) }), nil
}

func (p *runtimeOwner) activityStep(policy scheduledPolicy) (int64, error) {
	for _, progression := range p.scheduling.model.View().TimeModel.ProgressionPolicies {
		if progression.Address != policy.Progression {
			continue
		}
		if progression.AdvancementMode != "stepped" {
			return 1, nil
		}
		if progression.StepTicks == nil {
			return 0, invalidCommand()
		}
		step, err := progression.StepTicks.Int64()
		if err != nil || step < 1 {
			return 0, invalidCommand()
		}
		return step, nil
	}
	return 0, invalidCommand()
}

func schedulingAdd(left, right int64) (int64, error) {
	if right < 0 || left > math.MaxInt64-right {
		return 0, invalidCommand()
	}
	return left + right, nil
}

func schedulingAlign(tick, step int64) (int64, error) {
	if step < 1 || tick < 0 {
		return 0, invalidCommand()
	}
	if remainder := tick % step; remainder != 0 {
		return schedulingAdd(tick, step-remainder)
	}
	return tick, nil
}

func (p *runtimeOwner) nextActivityOpening(policy scheduledPolicy, candidate, step int64) (*int64, error) {
	work, err := p.activityWindows(policy, policy.WorkWindows)
	if err != nil {
		return nil, err
	}
	pauses, err := p.activityWindows(policy, policy.PauseWindows)
	if err != nil {
		return nil, err
	}
	for _, window := range work {
		opening, err := p.windowOpening(policy, window, pauses, candidate, step)
		if err != nil || opening != nil {
			return opening, err
		}
	}
	return nil, nil //nolint:nilnil // No opening exists before the policy ends.
}

// windowOpening returns the first eligible aligned tick of one work window at
// or after the candidate. It skips each pause that contains a tick.
func (p *runtimeOwner) windowOpening(policy scheduledPolicy, window schedulingWindow, pauses []schedulingWindow, candidate, step int64) (*int64, error) {
	first, err := afterMicrostep(window.startTick, window.startMicro)
	if err != nil {
		return nil, err
	}
	tick, err := schedulingAlign(max(candidate, first), step)
	if err != nil {
		return nil, err
	}
	for tick < window.endTick || tick == window.endTick && window.endMicro > 0 {
		eligible, err := p.activityEligible(policy, tick)
		if err != nil {
			return nil, err
		}
		if eligible {
			return new(tick), nil
		}
		next, err := nextUnpausedTick(pauses, tick)
		if err != nil {
			return nil, err
		}
		if tick, err = schedulingAlign(next, step); err != nil {
			return nil, err
		}
	}
	return nil, nil //nolint:nilnil // The window has no eligible tick.
}

// afterMicrostep returns the first whole tick at or after a tick and microstep.
func afterMicrostep(tick, micro int64) (int64, error) {
	if micro > 0 {
		return schedulingAdd(tick, 1)
	}
	return tick, nil
}

// nextUnpausedTick returns the end of the pauses that contain the tick, or
// the next tick when none ends later.
func nextUnpausedTick(pauses []schedulingWindow, tick int64) (int64, error) {
	next, err := pausesEnd(pauses, tick)
	if err != nil || next > tick {
		return next, err
	}
	return schedulingAdd(tick, 1)
}

// pausesEnd returns the latest end of the pauses that contain the tick, or
// the tick when none does.
func pausesEnd(pauses []schedulingWindow, tick int64) (int64, error) {
	next := tick
	for _, pause := range pauses {
		if !pause.contains(tick) {
			continue
		}
		end, err := afterMicrostep(pause.endTick, pause.endMicro)
		if err != nil {
			return 0, err
		}
		next = max(next, end)
	}
	return next, nil
}

func (p *runtimeOwner) activityDraw(policy scheduledPolicy, participant string, segment, occurrence, coordinate int64, minimum, maximum json.Number) (int64, error) {
	control, ok := p.stochastic[policy.Stochastic]
	if !ok {
		return 0, schedulingUnavailable()
	}
	result, err := processor.ParticipantActivityInteger(control, processor.ParticipantActivityDraw{
		PolicyAddress: policy.Address, ParticipantAddress: participant, Segment: segment, Occurrence: occurrence, Coordinate: coordinate,
	}, minimum, maximum)
	if err != nil {
		return 0, err
	}
	return result.Int64()
}

func (p *runtimeOwner) nextActivityTiming(policy scheduledPolicy, participant string, segment, occurrence, tick int64) (*int64, string, error) {
	step, err := p.activityStep(policy)
	if err != nil {
		return nil, "", err
	}
	minimum, e1 := resourceQuantityNumber(policy.TimingMinimum)
	maximum, e2 := resourceQuantityNumber(policy.TimingMaximum)
	if e1 != nil || e2 != nil || maximum < minimum {
		return nil, "", invalidCommand()
	}
	interval, err := p.activityDraw(policy, participant, segment, occurrence, 0, decimal(minimum/step), decimal(maximum/step))
	if err != nil {
		return nil, "", err
	}
	if interval > math.MaxInt64/step {
		return nil, "", invalidCommand()
	}
	candidate, err := schedulingAdd(tick, interval*step)
	if err != nil {
		return nil, "", err
	}
	eligible, err := p.activityEligible(policy, candidate)
	if err != nil {
		return nil, "", err
	}
	if eligible {
		return new(candidate), "drawn", nil
	}
	if policy.OutsideWindow == "skip" {
		return nil, "drawn", nil
	}
	next, err := p.nextActivityOpening(policy, candidate, step)
	return next, "next_opening", err
}

func (p *runtimeOwner) initialActivityState(policy scheduledPolicy, participant string, segment, tick int64) (map[string]any, error) {
	control, ok := p.stochastic[policy.Stochastic]
	if !ok {
		return nil, errSchedulingActivityUnbound
	}
	burst, err := p.activityDraw(policy, participant, segment, 0, 2, "1", policy.MaxBurst)
	if err != nil {
		return nil, err
	}
	next, disposition, err := p.nextActivityTiming(policy, participant, segment, 0, tick)
	if err != nil {
		return nil, err
	}
	lifecycle := stateRunning
	nextTick := tick
	if next == nil {
		lifecycle = stateCompleted
	} else {
		nextTick = *next
	}
	document, _ := control.Document().(map[string]any)
	binding, _ := document["executable_binding"].(map[string]any)
	profile, _ := binding["profile_ref"].(map[string]any)
	return map[string]any{keyProfile: policy.Profile, "next_tick": nextTick, keyLifecycleState: lifecycle, keyOccurrenceOrdinal: 0, "current_retry": 0, keyBurstPosition: 0, "burst_size": burst, "next_timing_disposition": disposition, "last_candidate_id": nil, "completed_candidate_ids": []string{}, "candidate_cooldown_until": map[string]int64{}, keyRandomControlID: policy.Stochastic, keyRandomProfileID: profile["ref_id"], "random_namespace": binding["namespace"]}, nil
}
