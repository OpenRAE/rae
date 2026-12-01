// Package result admits backend proposals at the runtime boundary.
package result

import (
	"context"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor"
)

// Context supplies the authoritative request, predecessor and validation facts for a backend result.
type Context struct {
	Validator                *admission.Validator
	Operation                binding.OperationStatusV1
	Request                  binding.BackendOperationRequestV1
	ControlRequest           *binding.BackendOperationControlV1
	InstalledCapabilities    binding.BackendOperationCapabilitiesV1
	Snapshot                 binding.RuntimeSnapshotV1
	TargetScope, RunScope    string
	Predecessor              binding.RuntimeSnapshotV1
	OutcomeModel             processor.RuntimeModel
	Crossing                 admission.CrossingContext
	InformationState         admission.InformationStateContext
	Control                  admission.ControlOccurrenceContext
	Flow                     admission.FlowControlContext
	Mixed                    admission.MixedCompositionContext
	Materialization          admission.MaterializationExecutionContext
	MaterializationInventory admission.MaterializationInventoryContext
	Evidence                 EvidenceResolver
}

// EvidenceResolver checks backend effect evidence and resolves the corresponding runtime result.
type EvidenceResolver interface {
	ValidateEffects(ctx context.Context, request binding.BackendOperationRequestV1, response binding.BackendOperationResponseV1) (bool, error)
	ResolveResult(ctx context.Context, request binding.BackendOperationRequestV1, response binding.BackendOperationResponseV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error)
}

// WorkflowStepEvidenceResolver reads the response artifact of a supervised workflow step.
// The runtime verifies the artifact against the invocation and dispatch.
type WorkflowStepEvidenceResolver interface {
	ResolveWorkflowStep(ctx context.Context, request binding.BackendOperationRequestV1, response binding.BackendOperationResponseV1) (binding.WorkflowStepResponseV1, error)
}
