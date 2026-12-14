package control

import (
	"context"
	"fmt"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const autonomousV1 = "participant-autonomous-execution/v1"

// schedulingLedger persists the native boundary of one scheduler pass.
// Claims precede native effects; a settlement retains each dispatched outcome.
type schedulingLedger interface {
	// release runs one policy release pass, which may start native episodes.
	release(ctx context.Context, policy scheduledPolicy, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error)
	// claim retains the reserved dispatch cut before the native call.
	claim(ctx context.Context, request runtimecontract.ParticipantActionRequest, reserved binding.RuntimeSnapshotV1) error
	// authoritative returns the serialized commit owner's current state.
	authoritative(ctx context.Context) (binding.RuntimeSnapshotV1, error)
	// settle retains the outcome of the claimed dispatch. A nil result keeps
	// the dispatch indeterminate and its reservation in place.
	settle(ctx context.Context, settled *runtimecontract.ApplyResult) error
	// claimBatch retains one child claim per request before one native batch
	// call. A failed claim leaves no claim of the batch open.
	claimBatch(ctx context.Context, requests []runtimecontract.ParticipantActionRequest, reserved binding.RuntimeSnapshotV1) error
	// settleBatch retains the batch outcome; each claim takes its own state.
	settleBatch(ctx context.Context, settled runtimecontract.ApplyResult, states []string) error
	// dispatches returns the open dispatch claims in claim order.
	dispatches() []provider.OperationRecord
	// passClaim returns the running composition-phase pass claim, or nil.
	passClaim() provider.OperationRecord
}

// schedulingRun accumulates one deterministic scheduler pass.
type schedulingRun struct {
	snapshot    binding.RuntimeSnapshotV1
	changed     []string
	diagnostics []diagnostic.Diagnostic
	failed      bool
	// tools is the claimed tool-action composition of the pass, or nil.
	tools    *toolConfiguration
	sessions []*toolPort
	// cancelled is the cancellation that stopped the pass after its state settled.
	cancelled error
}

// cancel stops the pass after a settled cancellation.
func (r *schedulingRun) cancel(cause error) {
	r.cancelled, r.failed = cause, true
}

// settledCancellationError carries the state that a pass settled before a
// cancellation. The commit owner retains it; the cancellation then propagates.
type settledCancellationError struct {
	result runtimecontract.ApplyResult
	cause  error
}

func (c *settledCancellationError) Error() string { return c.cause.Error() }

func (c *settledCancellationError) Unwrap() error { return c.cause }

func (r *schedulingRun) fail(findings ...diagnostic.Diagnostic) {
	r.diagnostics = append(r.diagnostics, findings...)
	r.failed = true
}

func (r *schedulingRun) result() runtimecontract.ApplyResult {
	return runtimecontract.ApplyResult{Success: !r.failed, Snapshot: r.snapshot, Diagnostics: r.diagnostics, ChangedAddresses: appendUnique([]string{}, r.changed...)}
}

func schedulingDiagnostic(code, address string) diagnostic.Diagnostic {
	return diagnostic.Diagnostic{Code: code, Domain: participantDomain, Address: address, Severity: severityError, Message: "The participant scheduling operation could not proceed."}
}

// dueContext names one participant at one governed cadence boundary.
type dueContext struct {
	policy      scheduledPolicy
	participant string
	key         string
	tick        int64
	period      int64
}

// runSchedulingDue releases ready participants and runs each due action.
func (p *runtimeOwner) runSchedulingDue(ctx context.Context, snapshot binding.RuntimeSnapshotV1, ledger schedulingLedger) (runtimecontract.ApplyResult, error) {
	tools, err := p.toolConfiguration()
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	run := &schedulingRun{snapshot: snapshot, tools: tools}
	for _, policy := range p.scheduling.policies {
		if err = p.runSchedulingPolicy(ctx, policy, run, ledger); err != nil {
			break
		}
		if run.failed {
			break
		}
	}
	// Every terminal path closes the ports of the pass.
	if settleErr := p.settleToolSessions(ctx, run); err == nil {
		err = settleErr
	}
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	if run.cancelled != nil {
		return runtimecontract.ApplyResult{}, &settledCancellationError{result: run.result(), cause: run.cancelled}
	}
	return run.result(), nil
}

// admitSchedulingPolicy releases the waiting participants of an accepting
// policy. It reports whether the pass continues with the policy.
func (p *runtimeOwner) admitSchedulingPolicy(ctx context.Context, policy scheduledPolicy, run *schedulingRun, ledger schedulingLedger) (bool, error) {
	services, _ := run.snapshot.ParticipantExecutionServices.Value()
	if _, found := services[policy.Address]; !found {
		run.fail(schedulingDiagnostic("runtime.participant-execution-state-missing", policy.Address))
		return false, nil
	}
	if !schedulingServiceAccepts(run.snapshot, policy.Address) {
		return false, nil
	}
	released, err := ledger.release(ctx, policy, run.snapshot)
	if err != nil {
		return false, err
	}
	run.snapshot = released.Snapshot
	run.changed = append(run.changed, released.ChangedAddresses...)
	if !released.Success {
		run.fail(released.Diagnostics...)
		return false, nil
	}
	run.diagnostics = append(run.diagnostics, released.Diagnostics...)
	return true, nil
}

func (p *runtimeOwner) runSchedulingPolicy(ctx context.Context, policy scheduledPolicy, run *schedulingRun, ledger schedulingLedger) error {
	if ready, err := p.admitSchedulingPolicy(ctx, policy, run, ledger); err != nil || !ready {
		return err
	}
	_, tick, err := schedulingCoordinate(run.snapshot, policy.Clock)
	if err != nil {
		return err
	}
	period := int64(0)
	if policy.Profile == autonomousV1 {
		if _, period, err = schedulingCadence(policy, p.scheduling.model.View().TimeModel); err != nil {
			return err
		}
	}
	if !schedulingServiceHasCapacity(run.snapshot, policy.Address) {
		return p.blockSchedulingCapacity(policy, tick, run)
	}
	if handled, concurrentErr := p.runSchedulingConcurrent(ctx, policy, tick, period, run, ledger); concurrentErr != nil || handled {
		return concurrentErr
	}
	for _, participant := range policy.Participants {
		if !schedulingReleased(run.snapshot, policy, participant) {
			continue
		}
		due := dueContext{policy: policy, participant: participant, key: schedulingStateKey(policy.Address, participant), tick: tick, period: period}
		if err = p.runParticipantDue(ctx, due, run, ledger); err != nil || run.failed {
			return err
		}
	}
	return nil
}

func schedulingServiceHasCapacity(snapshot binding.RuntimeSnapshotV1, scope string) bool {
	services, _ := snapshot.ParticipantExecutionServices.Value()
	service := services[scope]
	capacity, e1 := resourceFieldNumber(service.Capacity)
	reserved, e2 := resourceFieldNumber(service.Reserved)
	flight, e3 := resourceFieldNumber(service.InFlight)
	return e1 == nil && e2 == nil && e3 == nil && reserved+flight < capacity
}

// blockSchedulingCapacity reports a missed cadence first, then due work that
// exhausted service capacity. Work that is not due leaves the pass successful.
func (p *runtimeOwner) blockSchedulingCapacity(policy scheduledPolicy, tick int64, run *schedulingRun) error {
	limit, err := resourceQuantityNumber(policy.Attempts)
	if err != nil {
		return err
	}
	for _, participant := range policy.Participants {
		if !schedulingReleased(run.snapshot, policy, participant) {
			continue
		}
		key := schedulingStateKey(policy.Address, participant)
		state, err := schedulingStateDocument(run.snapshot, key)
		if err != nil {
			return err
		}
		cursor, err := dueCursorOf(state)
		if err != nil {
			return err
		}
		if cursor.Lifecycle == stateRunning && cursor.Next < tick {
			run.fail(cadenceMissed(key))
			return nil
		}
		if cursor.Lifecycle == stateRunning && cursor.Next == tick && cursor.Attempted < limit && cursor.InFlight == 0 {
			run.fail(schedulingDiagnostic("runtime.participant-execution-capacity-blocked", policy.Address))
			return nil
		}
	}
	return nil
}

func cadenceMissed(key string) diagnostic.Diagnostic {
	return schedulingDiagnostic("runtime.participant-autonomous-cadence-missed", key)
}

// dueCursor reads the scheduler counters that decide whether work is due.
type dueCursor struct {
	Lifecycle string `json:"lifecycle_state"`
	Next      int64  `json:"next_tick"`
	Attempted int64  `json:"attempted_actions"`
	InFlight  int64  `json:"in_flight"`
	Index     int64  `json:"next_action_index"`
	Segment   int64  `json:"time_segment"`
	Episode   string `json:"episode_id"`
}

func dueCursorOf(state map[string]any) (dueCursor, error) {
	var cursor dueCursor
	if err := encodeTo(state, &cursor); err != nil {
		return cursor, schedulingUnavailable()
	}
	return cursor, nil
}

func schedulingStateDocument(snapshot binding.RuntimeSnapshotV1, key string) (map[string]any, error) {
	states, _ := snapshot.ParticipantAutonomousExecutionStates.Value()
	state, found := states[key]
	if !found {
		return nil, schedulingUnavailable()
	}
	return transportObject(state)
}

func persistSchedulingState(snapshot *binding.RuntimeSnapshotV1, key string, document map[string]any) error {
	states := ensuredRows(&snapshot.ParticipantAutonomousExecutionStates)
	state := states[key]
	if err := encodeTo(document, &state); err != nil {
		return err
	}
	states[key] = state
	return setField(&snapshot.ParticipantAutonomousExecutionStates, states)
}

// selectDueActivity selects the next action candidate of an activity
// policy. Without an eligible candidate it finishes the activity occurrence.
func (p *runtimeOwner) selectDueActivity(due dueContext, state map[string]any, run *schedulingRun) (bool, error) {
	selected, err := p.selectSchedulingActivity(due.policy, state, due.tick)
	if err != nil {
		return false, err
	}
	if selected != nil {
		state["next_action_index"] = *selected
		return false, nil
	}
	if err = p.finishEmptySchedulingActivity(due.policy, &run.snapshot, due.key, state, due.tick); err != nil {
		return false, err
	}
	run.changed = append(run.changed, due.key)
	return true, nil
}

// dueNow reports whether the participant has an action due at this tick. A
// running participant that missed its cadence fails the pass.
func dueNow(cursor dueCursor, due dueContext, limit int64, run *schedulingRun) bool {
	if cursor.Lifecycle == stateRunning && cursor.Next < due.tick {
		run.fail(cadenceMissed(due.key))
		return false
	}
	return cursor.Lifecycle == stateRunning && cursor.Next == due.tick && cursor.Attempted < limit && cursor.InFlight == 0
}

// runParticipantDue runs one participant while its governed boundary is due.
func (p *runtimeOwner) runParticipantDue(ctx context.Context, due dueContext, run *schedulingRun, ledger schedulingLedger) error {
	limit, err := resourceQuantityNumber(due.policy.Attempts)
	if err != nil {
		return err
	}
	state, err := schedulingStateDocument(run.snapshot, due.key)
	if err != nil {
		return err
	}
	for !run.failed {
		cursor, err := dueCursorOf(state)
		if err != nil {
			return err
		}
		if !dueNow(cursor, due, limit, run) {
			return nil
		}
		if due.policy.Profile != autonomousV1 {
			if finished, selectErr := p.selectDueActivity(due, state, run); selectErr != nil || finished {
				return selectErr
			}
		}
		if state, err = p.runScheduledAction(ctx, due, state, run, ledger); err != nil {
			return err
		}
	}
	return nil
}

// scheduledInstance returns the deterministic action instance of the current attempt.
func scheduledInstance(due dueContext, state map[string]any) (string, error) {
	if due.policy.Profile == autonomousV1 {
		cursor, err := dueCursorOf(state)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%s:%s:%d", due.policy.Address, due.participant, cursor.Attempted), nil
	}
	cursor, err := schedulingActivityCursorFor(due.policy, state)
	if err != nil {
		return "", err
	}
	return schedulingActivityAttempt(due.policy, cursor, cursor.Retry), nil
}

// nextScheduledState advances a v1 participant after one attempt.
func nextScheduledState(due dueContext, state map[string]any, instance string, succeeded, protocolFailure bool) (map[string]any, error) {
	var counters struct {
		dueCursor

		Succeeded int64 `json:"succeeded_actions"`
		Failed    int64 `json:"failed_actions"`
	}
	if err := encodeTo(state, &counters); err != nil {
		return nil, schedulingUnavailable()
	}
	limit, err := resourceQuantityNumber(due.policy.Attempts)
	if err != nil {
		return nil, err
	}
	next, err := transportObject(state)
	if err != nil {
		return nil, err
	}
	attempted, err := schedulingAdd(counters.Attempted, 1)
	if err != nil {
		return nil, err
	}
	nextTick, err := schedulingAdd(counters.Next, due.period)
	if err != nil {
		return nil, err
	}
	lifecycle := counters.Lifecycle
	switch {
	case protocolFailure || !succeeded && due.policy.Failure == failureStop:
		lifecycle = stateFailed
	case attempted >= limit:
		lifecycle = stateCompleted
	}
	next[keyLifecycleState], next["next_tick"], next["attempted_actions"] = lifecycle, nextTick, attempted
	next["next_action_index"] = (counters.Index + 1) % int64(len(due.policy.Actions))
	if succeeded {
		next[keySucceededActions] = counters.Succeeded + 1
	} else {
		next["failed_actions"] = counters.Failed + 1
	}
	next["last_action_instance_id"] = instance
	return next, nil
}

func scheduledAction(due dueContext, state map[string]any) (string, error) {
	cursor, err := dueCursorOf(state)
	if err != nil {
		return "", err
	}
	if cursor.Index < 0 || cursor.Index >= int64(len(due.policy.Actions)) {
		return "", schedulingUnavailable()
	}
	return due.policy.Actions[cursor.Index], nil
}
