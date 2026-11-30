// Package execution owns bounded local calls and invocation delivery ports.
package execution

import (
	"context"
	"time"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

// Lane identifies work that shares a separate capacity limit.
type Lane string

// These lanes isolate effects, control, store access, deadlines and resolution.
const (
	Effect     Lane = "effect"
	Control    Lane = "control"
	Store      Lane = "store"
	Deadline   Lane = "deadline"
	Resolution Lane = "resolution"
)

// Request selects a lane and bounds one callback.
type Request struct {
	Lane    Lane
	Timeout time.Duration
}

// Adapter runs local callbacks within capacity and time limits.
//
//nolint:iface // The approved API retains distinct names for the general and local roles.
type Adapter interface {
	Call(ctx context.Context, request Request, callback func(context.Context) (any, error)) (any, error)
	PendingCalls() int
	Drain(ctx context.Context, timeout time.Duration) (bool, error)
	ArmDeadline(key string, delay time.Duration, callback func(), onFailure func()) error
	Close() error
}

// LocalAdapter implements bounded calls within one owner process.
//
//nolint:iface // The approved API retains distinct names for the general and local roles.
type LocalAdapter interface{ Adapter }

// EngineReference binds one invocation to its owner, worker and execution budget.
type EngineReference struct {
	SchemaVersion       string        `json:"SchemaVersion"`
	OperationID         string        `json:"OperationID"`
	InvocationID        string        `json:"InvocationID"`
	DeploymentID        string        `json:"DeploymentID"`
	WorkerID            string        `json:"WorkerID"`
	RequestDigest       string        `json:"RequestDigest"`
	OwnerGeneration     int64         `json:"OwnerGeneration"`
	ExecutionGeneration int64         `json:"ExecutionGeneration"`
	EffectQueue         string        `json:"EffectQueue"`
	ControlQueue        string        `json:"ControlQueue"`
	ExecutionBudget     time.Duration `json:"ExecutionBudget"`
	ControlBudget       time.Duration `json:"ControlBudget"`
}

// DeliveryBinding supplies the delivery coordinates for an invocation reference.
type DeliveryBinding struct {
	Namespace     string          `json:"Namespace"`
	WorkflowQueue string          `json:"WorkflowQueue"`
	WorkflowID    string          `json:"WorkflowID"`
	Reference     EngineReference `json:"Reference"`
}

// RuntimeSequenceReference binds an ordered runtime run to its worker.
type RuntimeSequenceReference struct {
	SchemaVersion, EngineID, Kind, ExecutionID, ScopeID, RequestDigest, WorkerID, StateQueue string
	ActivityBudget, PollInterval                                                             time.Duration
}

// Dispatcher transports stable references. Adapter owns bounded local calls.
type Dispatcher interface {
	WorkerIdentity() string
	Binding(request binding.BackendOperationRequestV1) (DeliveryBinding, error)
	Submit(ctx context.Context, request binding.BackendOperationRequestV1) (string, error)
	SubmitRuntime(ctx context.Context, reference RuntimeSequenceReference) (string, error)
	DeliverControl(ctx context.Context, request binding.BackendOperationRequestV1, control binding.BackendOperationControlV1) error
	Close() error
}

// InvocationGrant carries the authorized request and its remaining time.
type InvocationGrant struct {
	Request         binding.BackendOperationRequestV1
	RemainingBudget time.Duration
}

// ControlDeliveryGrant carries the authorized control and its remaining time.
type ControlDeliveryGrant struct {
	Control         binding.BackendOperationControlV1
	RemainingBudget time.Duration
}

// WorkerAuthority gives effect and control workers separate scoped grants.
// The runtime retains snapshot writes, ledger writes and store credentials.
type WorkerAuthority interface {
	Request(ctx context.Context, reference EngineReference) (binding.BackendOperationRequestV1, error)
	Claim(ctx context.Context, reference EngineReference, capabilities binding.BackendOperationCapabilitiesV1, response binding.BackendOperationResponseV1) (InvocationGrant, error)
	Observation(ctx context.Context, reference EngineReference) (ControlDeliveryGrant, error)
	ClaimControl(ctx context.Context, reference EngineReference, controlID string) (ControlDeliveryGrant, error)
	Publish(ctx context.Context, reference EngineReference, response binding.BackendOperationResponseV1) (binding.OperationStatusV1, error)
	Indeterminate(ctx context.Context, reference EngineReference) (binding.OperationStatusV1, error)
	AdvanceRuntime(ctx context.Context, reference RuntimeSequenceReference) (string, error)
}
