package temporal

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	sdktemporal "go.temporal.io/sdk/temporal"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/internal/runtime/delivery"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
)

type operationActivities struct {
	configuration   Configuration
	provider        backend.OperationProvider
	effect, control execution.WorkerAuthority
	jobs, calls     execution.LocalAdapter
	validator       *admission.Validator
}

func (a *operationActivities) invoke(ctx context.Context, payload json.RawMessage, workflowID string) (string, error) {
	reference, err := a.reference(payload)
	if err != nil {
		return "", err
	}
	return runJob(ctx, a.jobs, execution.Effect, reference.executionBudget(), func(work context.Context) (string, error) {
		request, err := operationExecutionRequest(work, a.effect, reference, workflowID)
		if err != nil {
			return "", err
		}
		state, err := a.startEffect(work, reference, request)
		if err == nil {
			return state, nil
		}
		return operationStatus(a.control.Indeterminate(work, reference.ownerReference()))
	})
}

func (a *operationActivities) startEffect(ctx context.Context, reference operationReference, request binding.BackendOperationRequestV1) (string, error) {
	caps, willing, err := a.checkWillingness(ctx, reference, request)
	if err != nil {
		return "", err
	}
	elapsed := clock.StartElapsed()
	grant, err := a.effect.Claim(ctx, reference.ownerReference(), caps, willing)
	if err != nil || !sameRequest(grant.Request, reference) {
		return "", invalidReference()
	}
	remaining := func() time.Duration {
		return min(grant.RemainingBudget-elapsed(), reference.executionBudget()).Truncate(time.Millisecond)
	}
	response, err := callGranted(ctx, a.calls, execution.Effect, remaining, func(work context.Context) (binding.BackendOperationResponseV1, error) {
		return a.provider.StartOperation(work, request)
	})
	if err != nil || a.validateResponse(request, response, nil, "acknowledgement") != nil {
		return "", activityFailure()
	}
	return operationStatus(a.effect.Publish(ctx, reference.ownerReference(), response))
}

func (a *operationActivities) checkWillingness(ctx context.Context, reference operationReference, request binding.BackendOperationRequestV1) (binding.BackendOperationCapabilitiesV1, binding.BackendOperationResponseV1, error) {
	caps, err := call(ctx, a.calls, execution.Effect, reference.controlBudget(), a.provider.OperationCapabilities)
	if err != nil {
		return caps, binding.BackendOperationResponseV1{}, err
	}
	response, err := call(ctx, a.calls, execution.Effect, reference.controlBudget(), func(work context.Context) (binding.BackendOperationResponseV1, error) {
		return a.provider.CheckOperation(work, request)
	})
	if err != nil {
		return caps, response, err
	}
	requestJSON, reqErr := contractBytes(request)
	capsJSON, capErr := contractBytes(caps)
	replyJSON, replyErr := contractBytes(response)
	if reqErr != nil || capErr != nil || replyErr != nil {
		return caps, response, invalidReference()
	}
	context := activityContractContext{request: requestJSON, capabilities: capsJSON, admission: replyJSON}
	_, err = a.validator.Validate("backend-operation-capabilities-v1", capsJSON, transportLimits(), context)
	return caps, response, err
}

func (a *operationActivities) observe(ctx context.Context, payload json.RawMessage, workflowID string) (string, error) {
	reference, err := a.reference(payload)
	if err != nil {
		return "", err
	}
	return runJob(ctx, a.jobs, execution.Control, reference.controlBudget(), func(work context.Context) (string, error) {
		request, err := operationExecutionRequest(work, a.control, reference, workflowID)
		if err != nil {
			return "", err
		}
		state, err := a.deliverControl(work, reference, request, "")
		if err == nil {
			return state, nil
		}
		return operationStatus(a.control.Indeterminate(work, reference.ownerReference()))
	})
}

func (a *operationActivities) supervise(ctx context.Context, payload json.RawMessage, workflowID string) (string, error) {
	value, err := decodeControl(payload)
	if err != nil || a.checkReference(value.Reference) != nil {
		return "", activityReferenceError()
	}
	expected, err := controlWorkflowID(value)
	if err != nil || workflowID != expected {
		return "", executionMismatchError()
	}
	return runJob(ctx, a.jobs, execution.Control, value.Reference.controlBudget(), func(work context.Context) (string, error) {
		request, err := retainedRequest(work, a.control, value.Reference)
		if err != nil {
			return "", err
		}
		return a.deliverControl(work, value.Reference, request, value.ControlID)
	})
}

func (a *operationActivities) indeterminate(ctx context.Context, payload json.RawMessage, workflowID string) (string, error) {
	reference, err := a.reference(payload)
	if err != nil {
		return "", err
	}
	return runJob(ctx, a.jobs, execution.Control, reference.controlBudget(), func(work context.Context) (string, error) {
		if _, err := operationExecutionRequest(work, a.control, reference, workflowID); err != nil {
			return "", err
		}
		return operationStatus(a.control.Indeterminate(work, reference.ownerReference()))
	})
}

func (a *operationActivities) deliverControl(ctx context.Context, reference operationReference, request binding.BackendOperationRequestV1, id string) (string, error) {
	elapsed := clock.StartElapsed()
	grant, err := a.controlGrant(ctx, reference.ownerReference(), id)
	if err != nil {
		return "", err
	}
	if err = checkControlGrant(request, reference, grant, id); err != nil {
		return "", err
	}
	method, allowed, err := a.controlMethod(grant.Control)
	if err != nil {
		return "", err
	}
	remaining := func() time.Duration {
		return min(grant.RemainingBudget-elapsed(), reference.controlBudget()).Truncate(time.Millisecond)
	}
	response, err := callGranted(ctx, a.calls, execution.Control, remaining, func(work context.Context) (binding.BackendOperationResponseV1, error) {
		return method(work, grant.Control)
	})
	if err != nil || a.validateResponse(request, response, &grant.Control, allowed...) != nil {
		return "", activityFailure()
	}
	return operationStatus(a.control.Publish(ctx, reference.ownerReference(), response))
}

func (a *operationActivities) controlGrant(ctx context.Context, reference execution.EngineReference, id string) (execution.ControlDeliveryGrant, error) {
	if id == "" {
		return a.control.Observation(ctx, reference)
	}
	return a.control.ClaimControl(ctx, reference, id)
}

func checkControlGrant(request binding.BackendOperationRequestV1, reference operationReference, grant execution.ControlDeliveryGrant, id string) error {
	requestBinding, _ := request.Binding.Value()
	controlBinding, _ := grant.Control.Binding.Value()
	left, _ := grant.Control.Budget.Value()
	amount, _ := left.RemainingMs.Value()
	controlID, _ := grant.Control.ControlId.Value()
	commitment, _ := grant.Control.RequestDigest.Value()
	action, _ := grant.Control.Action.Value()
	maximum, err := amount.Int64()
	reqDigest, reqErr := delivery.BindingDigest(requestBinding)
	controlDigest, controlErr := delivery.BindingDigest(controlBinding)
	if err != nil || reqErr != nil || controlErr != nil || reqDigest != controlDigest || commitment != reference.RequestDigest ||
		(id == "" && action != "observe") || (id != "" && controlID != id) || !validWorkerBudget(grant.RemainingBudget) ||
		maximum < 1 || maximum > maxCarrierInteger || grant.RemainingBudget.Milliseconds() > maximum {
		return invalidReference()
	}
	return nil
}

//nolint:ireturn // The response type follows the bounded provider call.
func callGranted[T any](ctx context.Context, executor execution.LocalAdapter, lane execution.Lane,
	remaining func() time.Duration, invoke func(context.Context) (T, error)) (T, error) {
	var empty T
	budget := remaining()
	if !validWorkerBudget(budget) {
		return empty, invalidReference()
	}
	return call(ctx, executor, lane, budget, func(work context.Context) (T, error) {
		left := remaining()
		if !validWorkerBudget(left) || work.Err() != nil {
			return empty, invalidReference()
		}
		bounded, cancel := context.WithTimeout(work, left)
		defer cancel()
		return invoke(bounded)
	})
}

type controlCall func(context.Context, binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error)

func (a *operationActivities) controlMethod(control binding.BackendOperationControlV1) (controlCall, []string, error) {
	action, _ := control.Action.Value()
	observationKinds := []string{"progress", "outcome", "control", "reconciliation"}
	switch action {
	case "observe":
		return a.provider.ObserveOperation, observationKinds, nil
	case "reconcile":
		return a.provider.ReconcileOperation, observationKinds, nil
	case "cancel":
		return a.provider.CancelOperation, []string{"control"}, nil
	default:
		return nil, nil, invalidReference()
	}
}

func (a *operationActivities) reference(raw []byte) (operationReference, error) {
	value, err := decodeOperation(raw)
	if err != nil || a.checkReference(value) != nil {
		return operationReference{}, activityReferenceError()
	}
	return value, nil
}

func (a *operationActivities) checkReference(value operationReference) error {
	if !value.durationsValid() || value.WorkerID != a.configuration.WorkerIdentity ||
		value.EffectQueue != a.configuration.EffectQueue || value.ControlQueue != a.configuration.ControlQueue {
		return activityReferenceError()
	}
	return nil
}

func retainedRequest(ctx context.Context, authority execution.WorkerAuthority, reference operationReference) (binding.BackendOperationRequestV1, error) {
	request, err := authority.Request(ctx, reference.ownerReference())
	if err != nil || !sameRequest(request, reference) {
		return binding.BackendOperationRequestV1{}, invalidReference()
	}
	return request, nil
}

// Operation IDs also commit to binding fields kept out of the workflow payload.
func operationExecutionRequest(ctx context.Context, authority execution.WorkerAuthority, reference operationReference, workflowID string) (binding.BackendOperationRequestV1, error) {
	request, err := authority.Request(ctx, reference.ownerReference())
	if err != nil {
		return binding.BackendOperationRequestV1{}, invalidReference()
	}
	projection, err := projectRequest(request)
	if err != nil || !matchesRequest(request, projection.Digest, reference) {
		return binding.BackendOperationRequestV1{}, invalidReference()
	}
	expected, err := operationWorkflowID(projection)
	if err != nil || workflowID != expected {
		return binding.BackendOperationRequestV1{}, executionMismatchError()
	}
	return request, nil
}

func sameRequest(request binding.BackendOperationRequestV1, reference operationReference) bool {
	projection, err := projectRequest(request)
	return err == nil && matchesRequest(request, projection.Digest, reference)
}

func matchesRequest(request binding.BackendOperationRequestV1, commitment string, reference operationReference) bool {
	if commitment != reference.RequestDigest {
		return false
	}
	bound, _ := request.Binding.Value()
	operation, _ := bound.OperationId.Value()
	invocation, _ := bound.InvocationId.Value()
	deployment, _ := bound.DeploymentId.Value()
	worker, _ := bound.WorkerId.Value()
	owner, _ := bound.OwnerGeneration.Value()
	executionGeneration, _ := bound.ExecutionGeneration.Value()
	ownerNumber, ownerErr := owner.Int64()
	executionNumber, executionErr := executionGeneration.Int64()
	return ownerErr == nil && executionErr == nil && operation == reference.OperationID && invocation == reference.InvocationID &&
		deployment == reference.DeploymentID && worker == reference.WorkerID && ownerNumber == reference.OwnerGeneration && executionNumber == reference.ExecutionGeneration
}

type activityContractContext struct{ request, control, capabilities, admission []byte }

func (input activityContractContext) OperationRequest() []byte      { return input.request }
func (input activityContractContext) OperationControl() []byte      { return input.control }
func (input activityContractContext) InstalledCapabilities() []byte { return input.capabilities }
func (input activityContractContext) AdmissionResponse() []byte     { return input.admission }

func (a *operationActivities) validateResponse(request binding.BackendOperationRequestV1, response binding.BackendOperationResponseV1,
	control *binding.BackendOperationControlV1, allowed ...string) error {
	raw, _ := response.Message.Value()
	var message struct {
		Kind string `json:"kind"`
	}
	if json.Unmarshal(raw, &message) != nil || !slices.Contains(allowed, message.Kind) {
		return invalidReference()
	}
	requestJSON, reqErr := contractBytes(request)
	responseJSON, respErr := contractBytes(response)
	if reqErr != nil || respErr != nil {
		return invalidReference()
	}
	input := activityContractContext{request: requestJSON}
	if control != nil {
		raw, err := contractBytes(*control)
		if err != nil {
			return err
		}
		input.control = raw
	}
	_, err := a.validator.Validate("backend-operation-response-v1", responseJSON, transportLimits(), input)
	return err
}

func contractBytes(value any) ([]byte, error) {
	if err := admission.CheckTransport(value, transportLimits()); err != nil {
		return nil, invalidReference()
	}
	return json.Marshal(value)
}

func operationStatus(status binding.OperationStatusV1, err error) (string, error) {
	if err != nil {
		return "", err
	}
	state, _ := status.State.Value()
	if !validOperationState(string(state)) {
		return "", invalidReference()
	}
	return string(state), nil
}

//nolint:ireturn // The result type follows the bounded callback.
func call[T any](ctx context.Context, executor execution.LocalAdapter, lane execution.Lane, budget time.Duration, run func(context.Context) (T, error)) (T, error) {
	var empty T
	value, err := executor.Call(ctx, execution.Request{Lane: lane, Timeout: budget}, func(work context.Context) (any, error) { return run(work) })
	if err != nil {
		return empty, err
	}
	result, ok := value.(T)
	if !ok {
		return empty, invalidReference()
	}
	return result, nil
}

func runJob(ctx context.Context, executor execution.LocalAdapter, lane execution.Lane, budget time.Duration, run func(context.Context) (string, error)) (string, error) {
	state, err := call(ctx, executor, lane, budget, run)
	if executionMismatch(err) {
		return "", executionMismatchError()
	}
	if err != nil {
		return "", activityFailure()
	}
	return state, nil
}

func activityFailure() error {
	return sdktemporal.NewNonRetryableApplicationError("Temporal activity outcome could not be established", "delivery-failed", nil)
}
func activityReferenceError() error {
	return sdktemporal.NewNonRetryableApplicationError("Temporal activity reference was refused", "invalid-reference", nil)
}

const executionMismatchType = "invalid-execution"

func executionMismatchError() error {
	return sdktemporal.NewNonRetryableApplicationError("Temporal execution identity was refused", executionMismatchType, nil)
}

func executionMismatch(err error) bool {
	failure, ok := errors.AsType[*sdktemporal.ApplicationError](err)
	return ok && failure.Type() == executionMismatchType
}

func advanceRuntimeActivity(ctx context.Context, executor execution.LocalAdapter, options RuntimeWorkerOptions, payload json.RawMessage, workflowID string) (string, error) {
	value, err := delivery.DecodeSequence(payload)
	if err != nil || value.WorkerID != options.WorkerIdentity || value.StateQueue != options.StateQueue {
		return "", activityReferenceError()
	}
	expected, err := sequenceWorkflowID(value)
	if err != nil || expected != workflowID {
		return "", executionMismatchError()
	}
	reference, err := value.Reference()
	if err != nil {
		return "", activityReferenceError()
	}
	return runJob(ctx, executor, execution.Control, reference.ActivityBudget, func(work context.Context) (string, error) {
		state, err := options.Authority.AdvanceRuntime(work, reference)
		if category, _ := fault.CategoryOf(err); category == fault.Operational {
			return unavailableState, nil
		}
		if err != nil {
			return "", err
		}
		if !validSequenceState(state) {
			return "", invalidReference()
		}
		return state, nil
	})
}
