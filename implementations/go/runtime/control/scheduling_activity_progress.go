package control

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/big"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor"
)

type schedulingActivityCursor struct {
	Participant   string           `json:"participant_address"`
	Episode       string           `json:"episode_id"`
	Segment       int64            `json:"time_segment"`
	Occurrence    int64            `json:"occurrence_ordinal"`
	Retry         int64            `json:"current_retry"`
	Index         int              `json:"next_action_index"`
	Attempted     int64            `json:"attempted_actions"`
	Succeeded     int64            `json:"succeeded_actions"`
	Failed        int64            `json:"failed_actions"`
	BurstPosition int64            `json:"burst_position"`
	BurstSize     int64            `json:"burst_size"`
	Completed     []string         `json:"completed_candidate_ids"`
	Cooldowns     map[string]int64 `json:"candidate_cooldown_until"`
	Lifecycle     string           `json:"lifecycle_state"`
	Disposition   string           `json:"next_timing_disposition"`
	Control       string           `json:"random_control_id"`
	Profile       string           `json:"random_profile_id"`
	Namespace     string           `json:"random_namespace"`
}

func schedulingActivityCursorFor(policy scheduledPolicy, state map[string]any) (schedulingActivityCursor, error) {
	var cursor schedulingActivityCursor
	if err := encodeTo(state, &cursor); err != nil {
		return cursor, err
	}
	count := len(policy.Actions)
	if cursor.Index < 0 || cursor.Index >= count || len(policy.CandidateIDs) != count || len(policy.Weights) != count || len(policy.Dependencies) != count || len(policy.RetryFailures) != count || len(policy.MaxRetries) != count || len(policy.Cooldowns) != count || cursor.Occurrence < 0 || cursor.Retry < 0 || cursor.Attempted < 0 || cursor.BurstPosition < 0 || cursor.BurstSize < 1 || cursor.BurstPosition >= cursor.BurstSize || cursor.Cooldowns == nil {
		return cursor, schedulingUnavailable()
	}
	return cursor, nil
}

// eligibleActivityWeights returns the candidates that are out of cooldown
// with their dependencies completed, their positive weights and the total.
func eligibleActivityWeights(policy scheduledPolicy, cursor schedulingActivityCursor, tick int64) ([]int, []*big.Int, *big.Int, error) {
	indices := []int{}
	weights := make([]*big.Int, 0, len(policy.Actions))
	total := new(big.Int)
	for i, candidate := range policy.CandidateIDs {
		if cursor.Cooldowns[candidate] > tick || !dependenciesCompleted(policy.Dependencies[i], cursor.Completed) {
			continue
		}
		weight, valid := new(big.Int).SetString(string(policy.Weights[i]), 10)
		if !valid || weight.Sign() <= 0 {
			return nil, nil, nil, schedulingUnavailable()
		}
		indices = append(indices, i)
		weights = append(weights, weight)
		total.Add(total, weight)
	}
	return indices, weights, total, nil
}

func dependenciesCompleted(dependencies, completed []string) bool {
	for _, dependency := range dependencies {
		if !slices.Contains(completed, dependency) {
			return false
		}
	}
	return true
}

func (p *runtimeOwner) selectSchedulingActivity(policy scheduledPolicy, state map[string]any, tick int64) (*int, error) {
	cursor, err := schedulingActivityCursorFor(policy, state)
	if err != nil {
		return nil, err
	}
	if cursor.Retry > 0 {
		return new(cursor.Index), nil
	}
	indices, weights, total, err := eligibleActivityWeights(policy, cursor, tick)
	if err != nil {
		return nil, err
	}
	if len(indices) == 0 {
		return nil, nil //nolint:nilnil // No activity is selectable at this tick.
	}
	control, found := p.stochastic[policy.Stochastic]
	if !found {
		return nil, schedulingUnavailable()
	}
	maximum := new(big.Int).Sub(total, big.NewInt(1))
	draw, err := processor.ParticipantActivityInteger(control, processor.ParticipantActivityDraw{
		PolicyAddress: policy.Address, ParticipantAddress: cursor.Participant, Segment: cursor.Segment, Occurrence: cursor.Occurrence, Coordinate: 1,
	}, "0", json.Number(maximum.String()))
	if err != nil {
		return nil, err
	}
	selected, valid := new(big.Int).SetString(string(draw), 10)
	if !valid {
		return nil, schedulingUnavailable()
	}
	boundary := new(big.Int)
	for i, index := range indices {
		boundary.Add(boundary, weights[i])
		if selected.Cmp(boundary) < 0 {
			return new(index), nil
		}
	}
	return nil, schedulingUnavailable()
}

func schedulingActivityAttempt(policy scheduledPolicy, cursor schedulingActivityCursor, retry int64) string {
	return fmt.Sprintf("%s:%s:episode=%s:segment=%d:occurrence=%d:retry=%d", policy.Address, cursor.Participant, cursor.Episode, cursor.Segment, cursor.Occurrence, retry)
}

func (p *runtimeOwner) advanceSchedulingActivity(policy scheduledPolicy, state map[string]any, tick int64, instance string, success bool, failure *string, protocol bool) (map[string]any, error) {
	cursor, err := schedulingActivityCursorFor(policy, state)
	if err != nil {
		return nil, err
	}
	state, err = transportObject(state)
	if err != nil {
		return nil, err
	}
	attempted, err := schedulingAdd(cursor.Attempted, 1)
	if err != nil {
		return nil, err
	}
	limit, err := resourceQuantityNumber(policy.Attempts)
	if err != nil {
		return nil, err
	}
	retries, err := resourceQuantityNumber(policy.MaxRetries[cursor.Index])
	if err != nil {
		return nil, err
	}
	failed, err := countIf(cursor.Failed, !success)
	if err != nil {
		return nil, err
	}
	state["attempted_actions"], state["failed_actions"], state["last_action_instance_id"] = attempted, failed, instance
	candidate := policy.CandidateIDs[cursor.Index]
	state["last_candidate_id"] = candidate
	if !protocol && !success && retryableFailure(policy, cursor, failure, retries) && attempted < limit {
		state["current_retry"] = cursor.Retry + 1
		state["next_tick"] = tick
		return state, nil
	}
	return p.finishActivityOccurrence(policy, cursor, state, activityAttempt{tick: tick, attempted: attempted, limit: limit, success: success, protocol: protocol})
}

// activityAttempt is the outcome of one action attempt of an activity.
type activityAttempt struct {
	tick, attempted, limit int64
	success, protocol      bool
}

// finishActivityOccurrence ends the current occurrence after a final attempt.
// It records the completed candidate and its cooldown, the lifecycle and the
// next burst and timing.
func (p *runtimeOwner) finishActivityOccurrence(policy scheduledPolicy, cursor schedulingActivityCursor, state map[string]any, attempt activityAttempt) (map[string]any, error) {
	candidate := policy.CandidateIDs[cursor.Index]
	completed := completedCandidates(cursor.Completed, candidate, attempt.success)
	cooldown, err := resourceQuantityNumber(policy.Cooldowns[cursor.Index])
	if err != nil {
		return nil, err
	}
	if cursor.Cooldowns[candidate], err = schedulingAdd(attempt.tick, cooldown); err != nil {
		return nil, err
	}
	occurrence, err := schedulingAdd(cursor.Occurrence, 1)
	if err != nil {
		return nil, err
	}
	maximum, err := resourceQuantityNumber(policy.MaxOccurrences)
	if err != nil {
		return nil, err
	}
	lifecycle := cursor.Lifecycle
	switch {
	case attempt.protocol || !attempt.success && policy.Failure == failureStop:
		lifecycle = stateFailed
	case occurrence >= maximum || attempt.attempted >= attempt.limit:
		lifecycle = stateCompleted
	}
	next, err := p.nextActivityBurst(policy, cursor, lifecycle, occurrence, attempt.tick)
	if err != nil {
		return nil, err
	}
	succeeded, err := countIf(cursor.Succeeded, attempt.success)
	if err != nil {
		return nil, err
	}
	maps.Copy(state, map[string]any{keyLifecycleState: next.lifecycle, "next_tick": next.tick, keySucceededActions: succeeded, keyOccurrenceOrdinal: occurrence, "current_retry": 0, keyBurstPosition: next.position, "burst_size": next.size, "completed_candidate_ids": completed, "candidate_cooldown_until": cursor.Cooldowns, "next_timing_disposition": next.disposition})
	return state, nil
}

// retryableFailure reports whether the candidate retries the failure class
// and has a retry left.
func retryableFailure(policy scheduledPolicy, cursor schedulingActivityCursor, failure *string, retries int64) bool {
	return failure != nil && slices.Contains(policy.RetryFailures[cursor.Index], *failure) && cursor.Retry < retries
}

// completedCandidates adds a succeeded candidate once to the completed list.
func completedCandidates(prior []string, candidate string, success bool) []string {
	completed := slices.Clone(prior)
	if success && !slices.Contains(completed, candidate) {
		completed = append(completed, candidate)
	}
	if completed == nil {
		completed = []string{}
	}
	return completed
}

// countIf adds one to a counter when the condition holds.
func countIf(count int64, condition bool) (int64, error) {
	if !condition {
		return count, nil
	}
	return schedulingAdd(count, 1)
}

// activityBurst is the burst position and next timing after one action.
type activityBurst struct {
	lifecycle   string
	position    int64
	size        int64
	tick        int64
	disposition string
}

// nextActivityBurst continues a running burst or draws the next burst and its
// timing. A running activity without a next timing completes.
func (p *runtimeOwner) nextActivityBurst(policy scheduledPolicy, cursor schedulingActivityCursor, lifecycle string, occurrence, tick int64) (activityBurst, error) {
	burst := activityBurst{lifecycle: lifecycle, position: cursor.BurstPosition, size: cursor.BurstSize, tick: tick, disposition: cursor.Disposition}
	if lifecycle != stateRunning {
		return burst, nil
	}
	if burst.position+1 < burst.size {
		burst.position++
		return burst, nil
	}
	burst.position = 0
	size, err := p.activityDraw(policy, cursor.Participant, cursor.Segment, occurrence, 2, "1", policy.MaxBurst)
	if err != nil {
		return activityBurst{}, err
	}
	burst.size = size
	next, disposition, err := p.nextActivityTiming(policy, cursor.Participant, cursor.Segment, occurrence, tick)
	if err != nil {
		return activityBurst{}, err
	}
	burst.disposition = disposition
	if next == nil {
		burst.lifecycle = stateCompleted
	} else {
		burst.tick = *next
	}
	return burst, nil
}

func schedulingActivityProvenance(policy scheduledPolicy, state map[string]any, tick int64, instance, terminal string) (map[string]any, error) {
	cursor, err := schedulingActivityCursorFor(policy, state)
	if err != nil {
		return nil, err
	}
	var predecessor *string
	if cursor.Retry > 0 {
		predecessor = new(schedulingActivityAttempt(policy, cursor, cursor.Retry-1))
	}
	disposition := cursor.Disposition
	if cursor.BurstPosition > 0 {
		disposition = "burst"
	}
	if cursor.Retry > 0 {
		disposition = "retry"
	}
	return map[string]any{keyPolicyAddress: policy.Address, "policy_profile": policy.Profile, "occurrence_id": fmt.Sprintf("%s:%s:segment=%d:occurrence=%d", policy.Address, cursor.Participant, cursor.Segment, cursor.Occurrence), keyAttemptID: instance, "predecessor_attempt_id": predecessor, "candidate_id": policy.CandidateIDs[cursor.Index], "dependency_candidate_ids": policy.Dependencies[cursor.Index], "timing_tick": tick, "timing_disposition": disposition, keyBurstPosition: cursor.BurstPosition, keyRandomControlID: cursor.Control, keyRandomProfileID: cursor.Profile, "random_address": map[string]any{"namespace": cursor.Namespace, keyPolicyAddress: policy.Address, keyParticipantAddress: cursor.Participant, keyTimeSegment: cursor.Segment, keyOccurrenceOrdinal: cursor.Occurrence, "draw_purpose": "agent-policy", "local_coordinate": 1}, "terminal_outcome": terminal}, nil
}

func (p *runtimeOwner) finishEmptySchedulingActivity(policy scheduledPolicy, snapshot *binding.RuntimeSnapshotV1, key string, document map[string]any, tick int64) error {
	cursor, err := schedulingActivityCursorFor(policy, document)
	if err != nil {
		return err
	}
	lifecycle := stateCompleted
	nextTick := tick
	if policy.EmptyEligible != "complete" {
		next, _, timingErr := p.nextActivityTiming(policy, cursor.Participant, cursor.Segment, cursor.Occurrence, tick)
		if timingErr != nil {
			return timingErr
		}
		if next != nil {
			lifecycle = stateRunning
			nextTick = *next
		}
	}
	document[keyLifecycleState], document["next_tick"] = lifecycle, nextTick
	states := ensuredRows(&snapshot.ParticipantAutonomousExecutionStates)
	state := states[key]
	if err = encodeTo(document, &state); err != nil {
		return err
	}
	states[key] = state
	return setField(&snapshot.ParticipantAutonomousExecutionStates, states)
}

func annotateSchedulingActivity(snapshot *binding.RuntimeSnapshotV1, policy scheduledPolicy, state map[string]any, tick int64, instance, terminal string) error {
	provenance, err := schedulingActivityProvenance(policy, state, tick, instance, terminal)
	if err != nil {
		return err
	}
	participant, _ := state[keyParticipantAddress].(string)
	histories := ensuredRows(&snapshot.ParticipantBehaviorHistory)
	events := slices.Clone(histories[participant])
	for i, event := range events {
		id, _ := event.ActionInstanceId.Value()
		if id != instance {
			continue
		}
		document, err := transportObject(event)
		if err != nil {
			return err
		}
		document["activity_provenance"] = provenance
		normalizeSchedulingActivityHistory(document)
		if err = encodeTo(document, &event); err != nil {
			return err
		}
		events[i] = event
	}
	histories[participant] = events
	return setField(&snapshot.ParticipantBehaviorHistory, histories)
}

func schedulingActionTargets(policy scheduledPolicy, action string) ([]string, error) {
	var projection struct {
		Bindings []struct {
			Action  string   `json:"action_contract_address"`
			Targets []string `json:"target_addresses"`
		} `json:"execution_bindings"`
	}
	if json.Unmarshal(policy.raw, &projection) != nil {
		return nil, invalidCommand()
	}
	var targets []string
	matches := 0
	for _, binding := range projection.Bindings {
		if binding.Action == action {
			targets = slices.Clone(binding.Targets)
			matches++
		}
	}
	if matches != 1 {
		return nil, invalidCommand()
	}
	return targets, nil
}

// Activity enrichment uses the reference contract's full history projection.
// Fields with conditional omission keep that omission.
func normalizeSchedulingActivityHistory(event map[string]any) {
	runtimecontract.NormalizeParticipantBehaviorEvent(event)
}
