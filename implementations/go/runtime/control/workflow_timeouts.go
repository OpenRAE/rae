package control

import (
	"context"
	"encoding/json"
	"math/big"
	"slices"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// ReconcileWorkflowTimeouts records the workflow deadlines proved by the
// runtime's wall clock. It neither resubmits work nor invents completion.
func ReconcileWorkflowTimeouts(ctx context.Context, plane ControlPlane, identity Identity, idempotencyKey string) (binding.OperationReceiptV1, error) {
	return valueFree(reconcileWorkflowTimeouts(ctx, plane, identity, idempotencyKey))
}

func reconcileWorkflowTimeouts(ctx context.Context, plane ControlPlane, identity Identity, key string) (binding.OperationReceiptV1, error) {
	p, err := admittedOwner(plane)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	const kind = "workflow-timeout-reconciliation"
	if err = p.authorize(ctx, identity, kind); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	commitment, err := p.requestCommitment(kind, map[string]any{"now": "runtime-clock"}, nil)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	claim, err := p.bindClaim(identity, kind, key, commitment)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	claim.domain = orchestrationDomain
	candidate, err := p.newClaim(claim, stateRunning)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if prior, replayErr := p.providerReplay(ctx, candidate, commitment.exact); replayErr != nil || prior != nil {
		if replayErr != nil {
			return binding.OperationReceiptV1{}, replayErr
		}
		return prior.Receipt(), nil
	}
	if err = p.enterWorkflowBoundary(ctx); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	defer p.leaveWorkflowBoundary()
	return p.commitWorkflowMutation(ctx, candidate, commitment, p.timeoutMutation)
}

func (p *runtimeOwner) timeoutMutation(snapshot binding.RuntimeSnapshotV1) (settlement, provider.NewClaimBlock, error) {
	next, changed, err := timeoutWorkflowSnapshot(snapshot, clock.Read(p.clock))
	if err != nil {
		return settlement{}, provider.BlockCurrentState, err
	}
	if len(changed) == 0 {
		return settlement{state: stateSucceeded}, provider.ClaimAllowed, nil
	}
	if !p.timeoutCutAllowed(changed) {
		return settlement{}, provider.BlockCurrentState, nil
	}
	if err = p.checkWorkflowSnapshot(next); err != nil {
		return settlement{}, provider.BlockCurrentState, err
	}
	return settlement{state: stateSucceeded, applied: &runtimecontract.ApplyResult{Success: true, Snapshot: next, ChangedAddresses: changed}}, provider.ClaimAllowed, nil
}

func (p *runtimeOwner) timeoutCutAllowed(changed []string) bool {
	if !p.directory.permits(p) {
		return false
	}
	for _, address := range changed {
		if p.inFlight && !p.workflowActive[address] {
			return false
		}
	}
	return true
}

func timeoutWorkflowSnapshot(snapshot binding.RuntimeSnapshotV1, current time.Time) (binding.RuntimeSnapshotV1, []string, error) {
	entries, _ := snapshot.Entries.Value()
	addresses := make([]string, 0, len(entries))
	for address := range entries {
		addresses = append(addresses, address)
	}
	slices.Sort(addresses)
	next := snapshot
	changed := []string{}
	for _, address := range addresses {
		state, timeout, err := expiredWorkflow(snapshot, address, entries[address], current)
		if err != nil {
			return snapshot, nil, err
		}
		if state == nil {
			continue
		}
		event := timeoutWorkflowEvent(snapshot, address, state, timeout, referenceTimestamp(current))
		next, err = renderWorkflow(next, address, state, []any{event})
		if err != nil {
			return snapshot, nil, err
		}
		changed = append(changed, address)
	}
	return next, changed, nil
}

// A nil state is an entry whose workflow deadline has not expired.
func expiredWorkflow(snapshot binding.RuntimeSnapshotV1, address string, raw any, current time.Time) (map[string]any, *big.Int, error) {
	entry, err := transportObject(raw)
	if err != nil {
		return nil, nil, err
	}
	if entry["domain"] != orchestrationDomain || entry["resource_type"] != workflowKind {
		return nil, nil, nil
	}
	timeout, err := workflowTimeout(entry)
	if err != nil {
		return nil, nil, err
	}
	results, _ := snapshot.OrchestrationResults.Value()
	result, exists := results[address]
	if !exists {
		return nil, nil, nil
	}
	state, err := transportObject(result)
	if err != nil {
		return nil, nil, err
	}
	if state["workflow_status"] != stateRunning || timeout == nil {
		return nil, nil, nil
	}
	elapsed, err := workflowElapsedSeconds(state, current)
	if err != nil {
		return nil, nil, err
	}
	if timeout.Cmp(big.NewInt(elapsed)) > 0 {
		return nil, nil, nil
	}
	return state, timeout, nil
}

func timeoutWorkflowEvent(snapshot binding.RuntimeSnapshotV1, address string, state map[string]any, timeout *big.Int, stamp string) map[string]any {
	state["workflow_status"], state["updated_at"], state["terminal_reason"] = workflowTimedOut, stamp, "workflow timed out"
	state["compensation_status"] = workflowNoCompensation
	state["compensation_started_at"], state["compensation_updated_at"], state["compensation_failures"] = nil, nil, []any{}
	if workflowTerminalNeedsCompensation(snapshot, address, state, workflowTimedOut) {
		state["compensation_status"], state["compensation_updated_at"] = statePending, stamp
	}
	histories, _ := snapshot.OrchestrationHistory.Value()
	var invocation any
	for _, event := range histories[address] {
		var id string
		raw, _ := event.InvocationId.Value()
		if json.Unmarshal(raw, &id) == nil && id == state[keyRunID] {
			invocation = id
			break
		}
	}
	return map[string]any{keyEventType: "workflow_timed_out", keyTimestamp: stamp, keyInvocationID: invocation, "details": map[string]any{"timeout_seconds": json.Number(timeout.String())}}
}

//nolint:nilnil // A workflow without a configured deadline has no timeout.
func workflowTimeout(entry map[string]any) (*big.Int, error) {
	payload, ok := entry[keyPayload].(map[string]any)
	if !ok {
		return nil, workflowUnavailable()
	}
	raw := payload["execution_contract"]
	if raw == nil {
		return nil, nil
	}
	contract, ok := raw.(map[string]any)
	if !ok {
		return nil, workflowUnavailable()
	}
	raw = contract["timeout_seconds"]
	if raw == nil {
		return nil, nil
	}
	number, ok := raw.(json.Number)
	if !ok {
		return nil, workflowUnavailable()
	}
	seconds, ok := new(big.Int).SetString(number.String(), 10)
	if !ok || seconds.Sign() <= 0 {
		return nil, workflowUnavailable()
	}
	return seconds, nil
}

func workflowElapsedSeconds(state map[string]any, current time.Time) (int64, error) {
	startValue, _ := state["started_at"].(string)
	updateValue, _ := state["updated_at"].(string)
	started, startErr := time.Parse(time.RFC3339Nano, startValue)
	updated, updateErr := time.Parse(time.RFC3339Nano, updateValue)
	if startErr != nil || updateErr != nil || updated.Before(started) || current.Before(updated) || current.Before(started) {
		return 0, workflowUnavailable()
	}
	seconds := current.Unix() - started.Unix()
	if current.Nanosecond() < started.Nanosecond() {
		seconds--
	}
	return seconds, nil
}
