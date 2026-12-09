package temporal

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"time"

	enum "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	sdkclient "go.temporal.io/sdk/client"
	sdktemporal "go.temporal.io/sdk/temporal"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/internal/runtime/delivery"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
)

// Adapter submits stable references using the existing execution delivery port.
type Adapter interface{ execution.Dispatcher }

type dispatcher struct {
	client *temporalClient
	config Configuration
	closed atomic.Bool
}

// New binds a dispatcher to an admitted namespace and its delivery queues.
//
//nolint:ireturn // The approved API exposes the execution port.
func New(client Client, config Configuration) (Adapter, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	connection, err := admittedClient(client, config.Namespace)
	if err != nil {
		return nil, err
	}
	return &dispatcher{client: connection, config: config}, nil
}

func (d *dispatcher) WorkerIdentity() string { return d.config.WorkerIdentity }
func (d *dispatcher) Close() error           { d.closed.Store(true); return nil }

// ValidateStateQueue admits the queue before the owner can commit a sequence binding.
func (d *dispatcher) ValidateStateQueue(queue string) error {
	if !d.config.admitsStateQueue(queue) {
		return invalidConfig()
	}
	return nil
}

func (d *dispatcher) Binding(request binding.BackendOperationRequestV1) (execution.DeliveryBinding, error) {
	value, id, err := d.bind(request)
	if err != nil {
		return execution.DeliveryBinding{}, err
	}
	return execution.DeliveryBinding{Namespace: d.config.Namespace, WorkflowQueue: d.config.WorkflowQueue, WorkflowID: id, Reference: value.ownerReference()}, nil
}

func (d *dispatcher) bind(request binding.BackendOperationRequestV1) (operationReference, string, error) {
	projection, err := projectRequest(request)
	if err != nil {
		return operationReference{}, "", err
	}
	binding, _ := request.Binding.Value()
	budget, _ := request.Budget.Value()
	operationID, _ := binding.OperationId.Value()
	invocationID, _ := binding.InvocationId.Value()
	deploymentID, _ := binding.DeploymentId.Value()
	workerID, _ := binding.WorkerId.Value()
	owner, _ := binding.OwnerGeneration.Value()
	generation, _ := binding.ExecutionGeneration.Value()
	remaining, _ := budget.RemainingMs.Value()
	ownerNumber, ownerErr := owner.Int64()
	generationNumber, generationErr := generation.Int64()
	remainingMS, budgetErr := remaining.Int64()
	value := operationReference{SchemaVersion: operationVersion, OperationID: operationID, InvocationID: invocationID, DeploymentID: deploymentID,
		OwnerGeneration: ownerNumber, ExecutionGeneration: generationNumber, WorkerID: workerID, RequestDigest: projection.Digest, EffectQueue: d.config.EffectQueue,
		ControlQueue: d.config.ControlQueue, ExecutionMS: remainingMS, ControlMS: d.config.RPCBudget.Milliseconds()}
	if ownerErr != nil || generationErr != nil || budgetErr != nil || value.validate() != nil || !value.durationsValid() || value.WorkerID != d.WorkerIdentity() {
		return operationReference{}, "", invalidReference()
	}
	id, err := operationWorkflowID(projection)
	return value, id, err
}

func transportLimits() ingress.Limits { return ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64} }

func projectRequest(request binding.BackendOperationRequestV1) (delivery.Projection, error) {
	if admission.CheckTransport(request, transportLimits()) != nil {
		return delivery.Projection{}, invalidReference()
	}
	raw, err := json.Marshal(request)
	if err != nil {
		return delivery.Projection{}, invalidReference()
	}
	projection, err := delivery.ProjectRequest(raw)
	if err != nil {
		return delivery.Projection{}, invalidReference()
	}
	return projection, nil
}

type startIntent struct {
	name, id, query string
	timeout         time.Duration
}

func (d *dispatcher) Submit(ctx context.Context, request binding.BackendOperationRequestV1) (string, error) {
	payload, id, err := d.bind(request)
	if err != nil {
		return "", err
	}
	options := startIntent{operationName, id, operationQuery, payload.executionBudget() + 3*payload.controlBudget()}
	return start(ctx, d, options, payload, decodeOperation)
}

func (d *dispatcher) SubmitRuntime(ctx context.Context, reference execution.RuntimeSequenceReference) (string, error) {
	if err := d.ValidateStateQueue(reference.StateQueue); err != nil {
		return "", err
	}
	payload, err := delivery.EncodeSequence(reference)
	if err != nil {
		return "", invalidReference()
	}
	id, err := sequenceWorkflowID(payload)
	if err != nil {
		return "", err
	}
	return start(ctx, d, startIntent{"raes." + payload.Kind, id, sequenceQuery, 0}, payload, delivery.DecodeSequence)
}

func (d *dispatcher) DeliverControl(ctx context.Context, request binding.BackendOperationRequestV1, control binding.BackendOperationControlV1) error {
	reference, _, err := d.bind(request)
	if err != nil {
		return err
	}
	controlID, _ := control.ControlId.Value()
	commitment, _ := control.RequestDigest.Value()
	if !validText(controlID, 256) || commitment != reference.RequestDigest {
		return invalidReference()
	}
	payload := controlReference{Reference: reference, ControlID: controlID}
	id, err := controlWorkflowID(payload)
	if err != nil {
		return err
	}
	_, err = start(ctx, d, startIntent{supervisionName, id, controlQuery, 3 * reference.controlBudget()}, payload, decodeControl)
	return err
}

func start[T comparable](ctx context.Context, d *dispatcher, intent startIntent, payload T, decode func([]byte) (T, error)) (string, error) {
	if d.closed.Load() {
		return "", unavailable()
	}
	bounded, cancel := context.WithTimeout(ctx, d.config.RPCBudget)
	defer cancel()
	options := sdkclient.StartWorkflowOptions{ID: intent.id, TaskQueue: d.config.WorkflowQueue, WorkflowExecutionTimeout: intent.timeout,
		WorkflowIDReusePolicy: enum.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE, WorkflowIDConflictPolicy: enum.WORKFLOW_ID_CONFLICT_POLICY_FAIL,
		WorkflowExecutionErrorWhenAlreadyStarted: true, RetryPolicy: &sdktemporal.RetryPolicy{MaximumAttempts: 1}}
	_, err := d.client.sdk.ExecuteWorkflow(bounded, options, intent.name, payload)
	if err == nil {
		return intent.id, nil
	}
	if _, duplicate := errors.AsType[*serviceerror.WorkflowExecutionAlreadyStarted](err); !duplicate {
		return "", unavailable()
	}
	result, err := d.client.sdk.QueryWorkflow(bounded, intent.id, "", intent.query)
	if err != nil {
		return "", unavailable()
	}
	var raw json.RawMessage
	if result != nil && result.Get(&raw) == nil {
		if retained, decodeErr := decode(raw); decodeErr == nil && retained == payload {
			return intent.id, nil
		}
	}
	return "", fault.New(fault.Conflict, "temporal-delivery-binding-conflict", nil)
}
