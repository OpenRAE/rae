package temporal

import (
	"encoding/json"
	"time"

	sdktemporal "go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/OpenRAE/rae/implementations/go/internal/runtime/delivery"
)

const (
	sequenceWindow           = 128
	progressState            = "progress"
	unavailableState         = "unavailable"
	indeterminateState       = "indeterminate"
	operationDeliveryWarning = "Operation delivery or observation could not be established"
)

type workflowRegistry interface {
	RegisterWorkflowWithOptions(workflowFunc any, options workflow.RegisterOptions)
}

func registerWorkflows(registry workflowRegistry) {
	registry.RegisterWorkflowWithOptions(operationWorkflow, workflow.RegisterOptions{Name: operationName})
	registry.RegisterWorkflowWithOptions(supervisionWorkflow, workflow.RegisterOptions{Name: supervisionName})
	registry.RegisterWorkflowWithOptions(runWorkflow, workflow.RegisterOptions{Name: runName})
	registry.RegisterWorkflowWithOptions(experimentWorkflow, workflow.RegisterOptions{Name: experimentName})
}

func operationWorkflow(ctx workflow.Context, raw json.RawMessage) (string, error) {
	reference, err := decodeOperation(raw)
	if err != nil || !reference.durationsValid() {
		return "", workflowReferenceError()
	}
	if err = registerQuery(ctx, operationQuery, reference); err != nil {
		return "", err
	}
	state, err := deliverOperation(ctx, reference)
	if executionMismatch(err) {
		return "", executionMismatchError()
	}
	if err == nil && validOperationState(state) && !pendingOperation(state) {
		return state, nil
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	workflow.GetLogger(ctx).Warn(operationDeliveryWarning)
	return operationActivityState(deliverActivity(ctx, indeterminateName, reference.ControlQueue, reference.controlBudget(), reference))
}

func deliverOperation(ctx workflow.Context, reference operationReference) (string, error) {
	deadline := workflow.Now(ctx).Add(reference.executionBudget())
	state, err := deliverActivity(ctx, invokeName, reference.EffectQueue, reference.executionBudget(), reference)
	for err == nil && pendingOperation(state) && workflow.Now(ctx).Before(deadline) {
		state, err = deliverActivity(ctx, observeName, reference.ControlQueue, reference.controlBudget(), reference)
		if err == nil && pendingOperation(state) {
			left := deadline.Sub(workflow.Now(ctx))
			if left > 0 {
				err = workflow.Sleep(ctx, min(left, pollInterval(reference.ExecutionMS)))
			}
		}
	}
	return state, err
}

func operationActivityState(state string, err error) (string, error) {
	if err != nil {
		return "", err
	}
	if !validOperationState(state) {
		return "", activityFailure()
	}
	return state, nil
}

func validOperationState(state string) bool {
	switch state {
	case "accepted", "running", "failed", "succeeded", "cancelled", indeterminateState:
		return true
	}
	return false
}

func pendingOperation(state string) bool { return state == "accepted" || state == "running" }
func pollInterval(executionMS int64) time.Duration {
	return time.Duration(max(250, (executionMS+sequenceWindow-1)/sequenceWindow)) * time.Millisecond
}

func supervisionWorkflow(ctx workflow.Context, raw json.RawMessage) (string, error) {
	reference, err := decodeControl(raw)
	if err != nil || !reference.Reference.durationsValid() {
		return "", workflowReferenceError()
	}
	if expected, idErr := controlWorkflowID(reference); idErr != nil || workflow.GetInfo(ctx).WorkflowExecution.ID != expected {
		return "", executionMismatchError()
	}
	if err = registerQuery(ctx, controlQuery, reference); err != nil {
		return "", err
	}
	operation := reference.Reference
	return operationActivityState(deliverActivity(ctx, controlName, operation.ControlQueue, operation.controlBudget(), reference))
}

func runWorkflow(ctx workflow.Context, raw json.RawMessage) (string, error) {
	return sequenceWorkflow(ctx, raw, "run", runName)
}
func experimentWorkflow(ctx workflow.Context, raw json.RawMessage) (string, error) {
	return sequenceWorkflow(ctx, raw, "experiment", experimentName)
}

func sequenceWorkflow(ctx workflow.Context, raw json.RawMessage, kind, name string) (string, error) {
	reference, err := delivery.DecodeSequence(raw)
	if err != nil || reference.Kind != kind {
		return "", workflowReferenceError()
	}
	if expected, idErr := sequenceWorkflowID(reference); idErr != nil || workflow.GetInfo(ctx).WorkflowExecution.ID != expected {
		return "", executionMismatchError()
	}
	if err = registerQuery(ctx, sequenceQuery, reference); err != nil {
		return "", err
	}
	for range sequenceWindow {
		state, err := advanceSequence(ctx, reference)
		if err != nil || !pendingSequence(state) {
			return state, err
		}
		if state != progressState {
			if err = workflow.Sleep(ctx, time.Duration(reference.PollInterval)*time.Millisecond); err != nil {
				return "", err
			}
		}
	}
	return "", workflow.NewContinueAsNewError(ctx, name, reference)
}

func advanceSequence(ctx workflow.Context, reference delivery.Sequence) (string, error) {
	state, err := deliverActivity(ctx, advanceName, reference.StateQueue, time.Duration(reference.ActivityBudget)*time.Millisecond, reference)
	if err != nil {
		if executionMismatch(err) {
			return "", executionMismatchError()
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return unavailableState, nil
	}
	if !validSequenceState(state) {
		return "", activityFailure()
	}
	return state, nil
}

func validSequenceState(state string) bool {
	switch state {
	case progressState, "pending", unavailableState, "succeeded", "failed", "cancelled", indeterminateState, "cleanup-failed", "completed":
		return true
	}
	return false
}

func pendingSequence(state string) bool {
	switch state {
	case progressState, "pending", indeterminateState, unavailableState:
		return true
	}
	return false
}

func registerQuery[T any](ctx workflow.Context, name string, value T) error {
	return workflow.SetQueryHandler(ctx, name, func() (T, error) { return value, nil })
}

func deliverActivity(ctx workflow.Context, name, queue string, budget time.Duration, payload any) (string, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{TaskQueue: queue, StartToCloseTimeout: budget, ScheduleToCloseTimeout: budget,
		RetryPolicy: &sdktemporal.RetryPolicy{MaximumAttempts: 1}, DisableEagerExecution: true})
	var state string
	err := workflow.ExecuteActivity(ctx, name, payload).Get(ctx, &state)
	return state, err
}

func workflowReferenceError() error {
	return sdktemporal.NewNonRetryableApplicationError("Temporal workflow reference is invalid", "invalid-reference", nil)
}
