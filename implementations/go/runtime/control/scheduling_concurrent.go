package control

import (
	"context"
	"errors"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

const (
	concurrentBindingFailed     = "runtime.participant-concurrent-binding-failed"
	concurrentIsolationFailed   = "runtime.participant-concurrent-snapshot-isolation-failed"
	concurrentCommitInvalid     = "runtime.participant-concurrent-commit-invalid"
	concurrencyUnsupported      = "runtime.participant-concurrency-unsupported"
	concurrentReservationFailed = "runtime.participant-concurrent-reservation-failed"
	concurrentBatchFailed       = "runtime.participant-concurrent-batch-failed"
	concurrentCountInvalid      = "runtime.participant-concurrent-result-count-invalid"
	concurrentCommitConflict    = "runtime.participant-concurrent-commit-conflict"
	concurrentServiceFailed     = "runtime.participant-concurrent-service-settlement-failed"
	executionCapacityBlocked    = "runtime.participant-execution-capacity-blocked"
)

// concurrentPeer is one due participant of a concurrent due set.
type concurrentPeer struct {
	due      dueContext
	state    map[string]any
	dispatch scheduledDispatch
}

// runSchedulingConcurrent runs one due v1 occurrence for each participant
// with bounded overlap. It reports whether it handled the due set; an
// unhandled set runs on the serial path.
func (p *runtimeOwner) runSchedulingConcurrent(ctx context.Context, policy scheduledPolicy, tick, period int64, run *schedulingRun, ledger schedulingLedger) (bool, error) {
	if policy.Profile != autonomousV1 {
		return false, nil
	}
	peers, err := concurrentDue(policy, tick, period, run)
	if err != nil || run.failed {
		return true, err
	}
	capacity, err := resourceQuantityNumber(policy.Capacity)
	if err != nil {
		return true, err
	}
	if len(peers) < 2 || capacity < 2 {
		return false, nil
	}
	return true, p.runConcurrentDue(ctx, policy, peers, run, ledger)
}

// concurrentDue scans the released participants. A missed cadence fails
// the pass before any binding.
func concurrentDue(policy scheduledPolicy, tick, period int64, run *schedulingRun) ([]concurrentPeer, error) {
	limit, err := resourceQuantityNumber(policy.Attempts)
	if err != nil {
		return nil, err
	}
	peers := []concurrentPeer{}
	for _, participant := range policy.Participants {
		if !schedulingReleased(run.snapshot, policy, participant) {
			continue
		}
		due := dueContext{policy: policy, participant: participant, key: schedulingStateKey(policy.Address, participant), tick: tick, period: period}
		state, err := schedulingStateDocument(run.snapshot, due.key)
		if err != nil {
			return nil, err
		}
		cursor, err := dueCursorOf(state)
		if err != nil {
			return nil, err
		}
		if cursor.Lifecycle == stateRunning && cursor.Next < tick {
			run.fail(cadenceMissed(due.key))
			return nil, nil
		}
		if cursor.Lifecycle == stateRunning && cursor.Next == tick && cursor.Attempted < limit && cursor.InFlight == 0 {
			peers = append(peers, concurrentPeer{due: due, state: state})
		}
	}
	return peers, nil
}

// runConcurrentDue binds the due set once against one predecessor, runs
// independent prefixes as batches and runs the rest serially.
func (p *runtimeOwner) runConcurrentDue(ctx context.Context, policy scheduledPolicy, peers []concurrentPeer, run *schedulingRun, ledger schedulingLedger) error {
	predecessor, err := isolatedSnapshot(run.snapshot)
	if err != nil {
		run.fail(schedulingDiagnostic(concurrentIsolationFailed, policy.Address))
		return nil //nolint:nilerr // An isolation failure fails the pass with its diagnostic.
	}
	for i := range peers {
		peers[i].dispatch, err = p.bindScheduledRequest(ctx, peers[i].due, peers[i].state, predecessor)
		if err != nil {
			return refuseConcurrentBinding(err, policy, run)
		}
	}
	offset, err := p.runConcurrentBatches(ctx, policy, peers, run, ledger)
	if err != nil || run.failed {
		return err
	}
	if !p.concurrentStateValid(policy, run) {
		return nil
	}
	for _, peer := range peers[offset:] {
		if err = p.runParticipantDue(ctx, peer.due, run, ledger); err != nil || run.failed {
			return err
		}
	}
	return nil
}

// refuseConcurrentBinding records a refused binding of the due set. No
// native action was submitted. Integrity and authority faults propagate.
func refuseConcurrentBinding(err error, policy scheduledPolicy, run *schedulingRun) error {
	var refused *bindingRefusalError
	if !errors.As(err, &refused) {
		return err
	}
	if category, _ := fault.CategoryOf(refused.cause); category == fault.EvidenceIntegrity || category == fault.Authorization {
		return refused.cause
	}
	run.fail(schedulingDiagnostic(concurrentBindingFailed, policy.Address))
	return nil
}

// runConcurrentBatches dispatches capacity-bounded independent prefixes and
// returns the offset of the first peer that it did not dispatch.
func (p *runtimeOwner) runConcurrentBatches(ctx context.Context, policy scheduledPolicy, peers []concurrentPeer, run *schedulingRun, ledger schedulingLedger) (int, error) {
	offset := 0
	for len(peers)-offset >= 2 && !run.failed {
		available, err := availableConcurrentCapacity(policy, run.snapshot)
		if err != nil {
			return offset, err
		}
		if available == 0 {
			run.fail(schedulingDiagnostic(executionCapacityBlocked, policy.Address))
			break
		}
		if available < 2 {
			break
		}
		size, err := p.runConcurrentPrefix(ctx, policy, peers[offset:offset+min(available, len(peers)-offset)], run, ledger)
		if err != nil || size == 0 {
			return offset, err
		}
		offset += size
	}
	return offset, nil
}

// availableConcurrentCapacity bounds a batch by the policy and the service.
func availableConcurrentCapacity(policy scheduledPolicy, snapshot binding.RuntimeSnapshotV1) (int, error) {
	limit, err := resourceQuantityNumber(policy.Capacity)
	if err != nil {
		return 0, err
	}
	services, _ := snapshot.ParticipantExecutionServices.Value()
	service, found := services[policy.Address]
	if !found {
		return 0, nil
	}
	capacity, e1 := resourceFieldNumber(service.Capacity)
	reserved, e2 := resourceFieldNumber(service.Reserved)
	flight, e3 := resourceFieldNumber(service.InFlight)
	if e1 != nil || e2 != nil || e3 != nil {
		return 0, schedulingUnavailable()
	}
	return int(min(limit, max(0, capacity-reserved-flight))), nil
}

// independentPrefix returns the size of the longest prefix whose actions do
// not conflict under the authored interaction rule.
func independentPrefix(peers []concurrentPeer) (int, error) {
	selected := []*executionBinding{}
	for _, peer := range peers {
		cursor, err := dueCursorOf(peer.state)
		if err != nil {
			return 0, err
		}
		candidate, err := peer.due.policy.actionBinding(cursor.Index)
		if err != nil {
			return 0, err
		}
		for _, prior := range selected {
			if interactionsConflict(candidate, prior) {
				return len(selected), nil
			}
		}
		selected = append(selected, candidate)
	}
	return len(selected), nil
}

// concurrentTemporalBlocked reports whether a guarantee of the batch is
// already impossible. Such work runs on the serial path.
func (p *runtimeOwner) concurrentTemporalBlocked(peers []concurrentPeer, snapshot binding.RuntimeSnapshotV1) (bool, error) {
	for _, peer := range peers {
		_, impossible, err := p.temporalDispatchAssessments(peer.dispatch.input, snapshot)
		if err != nil || impossible {
			return impossible, err
		}
	}
	return false, nil
}

// currentPeerStates reads each peer state again before its batch.
func currentPeerStates(peers []concurrentPeer, snapshot binding.RuntimeSnapshotV1) ([]concurrentPeer, error) {
	chunk := make([]concurrentPeer, len(peers))
	for i, peer := range peers {
		state, err := schedulingStateDocument(snapshot, peer.due.key)
		if err != nil {
			return nil, err
		}
		peer.state = state
		chunk[i] = peer
	}
	return chunk, nil
}

// concurrentStateValid checks the complete batch state at the commit
// boundary and fails the pass when it is not valid.
func (p *runtimeOwner) concurrentStateValid(policy scheduledPolicy, run *schedulingRun) bool {
	if _, err := p.checkedSnapshot(run.snapshot); err != nil {
		run.fail(schedulingDiagnostic(concurrentCommitInvalid, policy.Address))
		return false
	}
	return true
}

// runConcurrentPrefix runs the independent prefix of the peers as one batch
// and returns its size. It returns zero when no batch of two or more runs.
func (p *runtimeOwner) runConcurrentPrefix(ctx context.Context, policy scheduledPolicy, peers []concurrentPeer, run *schedulingRun, ledger schedulingLedger) (int, error) {
	size, err := independentPrefix(peers)
	if err != nil || size < 2 {
		return 0, err
	}
	blocked, err := p.concurrentTemporalBlocked(peers[:size], run.snapshot)
	if err != nil || blocked {
		return 0, err
	}
	chunk, err := currentPeerStates(peers[:size], run.snapshot)
	if err != nil {
		return 0, err
	}
	if err = p.runConcurrentBatch(ctx, policy, chunk, run, ledger); err != nil {
		return 0, err
	}
	return size, nil
}
