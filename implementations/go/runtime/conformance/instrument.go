package conformance

import (
	"context"
	"maps"
	"sync"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

type callCounts struct {
	includeReads bool
	mu           sync.Mutex
	calls        map[string]int
	order        []string
}

func newCounts() *callCounts { return &callCounts{calls: map[string]int{}} }
func (c *callCounts) add(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls[name]++
	c.order = append(c.order, name)
}
func (c *callCounts) snapshot() map[string]int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return maps.Clone(c.calls)
}
func (c *callCounts) addRead(name string) {
	if c.includeReads {
		c.add(name)
	}
}
func (c *callCounts) clear() { c.mu.Lock(); defer c.mu.Unlock(); clear(c.calls); c.order = nil }

type provisionerCounter struct {
	inner  backend.Provisioner
	counts *callCounts
}

func (c *provisionerCounter) Validate(ctx context.Context, plan binding.ProvisioningPlanV1) ([]diagnostic.Diagnostic, error) {
	return c.inner.Validate(ctx, plan)
}
func (c *provisionerCounter) Apply(ctx context.Context, plan binding.ProvisioningPlanV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	c.counts.add("provisioner.apply")
	return c.inner.Apply(ctx, plan, snapshot)
}

type preparerMethods interface {
	Prepare(ctx context.Context, plan binding.ProvisioningPlanV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.RealizationPreparation, error)
}
type preparerCounter struct {
	inner  backend.PreparingProvisioner
	counts *callCounts
}

func (c *preparerCounter) Prepare(ctx context.Context, plan binding.ProvisioningPlanV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.RealizationPreparation, error) {
	c.counts.add("provisioner.prepare")
	return c.inner.Prepare(ctx, plan, snapshot)
}

type profilePreparerMethods interface {
	DomainProfileContext() binding.DomainProfileResolutionContextV1
	ValidateProfiles(ctx context.Context, plan binding.ProvisioningPlanV1) ([]diagnostic.Diagnostic, error)
}
type profilePreparerCounter struct {
	inner  backend.ProfilePreparingProvisioner
	counts *callCounts
}

func (c *profilePreparerCounter) DomainProfileContext() binding.DomainProfileResolutionContextV1 {
	return c.inner.DomainProfileContext()
}
func (c *profilePreparerCounter) ValidateProfiles(ctx context.Context, plan binding.ProvisioningPlanV1) ([]diagnostic.Diagnostic, error) {
	return c.inner.ValidateProfiles(ctx, plan)
}

type inventoryMethods interface {
	RefreshInventory(ctx context.Context, plan binding.ProvisioningPlanV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error)
}
type inventoryCounter struct {
	inner  backend.InventoryReporter
	counts *callCounts
}

func (c *inventoryCounter) RefreshInventory(ctx context.Context, plan binding.ProvisioningPlanV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	c.counts.add("provisioner.refresh_inventory")
	return c.inner.RefreshInventory(ctx, plan, snapshot)
}

type augmentationMethods interface {
	PrepareAugmentation(ctx context.Context, plan validation.Value, snapshot binding.RuntimeSnapshotV1) (binding.BackendAugmentationScopeV1, error)
}
type augmentationCounter struct {
	prefix string
	inner  backend.AugmentationPreparer
	counts *callCounts
}

func (c *augmentationCounter) PrepareAugmentation(ctx context.Context, plan validation.Value, snapshot binding.RuntimeSnapshotV1) (binding.BackendAugmentationScopeV1, error) {
	c.counts.add(c.prefix + ".prepare_augmentation")
	return c.inner.PrepareAugmentation(ctx, plan, snapshot)
}

type participantCounter struct {
	inner  backend.ParticipantRuntime
	counts *callCounts
}

func (c *participantCounter) Initialize(ctx context.Context, request runtimecontract.EpisodeInitializeRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	c.counts.add("participant_runtime.initialize")
	return c.inner.Initialize(ctx, request, snapshot)
}
func (c *participantCounter) Reset(ctx context.Context, request runtimecontract.EpisodeResetRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	c.counts.add("participant_runtime.reset")
	return c.inner.Reset(ctx, request, snapshot)
}
func (c *participantCounter) Restart(ctx context.Context, request runtimecontract.EpisodeRestartRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	c.counts.add("participant_runtime.restart")
	return c.inner.Restart(ctx, request, snapshot)
}
func (c *participantCounter) Terminate(ctx context.Context, request runtimecontract.EpisodeTerminateRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	c.counts.add("participant_runtime.terminate")
	return c.inner.Terminate(ctx, request, snapshot)
}
func (c *participantCounter) AdmitAction(ctx context.Context, request runtimecontract.ParticipantActionRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	c.counts.add("participant_runtime.admit_action")
	return c.inner.AdmitAction(ctx, request, snapshot)
}
func (c *participantCounter) Status(ctx context.Context) (map[string]any, error) {
	c.counts.addRead("participant_runtime.status")
	return c.inner.Status(ctx)
}
func (c *participantCounter) Results(ctx context.Context) (map[string]map[string]any, error) {
	c.counts.addRead("participant_runtime.results")
	return c.inner.Results(ctx)
}
func (c *participantCounter) History(ctx context.Context) (map[string][]map[string]any, error) {
	c.counts.addRead("participant_runtime.history")
	return c.inner.History(ctx)
}

type autonomyMethods interface {
	AdmitAutonomousAction(ctx context.Context, request runtimecontract.ParticipantActionRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ParticipantActionApplyResult, error)
	BindAutonomousAction(ctx context.Context, binding backend.AutonomousActionBinding, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ParticipantActionRequest, error)
}
type autonomyCounter struct {
	inner  backend.AutonomousParticipantRuntime
	counts *callCounts
}

func (c *autonomyCounter) AdmitAutonomousAction(ctx context.Context, request runtimecontract.ParticipantActionRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ParticipantActionApplyResult, error) {
	c.counts.add("participant_runtime.admit_autonomous_action")
	return c.inner.AdmitAutonomousAction(ctx, request, snapshot)
}

//nolint:ireturn // Preserve the approved backend role and optional methods.
func (c *autonomyCounter) BindAutonomousAction(ctx context.Context, binding backend.AutonomousActionBinding, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ParticipantActionRequest, error) {
	c.counts.add("participant_runtime.bind_autonomous_action")
	return c.inner.BindAutonomousAction(ctx, binding, snapshot)
}

type participantControlMethods interface {
	ControlExecution(ctx context.Context, control binding.ParticipantExecutionControlV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error)
	ExecutionState(ctx context.Context, target string, snapshot binding.RuntimeSnapshotV1) (binding.ParticipantExecutionServiceStateV1, error)
	AdmitActionsConcurrently(ctx context.Context, requests []runtimecontract.ParticipantActionRequest, snapshot binding.RuntimeSnapshotV1, concurrency int) ([]runtimecontract.ParticipantActionApplyResult, error)
}
type participantControlCounter struct {
	inner  backend.ControlledAutonomousParticipantRuntime
	counts *callCounts
}

func (c *participantControlCounter) ControlExecution(ctx context.Context, control binding.ParticipantExecutionControlV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	c.counts.add("participant_runtime.control_execution")
	return c.inner.ControlExecution(ctx, control, snapshot)
}
func (c *participantControlCounter) ExecutionState(ctx context.Context, target string, snapshot binding.RuntimeSnapshotV1) (binding.ParticipantExecutionServiceStateV1, error) {
	c.counts.addRead("participant_runtime.execution_state")
	return c.inner.ExecutionState(ctx, target, snapshot)
}
func (c *participantControlCounter) AdmitActionsConcurrently(ctx context.Context, requests []runtimecontract.ParticipantActionRequest, snapshot binding.RuntimeSnapshotV1, concurrency int) ([]runtimecontract.ParticipantActionApplyResult, error) {
	c.counts.add("participant_runtime.admit_actions_concurrently")
	return c.inner.AdmitActionsConcurrently(ctx, requests, snapshot, concurrency)
}

type resetManyMethods interface {
	ResetMany(ctx context.Context, requests []runtimecontract.EpisodeResetRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error)
}
type resetManyCounter struct {
	inner  backend.CoordinatedParticipantResetRuntime
	counts *callCounts
}

func (c *resetManyCounter) ResetMany(ctx context.Context, requests []runtimecontract.EpisodeResetRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	c.counts.add("participant_runtime.reset_many")
	return c.inner.ResetMany(ctx, requests, snapshot)
}

type toolAttachMethods interface {
	AttachInvocationToolActions(ctx context.Context, port backend.InvocationToolActionPort) error
}
type toolAttachCounter struct {
	inner  backend.InvocationToolParticipantRuntime
	counts *callCounts
}

func (c *toolAttachCounter) AttachInvocationToolActions(ctx context.Context, port backend.InvocationToolActionPort) error {
	c.counts.add("participant_runtime.attach_invocation_tool_actions")
	return c.inner.AttachInvocationToolActions(ctx, port)
}

type deliveryMethods interface {
	InvokeDelivery(ctx context.Context, invocation binding.ParticipantDeliveryInvocationContextV1, tools backend.DeliveryToolActionPort) (binding.ParticipantDeliveryInvocationOutcomeV1, error)
}
type deliveryCounter struct {
	inner  backend.DeliveryInvocationParticipantRuntime
	counts *callCounts
}

func (c *deliveryCounter) InvokeDelivery(ctx context.Context, invocation binding.ParticipantDeliveryInvocationContextV1, tools backend.DeliveryToolActionPort) (binding.ParticipantDeliveryInvocationOutcomeV1, error) {
	c.counts.add("participant_runtime.invoke_delivery")
	return c.inner.InvokeDelivery(ctx, invocation, tools)
}

type orchestratorCounter struct {
	inner  backend.Orchestrator
	counts *callCounts
}

func (c *orchestratorCounter) Start(ctx context.Context, plan binding.OrchestrationPlanV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	c.counts.add("orchestrator.start")
	return c.inner.Start(ctx, plan, snapshot)
}
func (c *orchestratorCounter) DispatchStep(ctx context.Context, request binding.WorkflowStepDispatchV1) (binding.WorkflowStepResponseV1, error) {
	c.counts.add("orchestrator.dispatch_step")
	return c.inner.DispatchStep(ctx, request)
}
func (c *orchestratorCounter) Status(ctx context.Context) (map[string]any, error) {
	return c.inner.Status(ctx)
}
func (c *orchestratorCounter) Results(ctx context.Context) (map[string]map[string]any, error) {
	return c.inner.Results(ctx)
}
func (c *orchestratorCounter) History(ctx context.Context) (map[string][]map[string]any, error) {
	return c.inner.History(ctx)
}
func (c *orchestratorCounter) Stop(ctx context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	c.counts.add("orchestrator.stop")
	return c.inner.Stop(ctx, snapshot)
}

type evaluatorCounter struct {
	inner  backend.Evaluator
	counts *callCounts
}

func (c *evaluatorCounter) Start(ctx context.Context, plan binding.EvaluationPlanV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	c.counts.add("evaluator.start")
	return c.inner.Start(ctx, plan, snapshot)
}
func (c *evaluatorCounter) Status(ctx context.Context) (map[string]any, error) {
	return c.inner.Status(ctx)
}
func (c *evaluatorCounter) Results(ctx context.Context) (map[string]map[string]any, error) {
	return c.inner.Results(ctx)
}
func (c *evaluatorCounter) History(ctx context.Context) (map[string][]map[string]any, error) {
	return c.inner.History(ctx)
}
func (c *evaluatorCounter) Stop(ctx context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	c.counts.add("evaluator.stop")
	return c.inner.Stop(ctx, snapshot)
}

type operationsCounter struct {
	inner  backend.OperationProvider
	counts *callCounts
}

func (c *operationsCounter) OperationCapabilities(ctx context.Context) (binding.BackendOperationCapabilitiesV1, error) {
	return c.inner.OperationCapabilities(ctx)
}
func (c *operationsCounter) CheckOperation(ctx context.Context, request binding.BackendOperationRequestV1) (binding.BackendOperationResponseV1, error) {
	return c.inner.CheckOperation(ctx, request)
}
func (c *operationsCounter) StartOperation(ctx context.Context, request binding.BackendOperationRequestV1) (binding.BackendOperationResponseV1, error) {
	c.counts.add("operation_provider.start_operation")
	return c.inner.StartOperation(ctx, request)
}
func (c *operationsCounter) ObserveOperation(ctx context.Context, control binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	return c.inner.ObserveOperation(ctx, control)
}
func (c *operationsCounter) CancelOperation(ctx context.Context, control binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	c.counts.add("operation_provider.cancel_operation")
	return c.inner.CancelOperation(ctx, control)
}
func (c *operationsCounter) ReconcileOperation(ctx context.Context, control binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	return c.inner.ReconcileOperation(ctx, control)
}

type bridgeMethods interface {
	ExecutionBinding(ctx context.Context) (binding.MixedBackendExecutionBindingV1, error)
	StageReports(ctx context.Context, control binding.BackendOperationControlV1) ([]binding.MixedBackendStageReportV1, error)
}
type bridgeCounter struct {
	inner  backend.MixedBridge
	counts *callCounts
}

func (c *bridgeCounter) ExecutionBinding(ctx context.Context) (binding.MixedBackendExecutionBindingV1, error) {
	return c.inner.ExecutionBinding(ctx)
}
func (c *bridgeCounter) StageReports(ctx context.Context, control binding.BackendOperationControlV1) ([]binding.MixedBackendStageReportV1, error) {
	return c.inner.StageReports(ctx, control)
}

//nolint:ireturn // Preserve the approved backend role and optional methods.
func instrumentParticipant(inner backend.ParticipantRuntime, counts *callCounts) backend.ParticipantRuntime {
	if inner == nil {
		return nil
	}
	base := &participantCounter{inner: inner, counts: counts}
	mask := 0
	o0, ok := inner.(backend.AutonomousParticipantRuntime)
	if ok {
		mask |= 1
	}
	o1, ok := inner.(backend.ControlledAutonomousParticipantRuntime)
	if ok {
		mask |= 2
	}
	o2, ok := inner.(backend.CoordinatedParticipantResetRuntime)
	if ok {
		mask |= 4
	}
	o3, ok := inner.(backend.InvocationToolParticipantRuntime)
	if ok {
		mask |= 8
	}
	o4, ok := inner.(backend.DeliveryInvocationParticipantRuntime)
	if ok {
		mask |= 16
	}
	switch mask {
	case 0:
		return struct{ backend.ParticipantRuntime }{base}
	case 1:
		return struct {
			backend.ParticipantRuntime
			autonomyMethods
		}{base, &autonomyCounter{inner: o0, counts: counts}}
	case 3:
		return struct {
			backend.ParticipantRuntime
			autonomyMethods
			participantControlMethods
		}{base, &autonomyCounter{inner: o0, counts: counts}, &participantControlCounter{inner: o1, counts: counts}}
	case 4:
		return struct {
			backend.ParticipantRuntime
			resetManyMethods
		}{base, &resetManyCounter{inner: o2, counts: counts}}
	case 5:
		return struct {
			backend.ParticipantRuntime
			autonomyMethods
			resetManyMethods
		}{base, &autonomyCounter{inner: o0, counts: counts}, &resetManyCounter{inner: o2, counts: counts}}
	case 7:
		return struct {
			backend.ParticipantRuntime
			autonomyMethods
			participantControlMethods
			resetManyMethods
		}{base, &autonomyCounter{inner: o0, counts: counts}, &participantControlCounter{inner: o1, counts: counts}, &resetManyCounter{inner: o2, counts: counts}}
	case 9:
		return struct {
			backend.ParticipantRuntime
			autonomyMethods
			toolAttachMethods
		}{base, &autonomyCounter{inner: o0, counts: counts}, &toolAttachCounter{inner: o3, counts: counts}}
	case 11:
		return struct {
			backend.ParticipantRuntime
			autonomyMethods
			participantControlMethods
			toolAttachMethods
		}{base, &autonomyCounter{inner: o0, counts: counts}, &participantControlCounter{inner: o1, counts: counts}, &toolAttachCounter{inner: o3, counts: counts}}
	case 13:
		return struct {
			backend.ParticipantRuntime
			autonomyMethods
			resetManyMethods
			toolAttachMethods
		}{base, &autonomyCounter{inner: o0, counts: counts}, &resetManyCounter{inner: o2, counts: counts}, &toolAttachCounter{inner: o3, counts: counts}}
	case 15:
		return struct {
			backend.ParticipantRuntime
			autonomyMethods
			participantControlMethods
			resetManyMethods
			toolAttachMethods
		}{base, &autonomyCounter{inner: o0, counts: counts}, &participantControlCounter{inner: o1, counts: counts}, &resetManyCounter{inner: o2, counts: counts}, &toolAttachCounter{inner: o3, counts: counts}}
	case 16:
		return struct {
			backend.ParticipantRuntime
			deliveryMethods
		}{base, &deliveryCounter{inner: o4, counts: counts}}
	case 17:
		return struct {
			backend.ParticipantRuntime
			autonomyMethods
			deliveryMethods
		}{base, &autonomyCounter{inner: o0, counts: counts}, &deliveryCounter{inner: o4, counts: counts}}
	case 19:
		return struct {
			backend.ParticipantRuntime
			autonomyMethods
			participantControlMethods
			deliveryMethods
		}{base, &autonomyCounter{inner: o0, counts: counts}, &participantControlCounter{inner: o1, counts: counts}, &deliveryCounter{inner: o4, counts: counts}}
	case 20:
		return struct {
			backend.ParticipantRuntime
			resetManyMethods
			deliveryMethods
		}{base, &resetManyCounter{inner: o2, counts: counts}, &deliveryCounter{inner: o4, counts: counts}}
	case 21:
		return struct {
			backend.ParticipantRuntime
			autonomyMethods
			resetManyMethods
			deliveryMethods
		}{base, &autonomyCounter{inner: o0, counts: counts}, &resetManyCounter{inner: o2, counts: counts}, &deliveryCounter{inner: o4, counts: counts}}
	case 23:
		return struct {
			backend.ParticipantRuntime
			autonomyMethods
			participantControlMethods
			resetManyMethods
			deliveryMethods
		}{base, &autonomyCounter{inner: o0, counts: counts}, &participantControlCounter{inner: o1, counts: counts}, &resetManyCounter{inner: o2, counts: counts}, &deliveryCounter{inner: o4, counts: counts}}
	case 25:
		return struct {
			backend.ParticipantRuntime
			autonomyMethods
			toolAttachMethods
			deliveryMethods
		}{base, &autonomyCounter{inner: o0, counts: counts}, &toolAttachCounter{inner: o3, counts: counts}, &deliveryCounter{inner: o4, counts: counts}}
	case 27:
		return struct {
			backend.ParticipantRuntime
			autonomyMethods
			participantControlMethods
			toolAttachMethods
			deliveryMethods
		}{base, &autonomyCounter{inner: o0, counts: counts}, &participantControlCounter{inner: o1, counts: counts}, &toolAttachCounter{inner: o3, counts: counts}, &deliveryCounter{inner: o4, counts: counts}}
	case 29:
		return struct {
			backend.ParticipantRuntime
			autonomyMethods
			resetManyMethods
			toolAttachMethods
			deliveryMethods
		}{base, &autonomyCounter{inner: o0, counts: counts}, &resetManyCounter{inner: o2, counts: counts}, &toolAttachCounter{inner: o3, counts: counts}, &deliveryCounter{inner: o4, counts: counts}}
	case 31:
		return struct {
			backend.ParticipantRuntime
			autonomyMethods
			participantControlMethods
			resetManyMethods
			toolAttachMethods
			deliveryMethods
		}{base, &autonomyCounter{inner: o0, counts: counts}, &participantControlCounter{inner: o1, counts: counts}, &resetManyCounter{inner: o2, counts: counts}, &toolAttachCounter{inner: o3, counts: counts}, &deliveryCounter{inner: o4, counts: counts}}
	}
	panic("conformance: impossible backend interface combination")
}

//nolint:ireturn // Preserve the approved backend role and optional methods.
func instrumentProvisioner(inner backend.Provisioner, counts *callCounts) backend.Provisioner {
	if inner == nil {
		return nil
	}
	base := &provisionerCounter{inner: inner, counts: counts}
	mask := 0
	o0, ok := inner.(backend.PreparingProvisioner)
	if ok {
		mask |= 1
	}
	o1, ok := inner.(backend.ProfilePreparingProvisioner)
	if ok {
		mask |= 2
	}
	o2, ok := inner.(backend.InventoryReporter)
	if ok {
		mask |= 4
	}
	o3, ok := inner.(backend.AugmentationPreparer)
	if ok {
		mask |= 8
	}
	switch mask {
	case 0:
		return struct{ backend.Provisioner }{base}
	case 1:
		return struct {
			backend.Provisioner
			preparerMethods
		}{base, &preparerCounter{inner: o0, counts: counts}}
	case 3:
		return struct {
			backend.Provisioner
			preparerMethods
			profilePreparerMethods
		}{base, &preparerCounter{inner: o0, counts: counts}, &profilePreparerCounter{inner: o1, counts: counts}}
	case 4:
		return struct {
			backend.Provisioner
			inventoryMethods
		}{base, &inventoryCounter{inner: o2, counts: counts}}
	case 5:
		return struct {
			backend.Provisioner
			preparerMethods
			inventoryMethods
		}{base, &preparerCounter{inner: o0, counts: counts}, &inventoryCounter{inner: o2, counts: counts}}
	case 7:
		return struct {
			backend.Provisioner
			preparerMethods
			profilePreparerMethods
			inventoryMethods
		}{base, &preparerCounter{inner: o0, counts: counts}, &profilePreparerCounter{inner: o1, counts: counts}, &inventoryCounter{inner: o2, counts: counts}}
	case 8:
		return struct {
			backend.Provisioner
			augmentationMethods
		}{base, &augmentationCounter{inner: o3, counts: counts, prefix: roleProvisioner}}
	case 9:
		return struct {
			backend.Provisioner
			preparerMethods
			augmentationMethods
		}{base, &preparerCounter{inner: o0, counts: counts}, &augmentationCounter{inner: o3, counts: counts, prefix: roleProvisioner}}
	case 11:
		return struct {
			backend.Provisioner
			preparerMethods
			profilePreparerMethods
			augmentationMethods
		}{base, &preparerCounter{inner: o0, counts: counts}, &profilePreparerCounter{inner: o1, counts: counts}, &augmentationCounter{inner: o3, counts: counts, prefix: roleProvisioner}}
	case 12:
		return struct {
			backend.Provisioner
			inventoryMethods
			augmentationMethods
		}{base, &inventoryCounter{inner: o2, counts: counts}, &augmentationCounter{inner: o3, counts: counts, prefix: roleProvisioner}}
	case 13:
		return struct {
			backend.Provisioner
			preparerMethods
			inventoryMethods
			augmentationMethods
		}{base, &preparerCounter{inner: o0, counts: counts}, &inventoryCounter{inner: o2, counts: counts}, &augmentationCounter{inner: o3, counts: counts, prefix: roleProvisioner}}
	case 15:
		return struct {
			backend.Provisioner
			preparerMethods
			profilePreparerMethods
			inventoryMethods
			augmentationMethods
		}{base, &preparerCounter{inner: o0, counts: counts}, &profilePreparerCounter{inner: o1, counts: counts}, &inventoryCounter{inner: o2, counts: counts}, &augmentationCounter{inner: o3, counts: counts, prefix: roleProvisioner}}
	}
	panic("conformance: impossible backend interface combination")
}

//nolint:ireturn // Preserve the approved backend role and optional methods.
func instrumentOrchestrator(inner backend.Orchestrator, counts *callCounts) backend.Orchestrator {
	if inner == nil {
		return nil
	}
	base := &orchestratorCounter{inner: inner, counts: counts}
	if extra, ok := inner.(backend.AugmentationPreparer); ok {
		return struct {
			backend.Orchestrator
			augmentationMethods
		}{base, &augmentationCounter{inner: extra, counts: counts, prefix: "orchestrator"}}
	}
	return base
}

//nolint:ireturn // Preserve the approved backend role and optional methods.
func instrumentEvaluator(inner backend.Evaluator, counts *callCounts) backend.Evaluator {
	if inner == nil {
		return nil
	}
	base := &evaluatorCounter{inner: inner, counts: counts}
	if extra, ok := inner.(backend.AugmentationPreparer); ok {
		return struct {
			backend.Evaluator
			augmentationMethods
		}{base, &augmentationCounter{inner: extra, counts: counts, prefix: "evaluator"}}
	}
	return base
}

//nolint:ireturn // Preserve the approved backend role and optional methods.
func instrumentOperations(inner backend.OperationProvider, counts *callCounts) backend.OperationProvider {
	if inner == nil {
		return nil
	}
	base := &operationsCounter{inner: inner, counts: counts}
	if extra, ok := inner.(backend.MixedBridge); ok {
		return struct {
			backend.OperationProvider
			bridgeMethods
		}{base, &bridgeCounter{inner: extra, counts: counts}}
	}
	return base
}
