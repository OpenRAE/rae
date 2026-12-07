package control

import (
	"context"
	"encoding/json"
	"math"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/address"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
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
	if !validTimeRequest(request) {
		return runtimecontract.ApplyResult{}, invalidCommand()
	}
	if err := p.authorize(ctx, identity, "time."+string(request.Action)); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	if !componentPresent(p.target.components.Time) {
		return runtimecontract.ApplyResult{}, timeUnavailable()
	}
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	state, err := p.timeState(baseline.Snapshot)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	clocks, _ := state.Clocks.Value()
	if _, exists := clocks[request.Clock]; !exists {
		return runtimecontract.ApplyResult{}, timeUnavailable()
	}
	commitment, err := commitmentOf(map[string]any{
		keyDomain: "raes.runtime.control-plane.composition-phase.request-commitment/v1",
		keyRequest: map[string]any{keyPhase: "runtime.time." + string(request.Action), "clock": request.Clock,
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
	if out != nil {
		return *out, nil
	}
	id, _ := receipt.OperationId.Value()
	if status, readErr := p.Operation(context.WithoutCancel(ctx), identity, id); readErr == nil {
		value, _ := status.State.Value()
		if value == stateIndeterminate {
			return runtimecontract.ApplyResult{}, timeEvidenceMismatch()
		}
	}
	return runtimecontract.ApplyResult{Success: false, Snapshot: baseline.Snapshot}, nil
}

func (p *runtimeOwner) checkedTimeEffect(request TimeRequest, baseline binding.RuntimeSnapshotV1, state binding.TimeRuntimeStateV1) applyEffect {
	return func(ctx context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
		out, applyErr := p.applyTimeEffect(ctx, request, snapshot)
		if applyErr != nil {
			return runtimecontract.ApplyResult{}, applyErr
		}
		if out.Success && !p.validTimeSuccess(request, baseline, out.Snapshot, state) {
			return runtimecontract.ApplyResult{}, timeEvidenceMismatch()
		}
		if !out.Success && !sameWire(baseline, out.Snapshot) {
			return runtimecontract.ApplyResult{}, timeEvidenceMismatch()
		}
		return out, nil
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
		if !exists || key != request.Clock && !slices.Equal(old, proposal) {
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

func hasTimeEvent(before, after json.RawMessage, request TimeRequest) bool {
	var old, updated timeHistory
	if json.Unmarshal(before, &old) != nil || json.Unmarshal(after, &updated) != nil ||
		old.timeAuthority != updated.timeAuthority ||
		len(updated.Events) != len(old.Events)+1 ||
		!slices.EqualFunc(old.Events, updated.Events[:len(old.Events)], slices.Equal) {
		return false
	}
	var event struct {
		Kind string `json:"kind"`
	}
	kind := string(request.Action)
	if request.Action == ResetTime && request.Replay {
		kind = "replay"
	}
	if json.Unmarshal(updated.Events[len(old.Events)], &event) != nil || event.Kind != kind {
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
