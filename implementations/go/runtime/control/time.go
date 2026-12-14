package control

import (
	"context"
	"encoding/json"
	"math"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/address"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

var _ TimeControl = (*runtimeOwner)(nil)

func timeUnavailable() error {
	return fault.New(fault.Conflict, "runtime-time-unavailable", nil)
}

func timeEvidenceMismatch() error {
	return fault.New(fault.EvidenceIntegrity, "runtime-time-evidence-mismatch", nil)
}

func (p *runtimeOwner) timeState(snapshot binding.RuntimeSnapshotV1) (binding.TimeRuntimeStateV1, error) {
	body, present := snapshot.TimeModelState.Value()
	if !present || len(body) == 0 {
		return binding.TimeRuntimeStateV1{}, timeUnavailable()
	}
	if p.validator.CheckPortable("time-runtime-state-v1", body, snapshotLimits()) != nil {
		return binding.TimeRuntimeStateV1{}, timeEvidenceMismatch()
	}
	var state binding.TimeRuntimeStateV1
	if json.Unmarshal(body, &state) != nil {
		return binding.TimeRuntimeStateV1{}, timeEvidenceMismatch()
	}
	return state, nil
}

func (p *runtimeOwner) ReadTime(ctx context.Context, identity Identity) (binding.TimeRuntimeStateV1, error) {
	return valueFree(p.readTime(ctx, identity))
}

func (p *runtimeOwner) readTime(ctx context.Context, identity Identity) (binding.TimeRuntimeStateV1, error) {
	if err := p.authorize(ctx, identity, "time.read"); err != nil {
		return binding.TimeRuntimeStateV1{}, err
	}
	if !componentPresent(p.target.components.Time) {
		return binding.TimeRuntimeStateV1{}, timeUnavailable()
	}
	base, err := p.loadSnapshot(ctx)
	if err != nil {
		return binding.TimeRuntimeStateV1{}, err
	}
	committed, err := p.timeState(base.Snapshot)
	if err != nil {
		return binding.TimeRuntimeStateV1{}, err
	}
	detached, err := isolatedSnapshot(base.Snapshot)
	if err != nil {
		return binding.TimeRuntimeStateV1{}, err
	}
	observed, err := boundedCall(ctx, p, execution.Control, p.supervision.Observation, func(ctx context.Context) (binding.TimeRuntimeStateV1, error) {
		return p.target.components.Time.State(ctx, detached)
	})
	if err != nil || admission.CheckTransport(observed, snapshotLimits()) != nil ||
		!sameWire(committed, observed) {
		return binding.TimeRuntimeStateV1{}, timeEvidenceMismatch()
	}
	return committed, nil
}

func (p *runtimeOwner) ApplyTime(ctx context.Context, identity Identity, request TimeRequest) (runtimecontract.ApplyResult, error) {
	return valueFree(p.doApplyTime(ctx, identity, request))
}

func (p *runtimeOwner) doApplyTime(ctx context.Context, identity Identity, request TimeRequest) (runtimecontract.ApplyResult, error) {
	return p.applyTime(ctx, identity, request, nil)
}

// applyTime claims the transition against expected when it is set. A changed
// snapshot refuses the claim as stale.
func (p *runtimeOwner) applyTime(ctx context.Context, identity Identity, request TimeRequest, expected *binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	if !validTimeRequest(request) {
		return runtimecontract.ApplyResult{}, invalidCommand()
	}
	if err := p.authorize(ctx, identity, "time."+string(request.Action)); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	if !componentPresent(p.target.components.Time) {
		return runtimecontract.ApplyResult{}, timeUnavailable()
	}
	synchronize := p.scheduling != nil && slices.Contains([]TimeAction{AdvanceTime, ResumeTime, JumpTime}, request.Action)
	if synchronize {
		if err := p.authorize(ctx, identity, participantActionKind); err != nil {
			return runtimecontract.ApplyResult{}, err
		}
	}
	baseline, state, err := p.timeBaseline(ctx, request.Clock, expected)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	commitment, err := commitmentOf(map[string]any{
		keyDomain: "raes.runtime.control-plane.composition-phase.request-commitment/v1",
		keyRequest: map[string]any{keyPhase: timePhase(request.Action), "clock": request.Clock,
			"tick": request.Tick, "microstep": request.Microstep, "replay": request.Replay},
		keyBaseSnapshot: nil,
	})
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	effect := effectRequest{
		kind: compositionPhaseKind, domain: provisioningDomain, base: &baseline.Snapshot,
		commitment: requestCommitment{valueFree: commitment},
		apply:      p.checkedTimeEffect(request, baseline.Snapshot, state),
	}
	receipt, out, err := p.submitEffect(ctx, identity, effect)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	if out == nil {
		return p.unappliedTimeResult(ctx, identity, receipt, baseline)
	}
	if out.Success && synchronize {
		return p.synchronizeSchedulingTime(ctx, identity, receipt, *out)
	}
	return *out, nil
}

// timeBaseline loads the baseline, or uses the expected snapshot when it is
// set, and requires the clock in its time state.
func (p *runtimeOwner) timeBaseline(ctx context.Context, clock string, expected *binding.RuntimeSnapshotV1) (provider.SnapshotState, binding.TimeRuntimeStateV1, error) {
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return provider.SnapshotState{}, binding.TimeRuntimeStateV1{}, err
	}
	if expected != nil {
		baseline.Snapshot = *expected
	}
	state, err := p.timeState(baseline.Snapshot)
	if err != nil {
		return provider.SnapshotState{}, binding.TimeRuntimeStateV1{}, err
	}
	clocks, _ := state.Clocks.Value()
	if _, exists := clocks[clock]; !exists {
		return provider.SnapshotState{}, binding.TimeRuntimeStateV1{}, timeUnavailable()
	}
	return baseline, state, nil
}

// unappliedTimeResult refuses a time action without an applied result. An
// indeterminate operation is a time evidence mismatch.
func (p *runtimeOwner) unappliedTimeResult(ctx context.Context, identity Identity, receipt binding.OperationReceiptV1, baseline provider.SnapshotState) (runtimecontract.ApplyResult, error) {
	id, _ := receipt.OperationId.Value()
	if status, readErr := p.Operation(context.WithoutCancel(ctx), identity, id); readErr == nil {
		value, _ := status.State.Value()
		if value == stateIndeterminate {
			return runtimecontract.ApplyResult{}, timeEvidenceMismatch()
		}
	}
	return runtimecontract.ApplyResult{Success: false, Snapshot: baseline.Snapshot}, nil
}

// checkTimeOutcome checks a successful time result without its coordinated
// episode deltas, and requires a refused result to keep the baseline.
func (p *runtimeOwner) checkTimeOutcome(request TimeRequest, baseline binding.RuntimeSnapshotV1, out runtimecontract.ApplyResult, state binding.TimeRuntimeStateV1) error {
	if !out.Success {
		if !sameWire(baseline, out.Snapshot) {
			return timeEvidenceMismatch()
		}
		return nil
	}
	timeOnly := out.Snapshot
	if request.Action == ResetTime && p.scheduling != nil {
		var err error
		if timeOnly, err = p.schedulingResetProjection(baseline, out.Snapshot, request.Clock); err != nil {
			return err
		}
	}
	if !p.validTimeSuccess(request, baseline, timeOnly, state) {
		return timeEvidenceMismatch()
	}
	return nil
}

// syncSchedulingTime applies a successful clock reset, pause or resume to
// the participant scheduling state and verifies the episode result. An
// invalid scheduling readback refuses the time action.
func (p *runtimeOwner) syncSchedulingTime(ctx context.Context, request TimeRequest, baseline binding.RuntimeSnapshotV1, out runtimecontract.ApplyResult) (runtimecontract.ApplyResult, error) {
	var synced runtimecontract.ApplyResult
	var err error
	switch request.Action {
	case ResetTime:
		synced, err = p.resetSchedulingClock(ctx, out.Snapshot, request.Clock, false)
	case PauseTime, ResumeTime:
		synced, err = p.setSchedulingClockLifecycle(out.Snapshot, request.Clock, request.Action == PauseTime)
	case AdvanceTime, JumpTime:
		return p.verifiedEpisodeResult(baseline, out, timePhase(request.Action)), nil
	default:
		return runtimecontract.ApplyResult{}, invalidCommand()
	}
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	if !synced.Success {
		return schedulingRefusal(baseline, autonomousReadbackInvalid, request.Clock), nil
	}
	out.Snapshot = synced.Snapshot
	out.ChangedAddresses = append(out.ChangedAddresses, synced.ChangedAddresses...)
	return p.verifiedEpisodeResult(baseline, out, timePhase(request.Action)), nil
}

func (p *runtimeOwner) checkedTimeEffect(request TimeRequest, baseline binding.RuntimeSnapshotV1, state binding.TimeRuntimeStateV1) applyEffect {
	return func(ctx context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
		if refusal := p.schedulingTimePreflight(snapshot, request); refusal != nil {
			return *refusal, nil
		}
		out, applyErr := p.applyTimeEffect(ctx, request, snapshot)
		if applyErr != nil {
			return runtimecontract.ApplyResult{}, applyErr
		}
		if err := p.checkTimeOutcome(request, baseline, out, state); err != nil {
			return runtimecontract.ApplyResult{}, err
		}
		if !out.Success || p.scheduling == nil {
			return p.verifiedEpisodeResult(baseline, out, timePhase(request.Action)), nil
		}
		return p.syncSchedulingTime(ctx, request, baseline, out)
	}
}

func validTimeRequest(request TimeRequest) bool {
	const maxExact = 1<<53 - 1
	if !address.Valid(request.Clock) || request.Tick < -maxExact || request.Tick > maxExact || request.Microstep < 0 || request.Microstep > maxExact {
		return false
	}
	switch request.Action {
	case AdvanceTime:
		return request.Tick >= 0 && (request.Tick != 0 || request.Microstep != 0) && !request.Replay
	case JumpTime:
		return !request.Replay
	case PauseTime, ResumeTime:
		return request.Tick == 0 && request.Microstep == 0 && !request.Replay
	case ResetTime:
		return request.Tick == 0 && request.Microstep == 0
	default:
		return false
	}
}

func (p *runtimeOwner) applyTimeEffect(ctx context.Context, request TimeRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	t := p.target.components.Time
	switch request.Action {
	case AdvanceTime:
		return t.Advance(ctx, request.Clock, request.Tick, request.Microstep, snapshot)
	case PauseTime:
		return t.Pause(ctx, request.Clock, snapshot)
	case ResumeTime:
		return t.Resume(ctx, request.Clock, snapshot)
	case JumpTime:
		return t.Jump(ctx, request.Clock, request.Tick, request.Microstep, snapshot)
	case ResetTime:
		if p.scheduling != nil {
			requests, err := p.schedulingClockResetRequests(snapshot, request.Clock)
			if err != nil {
				return runtimecontract.ApplyResult{}, err
			}
			if len(requests) > 0 {
				capabilities, _ := p.target.manifest.Capabilities.Value()
				raw, _ := capabilities.Time.Value()
				var support struct {
					Coordinated bool `json:"supports_coordinated_participant_reset"`
				}
				coordinator, timeOK := t.(backend.CoordinatedParticipantTimeRuntime)
				participants, participantOK := p.target.components.Participant.(backend.CoordinatedParticipantResetRuntime)
				if json.Unmarshal(raw, &support) != nil || !support.Coordinated || !timeOK || !participantOK || !componentPresent(coordinator) || !componentPresent(participants) {
					return schedulingRefusal(snapshot, "runtime.participant-coordinated-reset-unsupported", request.Clock), nil //nolint:nilerr // An unsupported coordinated reset is a refusal result.
				}
				return p.coordinatedEpisodeReset(ctx, coordinator, participants, request, requests, snapshot)
			}
		}
		return t.Reset(ctx, request.Clock, request.Replay, snapshot)
	default:
		return runtimecontract.ApplyResult{}, invalidCommand()
	}
}

func (p *runtimeOwner) validTimeSuccess(request TimeRequest, baseline, candidate binding.RuntimeSnapshotV1, expected binding.TimeRuntimeStateV1) bool {
	next, err := p.timeState(candidate)
	if err != nil {
		return false
	}
	candidate.TimeModelState = baseline.TimeModelState
	if !sameWire(baseline, candidate) {
		return false
	}
	beforeDigest, _ := expected.DeclarationDigest.Value()
	afterDigest, _ := next.DeclarationDigest.Value()
	before, _ := expected.Clocks.Value()
	after, _ := next.Clocks.Value()
	if beforeDigest == "" || beforeDigest != afterDigest || len(before) != len(after) {
		return false
	}
	for key, old := range before {
		proposal, exists := after[key]
		if !exists || key != request.Clock && !sameTimeJSON(old, proposal) {
			return false
		}
	}
	return hasTimeEvent(before[request.Clock], after[request.Clock], request)
}

type timeCoordinate struct {
	Tick      int64 `json:"tick"`
	Microstep int64 `json:"microstep"`
}

type timeAuthority struct {
	ClockAddress             string `json:"clock_address"`
	TimeDomainAddress        string `json:"time_domain_address"`
	AuthorityKind            string `json:"authority_kind"`
	AuthorityRef             string `json:"authority_ref"`
	ProgressionPolicyAddress string `json:"progression_policy_address"`
}

type timeHistory struct {
	timeAuthority

	Events     []json.RawMessage `json:"history"`
	Coordinate timeCoordinate    `json:"coordinate"`
	State      string            `json:"state"`
}

// timeSegmentMoved reports whether a reset or jump starts the next time
// segment and every other action keeps the segment.
func timeSegmentMoved(before, after json.RawMessage, action TimeAction) bool {
	beforeSegment, beforeOK := timeEventSegment(before)
	afterSegment, afterOK := timeEventSegment(after)
	if !beforeOK || !afterOK {
		return false
	}
	if action == ResetTime || action == JumpTime {
		return beforeSegment != math.MaxInt64 && afterSegment == beforeSegment+1
	}
	return afterSegment == beforeSegment
}

// timeEventKind reports whether the appended event has the kind of the
// action. A replayed reset records a replay event.
func timeEventKind(raw json.RawMessage, request TimeRequest) bool {
	var event struct {
		Kind string `json:"kind"`
	}
	kind := string(request.Action)
	if request.Action == ResetTime && request.Replay {
		kind = "replay"
	}
	return json.Unmarshal(raw, &event) == nil && event.Kind == kind
}

func hasTimeEvent(before, after json.RawMessage, request TimeRequest) bool {
	var old, updated timeHistory
	if json.Unmarshal(before, &old) != nil || json.Unmarshal(after, &updated) != nil ||
		old.timeAuthority != updated.timeAuthority ||
		len(updated.Events) != len(old.Events)+1 ||
		!slices.EqualFunc(old.Events, updated.Events[:len(old.Events)], sameTimeJSON) {
		return false
	}
	if !timeSegmentMoved(before, after, request.Action) || !timeEventKind(updated.Events[len(old.Events)], request) {
		return false
	}
	switch request.Action {
	case AdvanceTime:
		return matchesTimeAdvance(old, updated, request)
	case JumpTime:
		return updated.State == old.State && updated.Coordinate == (timeCoordinate{request.Tick, request.Microstep})
	case PauseTime:
		return old.State == stateRunning && updated.State == statePaused
	case ResumeTime:
		return old.State == statePaused && updated.State == stateRunning
	case ResetTime:
		return updated.State == stateRunning && (updated.Coordinate == old.Coordinate || updated.Coordinate == (timeCoordinate{}))
	default:
		return false
	}
}

func matchesTimeAdvance(old, updated timeHistory, request TimeRequest) bool {
	microstep := request.Microstep
	if request.Tick == 0 {
		if old.Coordinate.Microstep > math.MaxInt64-microstep {
			return false
		}
		microstep += old.Coordinate.Microstep
	}
	return old.State == stateRunning && updated.State == stateRunning && old.Coordinate.Tick <= math.MaxInt64-request.Tick &&
		updated.Coordinate.Tick == old.Coordinate.Tick+request.Tick && updated.Coordinate.Microstep == microstep
}

func timeEventSegment(raw json.RawMessage) (int64, bool) {
	var state struct {
		Coordinate struct {
			Segment *json.Number `json:"segment"`
		} `json:"coordinate"`
	}
	if json.Unmarshal(raw, &state) != nil || state.Coordinate.Segment == nil {
		return 0, false
	}
	segment, err := state.Coordinate.Segment.Int64()
	return segment, err == nil && segment >= 0
}

func sameTimeJSON(left, right json.RawMessage) bool {
	a, err := commitmentOf(left)
	if err != nil {
		return false
	}
	b, err := commitmentOf(right)
	return err == nil && a == b
}

func (p *runtimeOwner) synchronizeSchedulingTime(ctx context.Context, identity Identity, timeReceipt binding.OperationReceiptV1, result runtimecontract.ApplyResult) (runtimecontract.ApplyResult, error) {
	id, _ := timeReceipt.OperationId.Value()
	receipt, err := p.ApplyScheduling(ctx, identity, SchedulingRequest{Action: schedulingRunDue, IdempotencyKey: "time-due:" + id})
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	operation, _ := receipt.OperationId.Value()
	status, err := p.Operation(ctx, identity, operation)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	snapshot, err := p.loadSnapshot(ctx)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	state, _ := status.State.Value()
	changed, _ := status.ChangedAddresses.Value()
	diagnostics, _ := status.Diagnostics.Value()
	var findings []diagnostic.Diagnostic
	if err = encodeTo(diagnostics, &findings); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	result.Success = state == stateSucceeded
	result.Snapshot = snapshot.Snapshot
	result.ChangedAddresses = append(result.ChangedAddresses, changed...)
	result.Diagnostics = append(result.Diagnostics, findings...)
	return result, nil
}

// timePhase names the episode phase of a time action.
func timePhase(action TimeAction) string {
	return "runtime.time." + string(action)
}
