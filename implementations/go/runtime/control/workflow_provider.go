package control

import (
	"context"
	"encoding/json"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/runtime/result"
)

func (driver *workflowDriver) routeWorkflowDispatch(ctx context.Context, dispatch binding.WorkflowStepDispatchV1,
	deadline time.Time, budget time.Duration) (binding.WorkflowStepResponseV1, string, error) {
	p := driver.owner
	if !componentPresent(p.target.components.Operations) {
		response, err := p.dispatchWorkflowStep(ctx, dispatch, deadline, budget)
		return response, "", err
	}
	outcome, err := driver.runProviderWorkflowEffect(ctx, dispatch, deadline, nil)
	if err != nil {
		return binding.WorkflowStepResponseV1{}, "", err
	}
	switch outcome.state {
	case stateFailed, stateCancelled:
		return binding.WorkflowStepResponseV1{}, outcome.state, nil
	case stateSucceeded:
		if outcome.providerStepResponse != nil {
			return *outcome.providerStepResponse, "", nil
		}
	}
	return binding.WorkflowStepResponseV1{}, "", workflowUnavailable()
}

func (driver *workflowDriver) runProviderWorkflowEffect(ctx context.Context, command any, deadline time.Time,
	materialization *materializationPhase) (settlement, error) {
	p := driver.owner
	if !clock.Read(p.clock).Before(deadline) {
		return settlement{}, workflowUnavailable()
	}
	commitment, err := p.requestCommitment(orchestrationDomain, command, &driver.state.Snapshot)
	if err != nil {
		return settlement{}, err
	}
	parent, _ := driver.root.Receipt().OperationId.Value()
	var outcome settlement
	effect := effectRequest{kind: orchestrationDomain, base: &driver.state.Snapshot, revision: &driver.state.Revision,
		commitment: commitment, plan: command, parentOperationID: &parent, nativeOutcome: &outcome, materialization: materialization}
	receipt, err := p.submitProviderEffect(ctx, driver.identity, effect)
	if err != nil {
		return settlement{}, err
	}
	if accepted, _ := receipt.Accepted.Value(); !accepted {
		return effectRefusal(stateFailed, "workflow-provider-refused", "The backend refused the workflow operation before dispatch."), nil
	}
	return outcome, nil
}

func (p *runtimeOwner) resolveProviderStep(ctx context.Context, attempt providerAttempt, response binding.BackendOperationResponseV1,
	reference *resultArtifact, dispatch binding.WorkflowStepDispatchV1) (binding.WorkflowStepResponseV1, error) {
	resolver, ok := p.evidence.(result.WorkflowStepEvidenceResolver)
	if !ok || !componentPresent(resolver) || reference == nil || reference.Contract != "workflow-step-response-v1" {
		return binding.WorkflowStepResponseV1{}, workflowUnavailable()
	}
	proposed, err := boundedCall(ctx, p, execution.Effect, min(attempt.remaining(), p.supervision.Observation),
		func(ctx context.Context) (binding.WorkflowStepResponseV1, error) {
			requestCopy, responseCopy, err := detachProviderEvidence(attempt.request, response)
			if err != nil {
				return binding.WorkflowStepResponseV1{}, err
			}
			return resolver.ResolveWorkflowStep(ctx, requestCopy, responseCopy)
		})
	if err != nil {
		return binding.WorkflowStepResponseV1{}, err
	}
	admitted, err := result.AdmitStepResult(ctx, result.Context{Validator: p.validator}, dispatch, proposed)
	if err != nil {
		return binding.WorkflowStepResponseV1{}, err
	}
	digest, err := providerStepResultDigest(admitted)
	if err != nil || digest != reference.Digest {
		return binding.WorkflowStepResponseV1{}, workflowUnavailable()
	}
	return admitted, nil
}

func providerStepResultDigest(response binding.WorkflowStepResponseV1) (string, error) {
	body, err := json.Marshal(response)
	if err != nil {
		return "", err
	}
	owner, err := supervisionSchemas()
	if err != nil {
		return "", err
	}
	document, err := owner.Defaulted("workflow-step-response-v1", body, snapshotLimits())
	if err != nil {
		return "", err
	}
	return commitmentOf(document)
}

func (driver *workflowDriver) commitProviderWorkflowStop(ctx context.Context, claim provider.OperationRecord, invocation *workflowInvocation, state string) error {
	invocation.Status, invocation.Terminal = state, new("backend did not complete the workflow step")
	invocation.Updated = referenceTimestamp(clock.Read(driver.owner.clock))
	invocation.locations = nil
	event := workflowEvent(*invocation, "workflow_"+state, runtimeDomain, nil, nil)
	updates, err := driver.completeWorkflowCalls(invocation, []workflowUpdate{{invocation, []any{event}}})
	if err != nil {
		return driver.refuseCheckpoint(ctx, claim, err)
	}
	return driver.commitWorkflowUpdates(ctx, claim, updates, nil)
}
