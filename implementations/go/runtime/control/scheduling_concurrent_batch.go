package control

import (
	"context"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
)

// concurrentBatch carries one dispatched batch through settlement.
type concurrentBatch struct {
	policy   scheduledPolicy
	peers    []concurrentPeer
	before   binding.RuntimeSnapshotV1
	reserved binding.RuntimeSnapshotV1
	states   []string
}

// reserveConcurrentPeers reserves the batch and detaches the reserved
// snapshot for the backend. A refusal restores the snapshot and fails the pass.
func reserveConcurrentPeers(policy scheduledPolicy, peers []concurrentPeer, run *schedulingRun) (*concurrentBatch, binding.RuntimeSnapshotV1, bool) {
	batch := &concurrentBatch{policy: policy, peers: peers, before: run.snapshot, states: make([]string, len(peers))}
	var err error
	if batch.reserved, err = reserveConcurrentBatch(run.snapshot, peers); err != nil {
		run.snapshot = batch.before
		run.fail(schedulingDiagnostic(concurrentReservationFailed, policy.Address))
		return nil, binding.RuntimeSnapshotV1{}, false
	}
	detached, err := isolatedSnapshot(batch.reserved)
	if err != nil {
		run.snapshot = batch.before
		run.fail(schedulingDiagnostic(concurrentIsolationFailed, policy.Address))
		return nil, binding.RuntimeSnapshotV1{}, false
	}
	return batch, detached, true
}

// settleConcurrentResults commits a complete result set. A failed call or a
// wrong result count settles the batch as indeterminate.
func (p *runtimeOwner) settleConcurrentResults(ctx context.Context, batch *concurrentBatch, results []runtimecontract.ParticipantActionApplyResult, callErr error, run *schedulingRun, ledger schedulingLedger) error {
	switch {
	case callErr != nil:
		return settleIndeterminateBatch(batch, run, concurrentBatchFailed)
	case len(results) != len(batch.peers):
		return settleIndeterminateBatch(batch, run, concurrentCountInvalid)
	default:
		return p.commitConcurrentBatch(ctx, batch, results, run, ledger)
	}
}

// runConcurrentBatch reserves, claims, dispatches and settles one batch.
// Work that fails before the native call restores the state before the batch.
func (p *runtimeOwner) runConcurrentBatch(ctx context.Context, policy scheduledPolicy, peers []concurrentPeer, run *schedulingRun, ledger schedulingLedger) error {
	component, ok := p.target.components.Participant.(backend.ControlledAutonomousParticipantRuntime)
	if !ok || !componentPresent(component) {
		run.fail(schedulingDiagnostic(concurrencyUnsupported, policy.Address))
		return nil
	}
	batch, detached, reserved := reserveConcurrentPeers(policy, peers, run)
	if !reserved {
		return nil
	}
	requests := make([]runtimecontract.ParticipantActionRequest, len(peers))
	for i, peer := range peers {
		requests[i] = peer.dispatch.request
	}
	ports, opened, err := p.openConcurrentToolSessions(ctx, batch, run)
	if err != nil || !opened {
		return err
	}
	if err = ledger.claimBatch(ctx, requests, batch.reserved); err != nil {
		closeToolPorts(ctx, ports)
		run.snapshot = batch.before
		return err
	}
	// The ledger retains the reserved state; settlement works on a copy.
	if run.snapshot, err = isolatedSnapshot(batch.reserved); err != nil {
		closeToolPorts(ctx, ports)
		return err
	}
	for i, port := range ports {
		if port != nil {
			port.activate(toolParent(ledger, i))
		}
	}
	results, callErr := boundedCall(ctx, p, execution.Effect, p.supervision.Execution, func(ctx context.Context) ([]runtimecontract.ParticipantActionApplyResult, error) {
		return component.AdmitActionsConcurrently(ctx, requests, detached, len(requests))
	})
	// Every port closes before any outer result is validated.
	closeToolPorts(ctx, ports)
	if err = p.settleConcurrentResults(ctx, batch, results, callErr, run, ledger); err != nil {
		return err
	}
	settled := run.result()
	if err = ledger.settleBatch(context.WithoutCancel(ctx), settled, batch.states); err != nil {
		return err
	}
	// A cancelled batch is settled first; the cancellation then propagates.
	if callErr != nil && ctx.Err() != nil {
		run.cancel(callErr)
	}
	return nil
}

// reserveConcurrentBatch reserves one execution slot for each peer. The
// service must admit the complete batch.
func reserveConcurrentBatch(snapshot binding.RuntimeSnapshotV1, peers []concurrentPeer) (binding.RuntimeSnapshotV1, error) {
	reserved := snapshot
	for _, peer := range peers {
		var err error
		if reserved, err = reserveSchedulingExecution(reserved, peer.dispatch.input); err != nil {
			return snapshot, err
		}
	}
	return reserved, nil
}

// commitConcurrentBatch admits each result in batch order at the
// serialized commit boundary and then releases the batch's service slots.
func (p *runtimeOwner) commitConcurrentBatch(ctx context.Context, batch *concurrentBatch, results []runtimecontract.ParticipantActionApplyResult, run *schedulingRun, ledger schedulingLedger) error {
	authoritative, err := ledger.authoritative(ctx)
	if err != nil {
		return err
	}
	stop := false
	for i, peer := range batch.peers {
		halted, err := p.commitConcurrentPeer(batch, i, peer, results[i], authoritative, run)
		if err != nil {
			return err
		}
		stop = halted || stop
	}
	settled := settleConcurrentService(batch, run)
	valid := !stop && !run.failed || p.concurrentStateValid(batch.policy, run)
	if stop && settled && valid {
		run.failed = true
	}
	return nil
}

// commitConcurrentPeer settles one result. It reports whether the result
// stops the pass.
func (p *runtimeOwner) commitConcurrentPeer(batch *concurrentBatch, index int, peer concurrentPeer, result runtimecontract.ParticipantActionApplyResult, authoritative binding.RuntimeSnapshotV1, run *schedulingRun) (bool, error) {
	dispatch := peer.dispatch
	if staleSchedulingCompletion(dispatch, authoritative) {
		return true, failConcurrentPeer(batch, index, peer, run, schedulingDiagnostic("runtime.participant-execution-stale-completion", peer.due.participant))
	}
	cursor, err := dueCursorOf(peer.state)
	if err != nil {
		return false, err
	}
	assessed, invalid := p.admitConcurrentResult(dispatch, result, batch.reserved, cursor.Episode)
	if invalid {
		return true, failConcurrentPeer(batch, index, peer, run, schedulingDiagnostic("runtime.participant-autonomous-action-protocol-invalid", peer.due.participant))
	}
	merged, err := mergeSchedulingSnapshot(batch.reserved, run.snapshot, assessed.Snapshot)
	if err != nil {
		return true, failConcurrentPeer(batch, index, peer, run, schedulingDiagnostic(concurrentCommitConflict, peer.due.key))
	}
	run.snapshot = merged
	status, _ := assessed.ActionResult.Document().(map[string]any)[keyStatus].(string)
	succeeded := assessed.Success && status == stateSucceeded
	next, err := nextScheduledState(peer.due, peer.state, dispatch.instance, succeeded, false)
	if err != nil {
		return false, err
	}
	if err = persistSchedulingState(&run.snapshot, peer.due.key, next); err != nil {
		return false, err
	}
	run.diagnostics = append(run.diagnostics, assessed.Diagnostics...)
	run.changed = append(run.changed, assessed.ChangedAddresses...)
	run.changed = append(run.changed, peer.due.key)
	batch.states[index] = stateFailed
	if assessed.Success && next[keyLifecycleState] != stateFailed {
		batch.states[index] = stateSucceeded
	}
	return !succeeded && peer.due.policy.Failure == failureStop, nil
}

// admitConcurrentResult detaches one result and checks it against the
// bound request and the reserved batch predecessor.
func (p *runtimeOwner) admitConcurrentResult(dispatch scheduledDispatch, result runtimecontract.ParticipantActionApplyResult, reserved binding.RuntimeSnapshotV1, episode string) (runtimecontract.ParticipantActionApplyResult, bool) {
	detached, err := isolatedSnapshot(result.Snapshot)
	if err != nil {
		return result, true
	}
	result.Snapshot = detached
	assessed, err := p.assessDispatchedTemporal(dispatch.input, result, reserved)
	if err != nil || p.checkScheduledOutcome(reserved, assessed, dispatch.input, episode) != nil {
		return result, true
	}
	return assessed, false
}

// failConcurrentPeer settles one dispatched occurrence as a protocol
// failure without its native state.
func failConcurrentPeer(batch *concurrentBatch, index int, peer concurrentPeer, run *schedulingRun, findings ...diagnostic.Diagnostic) error {
	run.diagnostics = append(run.diagnostics, findings...)
	next, err := nextScheduledState(peer.due, peer.state, peer.dispatch.instance, false, true)
	if err != nil {
		return err
	}
	if err = persistSchedulingState(&run.snapshot, peer.due.key, next); err != nil {
		return err
	}
	run.changed = append(run.changed, peer.due.key)
	if batch.states[index] == "" {
		batch.states[index] = stateFailed
	}
	return nil
}

// settleIndeterminateBatch fences every dispatched occurrence after an
// outcome that cannot be paired: each claim stays indeterminate.
func settleIndeterminateBatch(batch *concurrentBatch, run *schedulingRun, code string) error {
	run.diagnostics = append(run.diagnostics, schedulingDiagnostic(code, batch.policy.Address))
	for i, peer := range batch.peers {
		batch.states[i] = stateIndeterminate
		if err := failConcurrentPeer(batch, i, peer, run); err != nil {
			return err
		}
	}
	settleConcurrentService(batch, run)
	run.failed = true
	return nil
}

// settleConcurrentService releases the batch's service slots. The result
// must equal the service state before the batch; otherwise that state is
// restored and the pass fails.
func settleConcurrentService(batch *concurrentBatch, run *schedulingRun) bool {
	scope := batch.policy.Address
	prior, _ := batch.before.ParticipantExecutionServices.Value()
	services := ensuredRows(&run.snapshot.ParticipantExecutionServices)
	service, found := services[scope]
	if !found {
		return true
	}
	flight, e1 := resourceFieldNumber(service.InFlight)
	reserved, e2 := resourceFieldNumber(service.Reserved)
	count := int64(len(batch.peers))
	ok := e1 == nil && e2 == nil && count <= flight
	if ok {
		ok = setField(&service.InFlight, flight-count) == nil && setField(&service.Quiescent, reserved == 0 && flight == count) == nil
	}
	previous, existed := prior[scope]
	if ok && existed && sameWire(service, previous) {
		services[scope] = service
		return setField(&run.snapshot.ParticipantExecutionServices, services) == nil
	}
	if existed {
		services[scope] = previous
	} else {
		delete(services, scope)
	}
	_ = setField(&run.snapshot.ParticipantExecutionServices, services)
	run.fail(schedulingDiagnostic(concurrentServiceFailed, scope))
	return false
}
