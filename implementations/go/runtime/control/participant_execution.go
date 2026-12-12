package control

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"time"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/address"
	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func checkedExecutionControl(input binding.ParticipantExecutionControlV1) (binding.ParticipantExecutionControlV1, error) {
	var detached binding.ParticipantExecutionControlV1
	validator, err := contractOwner()
	if err != nil {
		return detached, err
	}
	body, err := json.Marshal(input)
	if err != nil || validator.CheckPortable("participant-execution-control-v1", body, snapshotLimits()) != nil {
		return detached, invalidCommand()
	}
	scope, _ := input.ExecutionScopeRef.Value()
	number, _ := input.ExpectedGeneration.Value()
	generation, err := number.Int64()
	action, _ := input.Action.Value()
	if scope == "" || err != nil || action == resetAction && generation == math.MaxInt64 {
		return detached, invalidCommand()
	}
	if err := json.Unmarshal(body, &detached); err != nil {
		return detached, invalidCommand()
	}
	return detached, nil
}

func (p *runtimeOwner) submitParticipantExecution(ctx context.Context, identity Identity, control binding.ParticipantExecutionControlV1, request Request) (binding.OperationReceiptV1, error) {
	const kind = "participant-action"
	if err := p.authorize(ctx, identity, kind); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	component, ok := p.target.components.Participant.(backend.ControlledAutonomousParticipantRuntime)
	action, _ := control.Action.Value()
	capabilities, _ := p.target.manifest.Capabilities.Value()
	declared, _ := capabilities.ParticipantRuntime.Value()
	var supported struct {
		Control bool     `json:"supports_execution_control"`
		Actions []string `json:"supported_execution_control_actions"`
	}
	commitment, err := p.requestCommitment(kind, control, nil)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if !ok || !componentPresent(component) || json.Unmarshal(declared, &supported) != nil || !supported.Control || !slices.Contains(supported.Actions, action) {
		return p.rejectedExecutionControl(ctx, identity, request.IdempotencyKey, commitment)
	}
	// The contract bounds a scope only as non-empty. The runtime also requires
	// a valid address before a declared backend receives the scope.
	if scope, _ := control.ExecutionScopeRef.Value(); !address.Valid(scope) {
		return binding.OperationReceiptV1{}, invalidCommand()
	}
	effect := effectRequest{kind: kind, domain: participantDomain, key: request.IdempotencyKey, base: request.BaseSnapshot, commitment: commitment,
		apply: p.controlExecution(component, control)}
	receipt, _, err := p.submitEffect(ctx, identity, effect)
	return receipt, err
}

func (p *runtimeOwner) controlExecution(component backend.ControlledAutonomousParticipantRuntime, control binding.ParticipantExecutionControlV1) applyEffect {
	return func(ctx context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
		scope, _ := control.ExecutionScopeRef.Value()
		action, _ := control.Action.Value()
		expected, _ := control.ExpectedGeneration.Value()
		services, _ := snapshot.ParticipantExecutionServices.Value()
		prior, found := services[scope]
		generation, _ := prior.Generation.Value()
		if !found || generation != expected {
			return runtimecontract.ApplyResult{Snapshot: snapshot, Diagnostics: []diagnostic.Diagnostic{{
				Code: "runtime.participant-execution-predecessor", Domain: participantDomain, Address: scope,
				Severity: severityError, Message: "The execution scope or generation does not match the retained service.",
			}}}, nil
		}
		priorScope, _ := prior.ExecutionScopeRef.Value()
		if priorScope != scope {
			return runtimecontract.ApplyResult{}, executionEvidenceMismatch()
		}
		return p.executeParticipantControl(ctx, component, control, snapshot, scope, action, binding.ParticipantExecutionServiceStateV1(prior))
	}
}

func (p *runtimeOwner) executeParticipantControl(ctx context.Context, component backend.ControlledAutonomousParticipantRuntime,
	control binding.ParticipantExecutionControlV1, snapshot binding.RuntimeSnapshotV1, scope, action string,
	before binding.ParticipantExecutionServiceStateV1) (runtimecontract.ApplyResult, error) {
	detachedSnapshot, err := isolatedSnapshot(snapshot)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	detached, err := checkedExecutionControl(control)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	timeout, err := executionControlTimeout(control)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	if timeout > 0 && timeout <= p.supervision.Execution {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	proposal, err := component.ControlExecution(ctx, detached, detachedSnapshot)
	if err != nil || ctx.Err() != nil {
		return runtimecontract.ApplyResult{}, executionEvidenceMismatch()
	}
	if !proposal.Success {
		if !sameWire(proposal.Snapshot, snapshot) {
			return runtimecontract.ApplyResult{}, executionEvidenceMismatch()
		}
		return proposal, nil
	}
	return validateExecutionControlResult(ctx, component, snapshot, proposal, scope, action, before)
}

func executionControlTimeout(control binding.ParticipantExecutionControlV1) (time.Duration, error) {
	raw, present := control.TimeoutSeconds.Value()
	if !present || control.TimeoutSeconds.Null() {
		return 0, nil
	}
	var seconds int64
	if json.Unmarshal(raw, &seconds) != nil || seconds <= 0 {
		return 0, invalidCommand()
	}
	if seconds > math.MaxInt64/int64(time.Second) {
		return 0, nil
	}
	return time.Duration(seconds) * time.Second, nil
}

func validateExecutionControlResult(ctx context.Context, component backend.ControlledAutonomousParticipantRuntime, snapshot binding.RuntimeSnapshotV1,
	proposal runtimecontract.ApplyResult, scope, action string, before binding.ParticipantExecutionServiceStateV1) (runtimecontract.ApplyResult, error) {
	if !scopedExecutionChange(snapshot, proposal.Snapshot, scope, proposal.ChangedAddresses) {
		return runtimecontract.ApplyResult{}, executionEvidenceMismatch()
	}
	services, _ := proposal.Snapshot.ParticipantExecutionServices.Value()
	next := binding.ParticipantExecutionServiceStateV1(services[scope])
	if !executionTransitionMatches(action, before, next) {
		return runtimecontract.ApplyResult{}, executionEvidenceMismatch()
	}
	working, err := isolatedSnapshot(proposal.Snapshot)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	readback, err := component.ExecutionState(ctx, scope, working)
	if err != nil || !sameCarrier(next, readback) {
		return runtimecontract.ApplyResult{}, executionEvidenceMismatch()
	}
	return proposal, nil
}

func executionTransitionMatches(action string, before, next binding.ParticipantExecutionServiceStateV1) bool {
	wantLifecycle, wantReadiness, wantAccept := stateRunning, stateReady, true
	switch action {
	case "pause":
		wantLifecycle, wantReadiness, wantAccept = statePaused, stateNotReady, false
	case "drain":
		wantLifecycle, wantReadiness, wantAccept = stateQuiescent, stateNotReady, false
	case "teardown":
		wantLifecycle, wantReadiness, wantAccept = "terminated", stateNotReady, false
	}
	priorScope, _ := before.ExecutionScopeRef.Value()
	scope, _ := next.ExecutionScopeRef.Value()
	priorBinding, _ := before.BindingDigest.Value()
	bound, _ := next.BindingDigest.Value()
	oldPolicy, _ := before.PolicyDigest.Value()
	policy, _ := next.PolicyDigest.Value()
	prior, _ := before.Generation.Value()
	expected, err := prior.Int64()
	if err != nil || expected == math.MaxInt64 && action == resetAction {
		return false
	}
	if action == resetAction {
		expected++
	}
	observed, _ := next.ObservedLifecycle.Value()
	desired, _ := next.DesiredLifecycle.Value()
	ready, _ := next.Readiness.Value()
	accepts, _ := next.AcceptingNewWork.Value()
	current, _ := next.Generation.Value()
	actualGeneration, err := current.Int64()
	observedGeneration, _ := next.ObservedGeneration.Value()
	oldTransition, _ := before.LastTransitionRef.Value()
	transition, _ := next.LastTransitionRef.Value()
	oldEvidence, _ := before.EvidenceRefs.Value()
	evidence, _ := next.EvidenceRefs.Value()
	if scope != priorScope || bound != priorBinding || policy != oldPolicy || observed != wantLifecycle || desired != wantLifecycle ||
		ready != wantReadiness || accepts != wantAccept || current != observedGeneration || err != nil || actualGeneration != expected ||
		transition == oldTransition || !validReference(transition) || !slices.ContainsFunc(evidence, func(ref string) bool { return !slices.Contains(oldEvidence, ref) }) {
		return false
	}
	if action == "drain" {
		reserved, _ := next.Reserved.Value()
		inFlight, _ := next.InFlight.Value()
		draining, _ := next.Draining.Value()
		quiescent, _ := next.Quiescent.Value()
		return reserved == "0" && inFlight == "0" && !draining && quiescent
	}
	released, _ := next.ResourcesReleased.Value()
	return action != "teardown" || released
}

func scopedExecutionChange(before, after binding.RuntimeSnapshotV1, scope string, changed []string) bool {
	prior, _ := before.ParticipantExecutionServices.Value()
	next, _ := after.ParticipantExecutionServices.Value()
	if _, exists := next[scope]; !exists || sameWire(prior[scope], next[scope]) {
		return false
	}
	left, right := before, after
	left.ParticipantExecutionServices, right.ParticipantExecutionServices = binding.RuntimeSnapshotV1{}.ParticipantExecutionServices, binding.RuntimeSnapshotV1{}.ParticipantExecutionServices
	if !slices.Contains(changed, scope) || !sameExecutionRows(prior, next, func(key string) bool { return key == scope }) {
		return false
	}
	schedulers, _ := before.ParticipantAutonomousExecutionStates.Value()
	updated, _ := after.ParticipantAutonomousExecutionStates.Value()
	owns := func(key string) bool {
		policy, _ := schedulers[key].PolicyAddress.Value()
		after, _ := updated[key].PolicyAddress.Value()
		return policy == scope && after == scope
	}
	if slices.ContainsFunc(changed, func(key string) bool { return key != scope && !owns(key) }) || !sameExecutionRows(schedulers, updated, owns) {
		return false
	}
	left.ParticipantAutonomousExecutionStates, right.ParticipantAutonomousExecutionStates = binding.RuntimeSnapshotV1{}.ParticipantAutonomousExecutionStates, binding.RuntimeSnapshotV1{}.ParticipantAutonomousExecutionStates
	return sameWire(left, right)
}

func sameExecutionRows[T any](before, after map[string]T, mayChange func(string) bool) bool {
	if len(before) != len(after) {
		return false
	}
	for key, value := range before {
		next, present := after[key]
		if !present || !mayChange(key) && !sameWire(value, next) {
			return false
		}
	}
	return true
}

func executionEvidenceMismatch() error {
	return fault.New(fault.EvidenceIntegrity, "runtime-participant-execution-evidence-invalid", nil)
}

// rejectedExecutionControl refuses a control action that the selected backend
// does not declare. The receipt is not stored. The refusal is audited.
func (p *runtimeOwner) rejectedExecutionControl(ctx context.Context, identity Identity, key string, commitment requestCommitment) (binding.OperationReceiptV1, error) {
	claim, err := p.bindClaim(identity, participantActionKind, key, commitment)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	claim.domain = participantDomain
	candidate, err := p.newClaim(claim, stateAccepted)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	receipt := candidate.Receipt()
	finding := portableDiagnostic{"runtime.control-plane.rejected", runtimeDomain, "/runtime.control-plane.participant",
		"Selected backend does not declare this participant execution-control operation.", severityError}
	if err = setField(&receipt.Accepted, false); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if err = setField(&receipt.Diagnostics, []portableDiagnostic{finding}); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	operation, _ := receipt.OperationId.Value()
	event := provider.AuditEvent{Timestamp: referenceTimestamp(clock.Read(p.clock)), Action: participantActionKind + "_admission",
		Identity: identity.ActorRef(), Target: p.targetRef(), OperationID: operation, Reason: "operation-admission-denied",
		Details: map[string]any{"diagnostic_codes": []string{finding.Code}}}
	if _, err = storeCall(ctx, p, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, p.store.AppendAudit(ctx, event)
	}); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	return receipt, nil
}
