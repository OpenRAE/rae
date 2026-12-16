package conformance

import (
	"context"
	"errors"
	"fmt"

	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

func (r *Runner) targetRuntimeCases(ctx context.Context, target Target, profile string, options TargetOptions, scope *planning.Scope, plan planning.ExecutionPlan) (cases []portable.Case, err error) {
	runtimeOwner := &probeRuntimeOwner{scope: scope}
	defer func() { err = errors.Join(err, runtimeOwner.close(ctx)) }()
	initial, err := targetExecutionSeed(target)
	if err != nil {
		return nil, err
	}
	plane, err := runtimeOwner.openSeeded(ctx, target, options.Runtime, initial)
	if err != nil {
		return nil, err
	}
	registered, err := plane.RegisterPlannerProducedPlan(ctx, plan)
	if err != nil {
		return nil, fmt.Errorf("register target probe: %w", err)
	}
	provisioning, err := targetProvisioning(ctx, plane, options.Identity, registered)
	if err != nil {
		return nil, err
	}
	cases = append(cases, provisioning)
	if provisioning.Passed && profile != profileProvisioningOnly {
		additional, driveErr := r.targetRuntimeSurfaces(ctx, target, plane, options.Identity, registered)
		if driveErr != nil {
			return cases, driveErr
		}
		cases = append(cases, additional...)
	}
	snapshot, err := plane.Snapshot(ctx, options.Identity)
	if err != nil {
		return nil, err
	}
	snapshotCase, err := r.targetSnapshotCase(snapshot.Snapshot, scope != nil)
	if err != nil {
		return nil, err
	}
	cases = append(cases, snapshotCase)
	if err = closeProbe(ctx, plane); err != nil {
		return cases, err
	}
	isolated, err := isolatedExecutionControls(ctx, target, runtimeOwner, snapshot.Snapshot, options)
	if err != nil {
		return cases, err
	}
	cases = append(cases, isolated...)

	applyTargetBasis(cases, options.Basis)
	return cases, nil
}
func targetProvisioning(ctx context.Context, plane control.ControlPlane, identity control.Identity, registered control.RegisteredPlan) (portable.Case, error) {
	command, err := control.PlanCommand(registered, control.Provisioning, false)
	if err != nil {
		return portable.Case{}, err
	}
	receipt, err := plane.Submit(ctx, identity, control.Request{Command: command})
	if err != nil {
		return portable.Case{}, fmt.Errorf("submit target probe: %w", err)
	}
	operationID, _ := receipt.OperationId.Value()
	status, err := plane.Operation(ctx, identity, operationID)
	if err != nil {
		return portable.Case{}, err
	}
	statusDoc := document(status)
	var provisioning []diagnostic.Diagnostic
	if stringValue(statusDoc, "state") != stateSucceeded {
		provisioning = append(provisioning, failed("conformance.provisioning-failed", "runtime.control-plane.provisioning"))
	} else if len(listValue(statusDoc, "changed_addresses")) == 0 {
		provisioning = append(provisioning, failed("conformance.provisioning-empty", "runtime.control-plane.provisioning"))
	}
	return makeCase("target-provisioning", "operation-status-v1", provisioning), nil
}
func (r *Runner) targetRuntimeSurfaces(ctx context.Context, target Target, plane control.ControlPlane, identity control.Identity, registered control.RegisteredPlan) ([]portable.Case, error) {
	var cases []portable.Case
	for _, phase := range []struct {
		present bool
		phase   control.PlanPhase
	}{{target.Components.Orchestrator != nil, control.Orchestration}, {target.Components.Evaluator != nil, control.Evaluation}} {
		if !phase.present {
			continue
		}
		if err := driveTargetPhase(ctx, plane, identity, registered, phase.phase); err != nil {
			cases = append(cases, makeCase("target-"+string(phase.phase), "operation-status-v1", []diagnostic.Diagnostic{failed("conformance.target-runtime-failed", "runtime.control-plane."+string(phase.phase))}))
		}
	}
	if target.Components.Participant == nil {
		return cases, nil
	}
	lifecycle, err := r.targetLifecycle(ctx, plane, identity)
	if err != nil {
		return cases, err
	}
	cases = append(cases, lifecycle...)
	autonomous, err := driveParticipantExecution(ctx, target, plane, identity)
	return append(cases, autonomous...), err
}

func targetExecutionSeed(target Target) (*binding.RuntimeSnapshotV1, error) {
	if participantCapability(target)["supports_autonomous_execution"] != true {
		return nil, nil //nolint:nilnil // No fixture is needed for an unclaimed surface.
	}
	snapshot, err := participantExecutionSnapshot(target)
	if err != nil {
		return nil, err
	}
	return &snapshot, nil
}
func applyTargetBasis(cases []portable.Case, basis portable.ExecutionBasis) {
	if basis == "" {
		basis = portable.HermeticLive
	}
	for i := range cases {
		if cases[i].Basis == "" {
			cases[i].Basis = basis
		}
	}
}
