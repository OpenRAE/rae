package temporal

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/internal/runtime/delivery"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
)

const (
	operationName     = "raes.operation"
	supervisionName   = "raes.supervision"
	runName           = "raes.run"
	experimentName    = "raes.experiment"
	operationQuery    = "operation_reference"
	controlQuery      = "control_reference"
	sequenceQuery     = "runtime_reference"
	invokeName        = "raes.invoke"
	observeName       = "raes.observe"
	indeterminateName = "raes.indeterminate"
	controlName       = "raes.control"
	advanceName       = "raes.runtime.advance"
	operationVersion  = "raes-engine-operation/v1"
	maxCarrierInteger = int64(1<<53 - 1)
)

type operationReference struct {
	SchemaVersion       string `json:"schema_version"`
	OperationID         string `json:"operation_id"`
	InvocationID        string `json:"invocation_id"`
	DeploymentID        string `json:"deployment_id"`
	OwnerGeneration     int64  `json:"owner_generation"`
	ExecutionGeneration int64  `json:"execution_generation"`
	WorkerID            string `json:"worker_id"`
	RequestDigest       string `json:"request_digest"`
	EffectQueue         string `json:"effect_queue"`
	ControlQueue        string `json:"control_queue"`
	ExecutionMS         int64  `json:"execution_budget_ms"`
	ControlMS           int64  `json:"control_budget_ms"`
}

type controlReference struct {
	Reference operationReference `json:"reference"`
	ControlID string             `json:"control_id"`
}

func invalidReference() error {
	return fault.New(fault.InvalidInput, "temporal-reference-invalid", nil)
}

func decodeOperation(data []byte) (operationReference, error) {
	value := operationReference{SchemaVersion: operationVersion, OwnerGeneration: -1, ExecutionGeneration: -1}
	if err := delivery.DecodeJSON(data, &value); err != nil {
		return operationReference{}, invalidReference()
	}
	return value, value.validate()
}

func decodeControl(data []byte) (controlReference, error) {
	var value struct {
		Reference json.RawMessage `json:"reference"`
		ControlID string          `json:"control_id"`
	}
	if err := delivery.DecodeJSON(data, &value); err != nil || !validText(value.ControlID, 256) {
		return controlReference{}, invalidReference()
	}
	reference, err := decodeOperation(value.Reference)
	return controlReference{Reference: reference, ControlID: value.ControlID}, err
}

func decodeSequenceReference(data []byte) (execution.RuntimeSequenceReference, error) {
	value, err := delivery.DecodeSequence(data)
	if err != nil {
		return execution.RuntimeSequenceReference{}, invalidReference()
	}
	return value.Reference()
}

func (value operationReference) validate() error {
	if value.SchemaVersion != operationVersion || !validText(value.OperationID, 256) || !validText(value.InvocationID, 256) ||
		!validText(value.DeploymentID, 256) || !validText(value.WorkerID, 256) || !delivery.ValidOperationQueue(value.EffectQueue) || !delivery.ValidOperationQueue(value.ControlQueue) ||
		!strings.HasPrefix(value.RequestDigest, digest.Prefix) || !digest.Valid(value.RequestDigest) || strings.ToLower(value.RequestDigest) != value.RequestDigest ||
		value.OwnerGeneration < 0 || value.OwnerGeneration > maxCarrierInteger || value.ExecutionGeneration < 0 || value.ExecutionGeneration > maxCarrierInteger ||
		value.ExecutionMS < 1 || value.ExecutionMS > maxCarrierInteger || value.ControlMS < 1 || value.ControlMS > maxCarrierInteger {
		return invalidReference()
	}
	return nil
}

func (value operationReference) durationsValid() bool {
	return value.ExecutionMS <= maxWorkerMilliseconds && value.ControlMS <= maxWorkerMilliseconds
}
func (value operationReference) executionBudget() time.Duration {
	return time.Duration(value.ExecutionMS) * time.Millisecond
}
func (value operationReference) controlBudget() time.Duration {
	return time.Duration(value.ControlMS) * time.Millisecond
}

func (value operationReference) ownerReference() execution.EngineReference {
	return execution.EngineReference{SchemaVersion: value.SchemaVersion, OperationID: value.OperationID, InvocationID: value.InvocationID,
		DeploymentID: value.DeploymentID, OwnerGeneration: value.OwnerGeneration, ExecutionGeneration: value.ExecutionGeneration, WorkerID: value.WorkerID,
		RequestDigest: value.RequestDigest, EffectQueue: value.EffectQueue, ControlQueue: value.ControlQueue,
		ExecutionBudget: value.executionBudget(), ControlBudget: value.controlBudget()}
}

func operationWorkflowID(projection delivery.Projection) (string, error) {
	return workflowID("raes-operation-", map[string]any{"binding": projection.Binding, "request_digest": projection.Digest})
}

func controlWorkflowID(reference controlReference) (string, error) {
	return workflowID("raes-control-", reference)
}

func sequenceWorkflowID(reference delivery.Sequence) (string, error) {
	return workflowID("raes-"+reference.Kind+"-", reference)
}

func workflowID(prefix string, payload any) (string, error) {
	commitment, err := delivery.CanonicalDigest(payload)
	if err != nil {
		return "", invalidReference()
	}
	return prefix + strings.TrimPrefix(commitment, digest.Prefix), nil
}
