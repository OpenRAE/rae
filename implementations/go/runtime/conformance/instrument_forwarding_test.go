package conformance

import (
	"context"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

type boundaryOptionalParticipant struct {
	backend.ParticipantRuntime

	err error
}

func (p boundaryOptionalParticipant) AdmitAutonomousAction(context.Context, runtimecontract.ParticipantActionRequest, binding.RuntimeSnapshotV1) (runtimecontract.ParticipantActionApplyResult, error) {
	return runtimecontract.ParticipantActionApplyResult{}, p.err
}

//nolint:ireturn // Implements the declared backend action request protocol.
func (p boundaryOptionalParticipant) BindAutonomousAction(context.Context, backend.AutonomousActionBinding, binding.RuntimeSnapshotV1) (runtimecontract.ParticipantActionRequest, error) {
	return nil, p.err
}
func (p boundaryOptionalParticipant) ControlExecution(context.Context, binding.ParticipantExecutionControlV1, binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return runtimecontract.ApplyResult{}, p.err
}
func (p boundaryOptionalParticipant) ExecutionState(context.Context, string, binding.RuntimeSnapshotV1) (binding.ParticipantExecutionServiceStateV1, error) {
	return binding.ParticipantExecutionServiceStateV1{}, p.err
}
func (p boundaryOptionalParticipant) AdmitActionsConcurrently(context.Context, []runtimecontract.ParticipantActionRequest, binding.RuntimeSnapshotV1, int) ([]runtimecontract.ParticipantActionApplyResult, error) {
	return nil, p.err
}
func (p boundaryOptionalParticipant) ResetMany(context.Context, []runtimecontract.EpisodeResetRequest, binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return runtimecontract.ApplyResult{}, p.err
}
func (p boundaryOptionalParticipant) AttachInvocationToolActions(context.Context, backend.InvocationToolActionPort) error {
	return p.err
}
func (p boundaryOptionalParticipant) InvokeDelivery(context.Context, binding.ParticipantDeliveryInvocationContextV1, backend.DeliveryToolActionPort) (binding.ParticipantDeliveryInvocationOutcomeV1, error) {
	return binding.ParticipantDeliveryInvocationOutcomeV1{}, p.err
}

type boundaryOptionalProvisioner struct {
	backend.Provisioner

	err error
}

func (p boundaryOptionalProvisioner) Prepare(context.Context, binding.ProvisioningPlanV1, binding.RuntimeSnapshotV1) (runtimecontract.RealizationPreparation, error) {
	return runtimecontract.RealizationPreparation{}, p.err
}
func (p boundaryOptionalProvisioner) DomainProfileContext() binding.DomainProfileResolutionContextV1 {
	return binding.DomainProfileResolutionContextV1{}
}
func (p boundaryOptionalProvisioner) ValidateProfiles(context.Context, binding.ProvisioningPlanV1) ([]diagnostic.Diagnostic, error) {
	return nil, p.err
}
func (p boundaryOptionalProvisioner) RefreshInventory(context.Context, binding.ProvisioningPlanV1, binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return runtimecontract.ApplyResult{}, p.err
}
func (p boundaryOptionalProvisioner) PrepareAugmentation(context.Context, validation.Value, binding.RuntimeSnapshotV1) (binding.BackendAugmentationScopeV1, error) {
	return binding.BackendAugmentationScopeV1{}, p.err
}

type boundaryBridge struct{ err error }

func (p boundaryBridge) OperationCapabilities(context.Context) (binding.BackendOperationCapabilitiesV1, error) {
	return binding.BackendOperationCapabilitiesV1{}, p.err
}
func (p boundaryBridge) CheckOperation(context.Context, binding.BackendOperationRequestV1) (binding.BackendOperationResponseV1, error) {
	return binding.BackendOperationResponseV1{}, p.err
}
func (p boundaryBridge) StartOperation(context.Context, binding.BackendOperationRequestV1) (binding.BackendOperationResponseV1, error) {
	return binding.BackendOperationResponseV1{}, p.err
}
func (p boundaryBridge) ObserveOperation(context.Context, binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	return binding.BackendOperationResponseV1{}, p.err
}
func (p boundaryBridge) CancelOperation(context.Context, binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	return binding.BackendOperationResponseV1{}, p.err
}
func (p boundaryBridge) ReconcileOperation(context.Context, binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	return binding.BackendOperationResponseV1{}, p.err
}
func (p boundaryBridge) ExecutionBinding(context.Context) (binding.MixedBackendExecutionBindingV1, error) {
	return binding.MixedBackendExecutionBindingV1{}, p.err
}
func (p boundaryBridge) StageReports(context.Context, binding.BackendOperationControlV1) ([]binding.MixedBackendStageReportV1, error) {
	return nil, p.err
}

type boundaryReadbacks struct{ err error }

func (p boundaryReadbacks) Status(context.Context) (map[string]any, error) { return nil, p.err }
func (p boundaryReadbacks) Results(context.Context) (map[string]map[string]any, error) {
	return nil, p.err
}
func (p boundaryReadbacks) History(context.Context) (map[string][]map[string]any, error) {
	return nil, p.err
}
func (p boundaryReadbacks) Stop(context.Context, binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return runtimecontract.ApplyResult{}, p.err
}

type boundaryOrchestrator struct{ boundaryReadbacks }

func (p boundaryOrchestrator) Start(context.Context, binding.OrchestrationPlanV1, binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return runtimecontract.ApplyResult{}, p.err
}
func (p boundaryOrchestrator) DispatchStep(context.Context, binding.WorkflowStepDispatchV1) (binding.WorkflowStepResponseV1, error) {
	return binding.WorkflowStepResponseV1{}, p.err
}

type boundaryEvaluator struct{ boundaryReadbacks }

func (p boundaryEvaluator) Start(context.Context, binding.EvaluationPlanV1, binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return runtimecontract.ApplyResult{}, p.err
}

func TestInstrumentationBoundaryDelegatesWithoutInventingEffects(t *testing.T) {
	sentinel := errors.New("synthetic backend refusal")
	counts := newCounts()
	participant := instrumentParticipant(boundaryOptionalParticipant{err: sentinel}, counts)
	provisioner := instrumentProvisioner(boundaryOptionalProvisioner{err: sentinel}, counts)
	operations := instrumentOperations(boundaryBridge{err: sentinel}, counts)
	orchestrator := instrumentOrchestrator(boundaryOrchestrator{boundaryReadbacks{sentinel}}, counts)
	evaluator := instrumentEvaluator(boundaryEvaluator{boundaryReadbacks{sentinel}}, counts)
	ctx := t.Context()
	snapshot := binding.RuntimeSnapshotV1{}
	check := func(_ any, err error) {
		t.Helper()
		if !errors.Is(err, sentinel) {
			t.Fatal("instrumentation changed the delegate's refusal")
		}
	}
	autonomy := boundaryRole[backend.AutonomousParticipantRuntime](t, participant)
	check(autonomy.AdmitAutonomousAction(ctx, nil, snapshot))
	check(autonomy.BindAutonomousAction(ctx, backend.AutonomousActionBinding{}, snapshot))
	controlled := boundaryRole[backend.ControlledAutonomousParticipantRuntime](t, participant)
	check(controlled.ControlExecution(ctx, binding.ParticipantExecutionControlV1{}, snapshot))
	check(controlled.ExecutionState(ctx, "scope", snapshot))
	check(controlled.AdmitActionsConcurrently(ctx, nil, snapshot, 1))
	check(boundaryRole[backend.CoordinatedParticipantResetRuntime](t, participant).ResetMany(ctx, nil, snapshot))
	if err := boundaryRole[backend.InvocationToolParticipantRuntime](t, participant).AttachInvocationToolActions(ctx, nil); !errors.Is(err, sentinel) {
		t.Fatal("attachment refusal changed")
	}
	check(boundaryRole[backend.DeliveryInvocationParticipantRuntime](t, participant).InvokeDelivery(ctx, binding.ParticipantDeliveryInvocationContextV1{}, nil))
	check(boundaryRole[backend.PreparingProvisioner](t, provisioner).Prepare(ctx, binding.ProvisioningPlanV1{}, snapshot))
	profile := boundaryRole[backend.ProfilePreparingProvisioner](t, provisioner)
	_ = profile.DomainProfileContext()
	check(profile.ValidateProfiles(ctx, binding.ProvisioningPlanV1{}))
	check(boundaryRole[backend.InventoryReporter](t, provisioner).RefreshInventory(ctx, binding.ProvisioningPlanV1{}, snapshot))
	check(boundaryRole[backend.AugmentationPreparer](t, provisioner).PrepareAugmentation(ctx, validation.Value{}, snapshot))
	check(operations.OperationCapabilities(ctx))
	check(operations.CheckOperation(ctx, binding.BackendOperationRequestV1{}))
	check(operations.StartOperation(ctx, binding.BackendOperationRequestV1{}))
	check(operations.ObserveOperation(ctx, binding.BackendOperationControlV1{}))
	check(operations.CancelOperation(ctx, binding.BackendOperationControlV1{}))
	check(operations.ReconcileOperation(ctx, binding.BackendOperationControlV1{}))
	bridge := boundaryRole[backend.MixedBridge](t, operations)
	check(bridge.ExecutionBinding(ctx))
	check(bridge.StageReports(ctx, binding.BackendOperationControlV1{}))
	check(orchestrator.Start(ctx, binding.OrchestrationPlanV1{}, snapshot))
	check(orchestrator.DispatchStep(ctx, binding.WorkflowStepDispatchV1{}))
	check(orchestrator.Status(ctx))
	check(orchestrator.Results(ctx))
	check(orchestrator.History(ctx))
	check(orchestrator.Stop(ctx, snapshot))
	check(evaluator.Start(ctx, binding.EvaluationPlanV1{}, snapshot))
	check(evaluator.Status(ctx))
	check(evaluator.Results(ctx))
	check(evaluator.History(ctx))
	check(evaluator.Stop(ctx, snapshot))
	for _, name := range []string{"participant_runtime.admit_autonomous_action", "participant_runtime.bind_autonomous_action", "participant_runtime.control_execution", "participant_runtime.admit_actions_concurrently", "participant_runtime.reset_many", "participant_runtime.attach_invocation_tool_actions", "participant_runtime.invoke_delivery", "provisioner.prepare", "provisioner.refresh_inventory", "provisioner.prepare_augmentation", "operation_provider.start_operation", "operation_provider.cancel_operation", "orchestrator.start", "orchestrator.dispatch_step", "orchestrator.stop", "evaluator.start", "evaluator.stop"} {
		if counts.snapshot()[name] != 1 {
			t.Fatalf("effect count %s = %d", name, counts.snapshot()[name])
		}
	}
	if len(counts.snapshot()) != 17 {
		t.Fatal("read-only or inspection methods acquired effect evidence")
	}
}

//nolint:ireturn // The test checks the declared protocol through its exact interface.
func boundaryRole[T any](tb testing.TB, input any) T {
	tb.Helper()
	role, ok := input.(T)
	if !ok {
		tb.Fatalf("instrumentation lost role %T", new(T))
	}
	return role
}
