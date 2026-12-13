package control

import (
	"context"
	"errors"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
)

// scheduledDispatch carries one bound action through dispatch and settlement.
type scheduledDispatch struct {
	due        dueContext
	request    runtimecontract.ParticipantActionRequest
	input      runtimecontract.ParticipantActionInput
	instance   string
	generation int64
	reserved   binding.RuntimeSnapshotV1
	sharedTime bool
}

// runScheduledAction binds, reserves, claims, dispatches and settles one due
// action. It returns the participant state that the next attempt reads.
func (p *runtimeOwner) runScheduledAction(ctx context.Context, due dueContext, state map[string]any, run *schedulingRun, ledger schedulingLedger) (map[string]any, error) {
	dispatch, bound, err := p.bindScheduledAction(ctx, due, state, run)
	if err != nil || !bound {
		return state, err
	}
	cursor, err := dueCursorOf(state)
	if err != nil {
		return state, err
	}
	rejected, err := p.temporalPreDispatch(dispatch, cursor.Episode, run.snapshot, referenceTimestamp(clock.Read(p.clock)))
	if err != nil || rejected != nil {
		if err != nil {
			return state, err
		}
		return p.settleRejectedAction(dispatch, state, *rejected, cursor.Episode, run)
	}
	port, opened, err := p.openToolSession(ctx, dispatch, cursor.Episode, run)
	if err != nil || !opened {
		return state, err
	}
	reserved, err := p.reserveScheduledAction(&dispatch, run)
	if err == nil && reserved {
		err = ledger.claim(ctx, dispatch.request, dispatch.reserved)
	}
	if err != nil || !reserved {
		if port != nil {
			port.close(context.WithoutCancel(ctx))
		}
		return state, err
	}
	return p.dispatchScheduledAction(ctx, dispatch, state, port, run, ledger)
}

// dispatchScheduledAction makes the native call of one claimed action. A
// hosting port is open only during the call.
func (p *runtimeOwner) dispatchScheduledAction(ctx context.Context, dispatch scheduledDispatch, state map[string]any, port *toolPort, run *schedulingRun, ledger schedulingLedger) (map[string]any, error) {
	component, _ := p.target.components.Participant.(backend.AutonomousParticipantRuntime)
	detached, err := isolatedSnapshot(dispatch.reserved)
	if err != nil {
		return state, err
	}
	if port != nil {
		port.activate(toolParent(ledger, 0))
	}
	proposed, callErr := boundedCall(ctx, p, execution.Effect, p.supervision.Execution, func(ctx context.Context) (runtimecontract.ParticipantActionApplyResult, error) {
		return component.AdmitAutonomousAction(ctx, dispatch.request, detached)
	})
	if port != nil {
		port.close(context.WithoutCancel(ctx))
	}
	if callErr == nil {
		return p.settleScheduledAction(ctx, dispatch, state, &proposed, run, ledger)
	}
	cancelled := ctx.Err() != nil
	if port == nil {
		// The native effect is unknown: keep the reservation as its fence.
		if err = ledger.settle(context.WithoutCancel(ctx), nil); err != nil {
			return state, err
		}
		if !cancelled {
			return state, callErr
		}
		run.cancel(callErr)
		return state, nil //nolint:nilerr // The pass records the cancellation after it settles the unknown effect.
	}
	// With a port, a failed call is indeterminate work with an invalid result.
	run.diagnostics = append(run.diagnostics, schedulingDiagnostic("runtime.participant-invocation-indeterminate", dispatch.due.participant))
	next, err := p.settleScheduledAction(context.WithoutCancel(ctx), dispatch, state, nil, run, ledger)
	if err == nil && cancelled {
		run.cancel(callErr)
	}
	return next, err
}

// bindScheduledAction asks the backend to bind the action and then rebinds
// every runtime-owned member. A refused binding fails the pass.
func (p *runtimeOwner) bindScheduledAction(ctx context.Context, due dueContext, state map[string]any, run *schedulingRun) (scheduledDispatch, bool, error) {
	dispatch, err := p.bindScheduledRequest(ctx, due, state, run.snapshot)
	if refused, ok := errors.AsType[*bindingRefusalError](err); ok {
		return scheduledDispatch{}, false, refuseScheduledBinding(refused.cause, due, run)
	}
	return dispatch, err == nil, err
}

// bindingRefusalError marks a backend binding or rebinding refusal.
type bindingRefusalError struct{ cause error }

func (r *bindingRefusalError) Error() string { return r.cause.Error() }

func (r *bindingRefusalError) Unwrap() error { return r.cause }

// bindScheduledRequest binds one due action against snapshot. Backend and
// rebinding refusals return a *bindingRefusalError.
func (p *runtimeOwner) bindScheduledRequest(ctx context.Context, due dueContext, state map[string]any, snapshot binding.RuntimeSnapshotV1) (scheduledDispatch, error) {
	instance, err := scheduledInstance(due, state)
	if err != nil {
		return scheduledDispatch{}, err
	}
	action, err := scheduledAction(due, state)
	if err != nil {
		return scheduledDispatch{}, err
	}
	segment, _, err := schedulingCoordinate(snapshot, due.policy.Clock)
	if err != nil {
		return scheduledDispatch{}, err
	}
	bindings, err := sharedTimeBindings(due.policy, action)
	if err != nil {
		return scheduledDispatch{}, err
	}
	var temporal []admission.Fragment
	if len(bindings) > 0 {
		instance, temporal, err = p.bindSharedTime(due, state, bindings, instance, snapshot)
	} else {
		temporal, err = p.scheduledTemporalContexts(due.policy, segment, due.tick)
	}
	if err != nil {
		return scheduledDispatch{}, err
	}
	detached, err := isolatedSnapshot(snapshot)
	if err != nil {
		return scheduledDispatch{}, err
	}
	component, _ := p.target.components.Participant.(backend.AutonomousParticipantRuntime)
	request, err := boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) (runtimecontract.ParticipantActionRequest, error) {
		return component.BindAutonomousAction(ctx, backend.AutonomousActionBinding{ParticipantAddress: due.participant, ActionContractAddress: action, ObservationBoundaryAddress: due.policy.Observation, ParticipantImplementationRef: due.policy.Implementation, ActionInstanceID: instance, TemporalContexts: temporal}, detached)
	})
	if err != nil {
		return scheduledDispatch{}, &bindingRefusalError{cause: err}
	}
	dispatch := scheduledDispatch{due: due, instance: instance, sharedTime: len(bindings) > 0}
	dispatch.input, err = runtimecontract.ParticipantActionInputFor(request)
	if err == nil {
		err = p.rebindScheduledInput(&dispatch, action, temporal, snapshot)
	}
	if err == nil {
		dispatch.request, err = runtimecontract.BindParticipantAction(dispatch.input)
	}
	if err != nil {
		return scheduledDispatch{}, &bindingRefusalError{cause: err}
	}
	return dispatch, nil
}

// refuseScheduledBinding records a contract refusal as binding-invalid and a
// backend failure as binding-failed. Integrity and authority faults propagate.
func refuseScheduledBinding(err error, due dueContext, run *schedulingRun) error {
	category, categorized := fault.CategoryOf(err)
	if !categorized {
		// An uncategorized backend error is an operational binding failure.
		category = fault.Operational
	}
	switch category {
	case fault.EvidenceIntegrity, fault.Authorization:
		return err
	case fault.InvalidInput, fault.Conflict:
		run.fail(schedulingDiagnostic("runtime.participant-autonomous-binding-invalid", due.participant))
	case fault.NotFound, fault.Operational:
		run.fail(schedulingDiagnostic("runtime.participant-autonomous-binding-failed", due.participant))
	}
	return nil
}

func (p *runtimeOwner) rebindScheduledInput(dispatch *scheduledDispatch, action string, temporal []admission.Fragment, snapshot binding.RuntimeSnapshotV1) error {
	input := &dispatch.input
	policy := dispatch.due.policy
	if input.ImplementationSelection == nil {
		return invalidCommand()
	}
	selection, _ := input.ImplementationSelection.Document().(map[string]any)
	if selection["manifest_ref"] != policy.Implementation {
		return invalidCommand()
	}
	input.ParticipantAddress, input.ActionContractAddress, input.ObservationBoundaryAddress, input.ActionInstanceID = dispatch.due.participant, action, policy.Observation, dispatch.instance
	input.TemporalContexts = temporal
	if dispatch.sharedTime {
		input.ObservationBoundaryEvidenceRefs = slices.Clone(policy.EvidenceRefs)
	}
	input.ActionResult, input.PostStateDigest = nil, nil
	input.RequiresTerminalOutcome = true
	targets, err := schedulingActionTargets(policy, action)
	if err != nil {
		return err
	}
	input.TargetAddresses = targets
	input.ExecutionScopeRef = new(policy.Address)
	services, _ := snapshot.ParticipantExecutionServices.Value()
	generation, err := resourceFieldNumber(services[policy.Address].Generation)
	if err != nil {
		return err
	}
	dispatch.generation = generation
	input.ExecutionGeneration = new(generation)
	input.ResourceMeasurementRequirements, err = p.schedulingMeasurementRequirements(policy)
	return err
}

// reserveScheduledAction reserves the complete resource vector and then the
// execution slot. A refused vector fails the pass without dispatch and keeps
// only the refusal evidence.
func (p *runtimeOwner) reserveScheduledAction(dispatch *scheduledDispatch, run *schedulingRun) (bool, error) {
	if _, err := reserveSchedulingExecution(run.snapshot, dispatch.input); err != nil {
		run.fail(schedulingDiagnostic("runtime.participant-execution-capacity-blocked", dispatch.due.policy.Address))
		return false, nil //nolint:nilerr // A capacity refusal fails the pass without dispatch.
	}
	withResources, err := reserveSchedulingActionResources(run.snapshot, dispatch.input)
	if err != nil {
		finding, refused := resourceRefusalOf(err)
		if !refused {
			return false, err
		}
		run.snapshot = withResources
		run.fail(finding)
		return false, nil
	}
	dispatch.reserved, err = reserveSchedulingExecution(withResources, dispatch.input)
	return err == nil, err
}

// settleScheduledAction admits one native outcome, applies the runtime-owned
// state changes and retains the settlement.
// settleScheduledAction validates and commits one dispatched outcome. A nil
// outcome is a protocol failure whose native effect is unknown; its claim
// stays indeterminate.
func (p *runtimeOwner) settleScheduledAction(ctx context.Context, dispatch scheduledDispatch, state map[string]any, outcome *runtimecontract.ParticipantActionApplyResult, run *schedulingRun, ledger schedulingLedger) (map[string]any, error) {
	next, settled, err := p.completeScheduledAction(ctx, dispatch, state, outcome, run, ledger)
	if err != nil {
		return state, err
	}
	if outcome == nil {
		settled = nil
	}
	return next, ledger.settle(context.WithoutCancel(ctx), settled)
}

func (p *runtimeOwner) completeScheduledAction(ctx context.Context, dispatch scheduledDispatch, state map[string]any, outcome *runtimecontract.ParticipantActionApplyResult, run *schedulingRun, ledger schedulingLedger) (map[string]any, *runtimecontract.ApplyResult, error) {
	authoritative, err := ledger.authoritative(ctx)
	if err != nil {
		return state, nil, err
	}
	if staleSchedulingCompletion(dispatch, authoritative) {
		run.snapshot = authoritative
		run.fail(schedulingDiagnostic("runtime.participant-execution-stale-completion", dispatch.due.participant))
		settled := run.result()
		return state, &settled, nil
	}
	cursor, err := dueCursorOf(state)
	if err != nil {
		return state, nil, err
	}
	var proposed, assessed runtimecontract.ParticipantActionApplyResult
	protocolFailure := outcome == nil
	if !protocolFailure {
		// The history admission requires the runtime assessments, so the check
		// applies to the assessed result. It also checks the assessments again.
		proposed = *outcome
		assessed, err = p.assessDispatchedTemporal(dispatch.input, proposed, dispatch.reserved)
		protocolFailure = err != nil || p.checkScheduledOutcome(dispatch.reserved, assessed, dispatch.input, cursor.Episode) != nil
	}
	succeeded := false
	run.snapshot = dispatch.reserved
	if protocolFailure {
		run.diagnostics = append(run.diagnostics, schedulingDiagnostic("runtime.participant-autonomous-action-protocol-invalid", dispatch.due.participant))
	} else {
		proposed = assessed
		run.snapshot = proposed.Snapshot
		run.diagnostics = append(run.diagnostics, proposed.Diagnostics...)
		status, _ := proposed.ActionResult.Document().(map[string]any)[keyStatus].(string)
		succeeded = proposed.Success && status == stateSucceeded
	}
	trusted, err := p.settleScheduledResources(dispatch, proposed, protocolFailure, run)
	if err != nil {
		return state, nil, err
	}
	if err = releaseSchedulingExecution(&run.snapshot, dispatch.input); err != nil {
		return state, nil, err
	}
	next := state
	if trusted {
		if next, err = p.advanceScheduledState(dispatch, state, proposed, succeeded, protocolFailure, run); err != nil {
			return state, nil, err
		}
	}
	settled := run.result()
	settled.Success = settled.Success && !protocolFailure && proposed.Success
	return next, &settled, nil
}

// staleSchedulingCompletion fences a completion against the serialized
// commit owner's current execution generation.
func staleSchedulingCompletion(dispatch scheduledDispatch, authoritative binding.RuntimeSnapshotV1) bool {
	services, _ := authoritative.ParticipantExecutionServices.Value()
	service, found := services[dispatch.due.policy.Address]
	if !found {
		return true
	}
	generation, e1 := resourceFieldNumber(service.Generation)
	observed, e2 := resourceFieldNumber(service.ObservedGeneration)
	return e1 != nil || e2 != nil || generation != dispatch.generation || observed != dispatch.generation
}

// settleScheduledResources commits a complete trusted measurement vector, or
// releases the reservation and fails the pass. A refused commit keeps the
// reservation. It reports whether the participant state may advance.
func (p *runtimeOwner) settleScheduledResources(dispatch scheduledDispatch, proposed runtimecontract.ParticipantActionApplyResult, protocolFailure bool, run *schedulingRun) (bool, error) {
	if len(dispatch.input.ResourceMeasurementRequirements) == 0 {
		return true, nil
	}
	if !protocolFailure {
		if values, evidence, trusted := schedulingMeasuredResources(dispatch.input, proposed.ActionResult); trusted {
			settled, err := settleSchedulingResources(run.snapshot, dispatch.instance, dispatch.generation, values, evidence)
			if finding, refused := resourceRefusalOf(err); refused {
				run.fail(finding)
				return false, nil
			}
			run.snapshot = settled
			return err == nil, err
		}
	}
	released, err := releaseSchedulingResources(run.snapshot, dispatch.instance, dispatch.generation, []string{"evidence:" + dispatch.instance + ":resource-release"})
	finding, refused := resourceRefusalOf(err)
	if err != nil && !refused {
		return false, err
	}
	if refused {
		run.diagnostics = append(run.diagnostics, finding)
	} else {
		run.snapshot = released
	}
	if protocolFailure && !refused {
		return true, nil
	}
	if !protocolFailure {
		run.diagnostics = append(run.diagnostics, diagnostic.Diagnostic{Code: "runtime.participant-resource-measurement-untrusted", Domain: "participant-runtime", Address: dispatch.due.policy.Address, Severity: severityError, Message: "The participant resource operation was refused."})
	}
	run.failed = true
	return false, nil
}

// advanceScheduledState records the attempt in the participant state and,
// for activity profiles, in the attempt provenance.
// nextScheduledPolicyState returns the next scheduler state of the profile.
// An activity profile annotates the action and passes a retryable failure
// class only when the temporal guarantees hold.
func (p *runtimeOwner) nextScheduledPolicyState(dispatch scheduledDispatch, state map[string]any, proposed runtimecontract.ParticipantActionApplyResult, succeeded, protocolFailure bool, run *schedulingRun) (map[string]any, error) {
	due := dispatch.due
	if due.policy.Profile == autonomousV1 {
		return nextScheduledState(due, state, dispatch.instance, succeeded, protocolFailure)
	}
	var failure *string
	if !protocolFailure {
		outcome, _ := proposed.ActionResult.Document().(map[string]any)
		terminal, _ := outcome[keyStatus].(string)
		// A missed or indeterminate guarantee never authorizes a native retry.
		if text, ok := outcome["failure_class"].(string); ok && temporalGuaranteesMet(dispatch.input, run.snapshot) {
			failure = new(text)
		}
		if err := annotateSchedulingActivity(&run.snapshot, due.policy, state, due.tick, dispatch.instance, terminal); err != nil {
			return nil, err
		}
	}
	return p.advanceSchedulingActivity(due.policy, state, due.tick, dispatch.instance, succeeded, failure, protocolFailure)
}

func (p *runtimeOwner) advanceScheduledState(dispatch scheduledDispatch, state map[string]any, proposed runtimecontract.ParticipantActionApplyResult, succeeded, protocolFailure bool, run *schedulingRun) (map[string]any, error) {
	due := dispatch.due
	next, err := p.nextScheduledPolicyState(dispatch, state, proposed, succeeded, protocolFailure, run)
	if err != nil {
		return nil, err
	}
	if err = persistSchedulingState(&run.snapshot, due.key, next); err != nil {
		return nil, err
	}
	// The v1 profile records the native changes first. The activity profile
	// records its state first.
	if due.policy.Profile != autonomousV1 {
		run.changed = append(run.changed, due.key)
	}
	if !protocolFailure {
		run.changed = append(run.changed, proposed.ChangedAddresses...)
	}
	if due.policy.Profile == autonomousV1 {
		run.changed = append(run.changed, due.key)
	}
	if next[keyLifecycleState] == stateFailed || protocolFailure {
		run.failed = true
	}
	return next, nil
}

// settleRejectedAction applies a rejected attempt that made no claim and no
// native call. No reservation exists, so no resource changes.
func (p *runtimeOwner) settleRejectedAction(dispatch scheduledDispatch, state map[string]any, rejected runtimecontract.ParticipantActionApplyResult, episode string, run *schedulingRun) (map[string]any, error) {
	protocolFailure := p.checkScheduledOutcome(run.snapshot, rejected, dispatch.input, episode) != nil
	if protocolFailure {
		run.diagnostics = append(run.diagnostics, schedulingDiagnostic("runtime.participant-autonomous-action-protocol-invalid", dispatch.due.participant))
	} else {
		run.snapshot = rejected.Snapshot
		run.diagnostics = append(run.diagnostics, rejected.Diagnostics...)
	}
	return p.advanceScheduledState(dispatch, state, rejected, false, protocolFailure, run)
}
