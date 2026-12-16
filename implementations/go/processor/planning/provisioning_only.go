package planning

import (
	"maps"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

// ProvisioningOnly retains provisioning authority and excludes the other phases.
// The native input remains unchanged; callers cannot supply replacement facts.
func ProvisioningOnly(plan ExecutionPlan) (Result, error) {
	native, ok := plan.(*executionPlan)
	if !ok || native == nil {
		return Result{}, invalidPlan()
	}
	projected := *native
	projected.context = copyContext(native.context)
	projected.operations = maps.Clone(native.operations)
	projected.operations[termOrchestration] = []planOperation{}
	projected.operations[termEvaluation] = []planOperation{}
	projected.resources = map[string]plannedResource{}
	for address, resource := range native.resources {
		if resource.facts.Domain == termProvisioning {
			projected.resources[address] = resource
		}
	}
	projected.diagnostics = []diagnostic.Diagnostic{}
	for _, finding := range native.diagnostics {
		if finding.Domain != termOrchestration && finding.Domain != termEvaluation {
			projected.diagnostics = append(projected.diagnostics, finding)
		}
	}
	projected.diagnostics = copyDiagnostics(projected.diagnostics)
	empty := map[string]any{"operations": []any{}, "diagnostics": []any{}, "startup_order": []string{}, "observation_demands": []any{}}
	if err := emitPhase("orchestration-plan-v1", empty, &projected.orchestration); err != nil {
		return Result{}, err
	}
	if err := emitPhase("evaluation-plan-v1", empty, &projected.evaluation); err != nil {
		return Result{}, err
	}
	return Result{Plan: &projected, Resources: map[string]int{termProvisioning: len(projected.resources)}, Diagnostics: copyDiagnostics(projected.diagnostics)}, nil
}
