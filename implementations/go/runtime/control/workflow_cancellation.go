package control

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func (p *runtimeOwner) enterWorkflowBoundary(ctx context.Context) error {
	select {
	case p.workflowBoundary <- struct{}{}:
		if err := ctx.Err(); err != nil {
			p.leaveWorkflowBoundary()
			return err
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *runtimeOwner) leaveWorkflowBoundary() { <-p.workflowBoundary }

func (p *runtimeOwner) cancelWorkflow(ctx context.Context, identity Identity, command workflowCancellationCommand, request Request) (binding.OperationReceiptV1, error) {
	const kind = "workflow-cancellation"
	if err := p.authorize(ctx, identity, kind); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	var invocation *string
	if command.invocation != "" {
		invocation = &command.invocation
	}
	commitment, err := p.requestCommitment(kind, map[string]any{keyWorkflowAddress: command.address, keyRunID: invocation, keyReason: command.reason}, request.BaseSnapshot)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	claim, err := p.bindClaim(identity, kind, request.IdempotencyKey, commitment)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	claim.domain = orchestrationDomain
	candidate, err := p.newClaim(claim, stateRunning)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if existing, replayErr := p.providerReplay(ctx, candidate, commitment.exact); replayErr != nil || existing != nil {
		if replayErr != nil {
			return binding.OperationReceiptV1{}, replayErr
		}
		return existing.Receipt(), nil
	}
	if boundaryErr := p.enterWorkflowBoundary(ctx); boundaryErr != nil {
		return binding.OperationReceiptV1{}, boundaryErr
	}
	defer p.leaveWorkflowBoundary()
	return p.commitWorkflowCancellation(ctx, command, request.BaseSnapshot, candidate, commitment)
}

func (p *runtimeOwner) commitWorkflowCancellation(ctx context.Context, command workflowCancellationCommand,
	base *binding.RuntimeSnapshotV1, candidate provider.OperationRecord, commitment requestCommitment) (binding.OperationReceiptV1, error) {
	return p.commitWorkflowMutation(ctx, candidate, commitment, func(snapshot binding.RuntimeSnapshotV1) (settlement, provider.NewClaimBlock, error) {
		return p.workflowCancellationAdmission(snapshot, command, base)
	})
}

func (p *runtimeOwner) commitWorkflowMutation(ctx context.Context, candidate provider.OperationRecord, commitment requestCommitment, admit func(binding.RuntimeSnapshotV1) (settlement, provider.NewClaimBlock, error)) (binding.OperationReceiptV1, error) {
	p.directory.gate.Lock()
	defer p.directory.gate.Unlock()
	p.mutation.Lock()
	defer p.mutation.Unlock()
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	outcome, block, admissionErr := admit(baseline.Snapshot)
	options := provider.ClaimOptions{NewClaimBlocked: block}
	retained, err := storeCall(ctx, p, func(ctx context.Context) (provider.OperationRecord, error) {
		return p.store.ClaimRecord(ctx, candidate, options)
	})
	if err != nil {
		if admissionErr != nil && errors.Is(err, provider.ErrAdmissionStopped) {
			if errors.Is(admissionErr, errCancellationMissing) {
				return p.refuseWorkflowCancellation(ctx, candidate)
			}
			return binding.OperationReceiptV1{}, admissionErr
		}
		return binding.OperationReceiptV1{}, err
	}
	replay, err := p.validateEffectClaim(candidate, retained, options, effectRequest{key: candidate.ClaimIdentity().IdempotencyKey, commitment: commitment})
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if replay {
		return retained.Receipt(), nil
	}
	if _, err := p.commit(ctx, baseline, retained, outcome); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if commitment.exact != "" {
		id, _ := retained.Receipt().OperationId.Value()
		p.retryProof[id] = commitment.exact
	}
	return retained.Receipt(), nil
}

func (p *runtimeOwner) workflowCancellationAdmission(snapshot binding.RuntimeSnapshotV1, command workflowCancellationCommand,
	base *binding.RuntimeSnapshotV1) (settlement, provider.NewClaimBlock, error) {
	if base != nil && !sameWire(snapshot, *base) {
		return settlement{}, provider.BlockStaleBaseSnapshot, nil
	}
	outcome, err := p.workflowCancellationResult(snapshot, command)
	if err != nil {
		return settlement{}, provider.BlockCurrentState, err
	}
	if outcome.applied != nil && (p.inFlight && !p.workflowActive[command.address] || !p.directory.permits(p)) {
		return settlement{}, provider.BlockCurrentState, nil
	}
	return outcome, provider.ClaimAllowed, nil
}

func (p *runtimeOwner) workflowCancellationResult(snapshot binding.RuntimeSnapshotV1, command workflowCancellationCommand) (settlement, error) {
	results, _ := snapshot.OrchestrationResults.Value()
	value, exists := results[command.address]
	invocation, _ := value.RunId.Value()
	if !exists {
		return settlement{}, errCancellationMissing
	}
	if !validReference(invocation) || command.invocation != "" && command.invocation != invocation {
		return settlement{}, workflowUnavailable()
	}
	status, _ := value.WorkflowStatus.Value()
	switch status {
	case stateSucceeded, stateFailed, stateCancelled, workflowTimedOut:
		return settlement{state: stateSucceeded}, nil
	case stateRunning, statePending:
	default:
		return settlement{}, workflowUnavailable()
	}
	entries, _ := snapshot.Entries.Value()
	workflow, err := transportObject(entries[command.address])
	if err != nil {
		return settlement{}, workflowUnavailable()
	}
	payload, _ := workflow[keyPayload].(map[string]any)
	contract, _ := payload["execution_contract"].(map[string]any)
	if workflow["resource_type"] != workflowKind || contract == nil ||
		contract["compensation_mode"] == workflowAutomaticCompensation && !p.workflowActive[command.address] {
		return settlement{}, workflowUnavailable()
	}
	stamp := referenceTimestamp(clock.Read(p.clock))
	next, err := cancelledWorkflowSnapshot(snapshot, command.address, invocation, command.reason, stamp)
	if err != nil {
		return settlement{}, err
	}
	if err := p.checkWorkflowSnapshot(next); err != nil {
		return settlement{}, err
	}
	return settlement{state: stateSucceeded, applied: &runtimecontract.ApplyResult{Success: true, Snapshot: next, ChangedAddresses: []string{command.address}}}, nil
}

func (p *runtimeOwner) checkWorkflowSnapshot(snapshot binding.RuntimeSnapshotV1) error {
	raw, err := p.checkedSnapshot(snapshot)
	if err != nil {
		return err
	}
	return runtimecontract.CheckSnapshotResults(raw)
}

func cancelledWorkflowSnapshot(snapshot binding.RuntimeSnapshotV1, address, invocation, reason, stamp string) (binding.RuntimeSnapshotV1, error) {
	results, _ := snapshot.OrchestrationResults.Value()
	result := results[address]
	id, _ := result.RunId.Value()
	status, _ := result.WorkflowStatus.Value()
	if id != invocation || status != stateRunning && status != statePending {
		return binding.RuntimeSnapshotV1{}, workflowUnavailable()
	}
	state, err := transportObject(result)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, err
	}
	state["workflow_status"], state["updated_at"], state["terminal_reason"] = stateCancelled, stamp, reason
	state["compensation_status"] = workflowNoCompensation
	if workflowTerminalNeedsCompensation(snapshot, address, state, stateCancelled) {
		state["compensation_status"], state["compensation_updated_at"] = statePending, stamp
	}
	event := map[string]any{keyEventType: "workflow_cancelled", keyTimestamp: stamp, "details": map[string]string{keyReason: reason},
		keyInvocationID: invocation}
	return renderWorkflow(snapshot, address, state, []any{event})
}

func cancelledWorkflowNeedsCompensation(snapshot binding.RuntimeSnapshotV1, address string, state map[string]any) bool {
	return workflowTerminalNeedsCompensation(snapshot, address, state, stateCancelled)
}

func workflowTerminalNeedsCompensation(snapshot binding.RuntimeSnapshotV1, address string, state map[string]any, trigger string) bool {
	var entry struct {
		Payload struct {
			Execution struct {
				workflowCompensationPolicy

				Targets map[string]string `json:"compensation_targets"`
			} `json:"execution_contract"`
		} `json:"payload"`
	}
	entries, _ := snapshot.Entries.Value()
	if json.Unmarshal(entries[address], &entry) != nil {
		return false
	}
	policy := entry.Payload.Execution
	if policy.Mode != workflowAutomaticCompensation || !slices.Contains(policy.Triggers, trigger) {
		return false
	}
	steps, _ := state["steps"].(map[string]any)
	for step, target := range policy.Targets {
		completed, _ := steps[step].(map[string]any)
		if target != "" && completed["lifecycle"] == workflowCompleted && completed["outcome"] == stateSucceeded {
			return true
		}
	}
	return false
}

var errCancellationMissing = fault.New(fault.NotFound, "runtime-workflow-not-found", nil)

func (p *runtimeOwner) refuseWorkflowCancellation(ctx context.Context, candidate provider.OperationRecord) (binding.OperationReceiptV1, error) {
	receipt := candidate.Receipt()
	finding := portableDiagnostic{"runtime.control-plane.rejected", runtimeDomain, "/runtime.control-plane.orchestration", "The runtime refused the workflow cancellation.", severityError}
	if err := setField(&receipt.Accepted, false); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if err := setField(&receipt.Diagnostics, []portableDiagnostic{finding}); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	scope := candidate.AdmissionContext()
	id, _ := receipt.OperationId.Value()
	event := provider.AuditEvent{Timestamp: referenceTimestamp(clock.Read(p.clock)), Action: scope.OperationKind + "_admission", Identity: scope.ActorID, Target: scope.TargetScope, OperationID: id, Reason: admissionDeniedReason, Details: map[string]any{diagnosticCodesKey: []string{finding.Code}}}
	_, err := storeCall(ctx, p, func(ctx context.Context) (struct{}, error) { return struct{}{}, p.store.AppendAudit(ctx, event) })
	return receipt, err
}
