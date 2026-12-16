package conformance

import (
	"context"
	"slices"

	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

// CheckTemporal executes only the supplied finite shared-time scenario and advances.
// The embedding host supplies authority and owns disposal of the native target.
func (r *Runner) CheckTemporal(ctx context.Context, target Target, request TemporalRequest) (result portable.Case, err error) {
	result = portable.Case{Name: "participant-shared-time-scenario", Contract: "runtime-snapshot-v1", Valid: true, Passed: true, FiniteScope: "Only the supplied scenario, manifest and finite clock advances.", ExplicitNonClaims: []string{"native application fidelity", "continuous monitoring implementation", "unclaimed backend features"}, Limitations: []string{"Caller owns native target setup and cleanup; execution basis defaults to fixture-only."}}
	if err = canceled(ctx); err != nil {
		return result, err
	}
	scope := materializationProbeScope(target)
	plan, required, planErr := prepareTemporalPlan(ctx, target, request, scope)
	if planErr != nil {
		if canceled(ctx) != nil {
			return result, canceled(ctx)
		}
		return temporalFailed(result), nil
	}
	options := request.Runtime
	options.Scheduling, err = control.NewSchedulingBinding(plan.Model())
	if err != nil {
		return temporalFailed(result), nil
	}
	options.StochasticControls = slices.Clone(request.StochasticControls)
	runtimeOwner := &probeRuntimeOwner{scope: scope}
	defer closeTemporalRuntime(ctx, runtimeOwner, &result)
	plane, err := runtimeOwner.open(ctx, target, options)
	if err != nil {
		if refusal(err) {
			return temporalFailed(result), nil
		}
		return result, err
	}
	if scope != nil {
		request.Runtime.RunScope = "run:" + *scope.RunID
	}
	owner := &probeOwner{plane: plane}
	snapshot, ds, runErr := executeTemporal(ctx, owner, request, plan)
	if runErr != nil {
		if canceled(ctx) != nil {
			return result, canceled(ctx)
		}
		if refusal(runErr) {
			return temporalFailed(result), nil
		}
		return result, runErr
	}
	result.Diagnostics = append(result.Diagnostics, ds...)
	return r.temporalReport(result, snapshot, required)
}

func (r *Runner) temporalReport(result portable.Case, snapshot binding.RuntimeSnapshotV1, required map[string]bool) (portable.Case, error) {
	raw, err := admittedBytes(snapshot)
	if err != nil {
		return result, err
	}
	historyDS, err := r.checker.CheckContract("runtime-snapshot-v1", raw, nil)
	if err != nil {
		return result, err
	}
	result.Diagnostics = append(result.Diagnostics, historyDS...)
	assessments := temporalAssessments(snapshotDocument(snapshot))
	if !temporalGuaranteesHold(required, assessments) {
		result = temporalFailed(result)
	}
	refs := map[string]bool{}
	for _, assessment := range assessments {
		for _, proof := range objectRows(listValue(assessment, "evidence")) {
			for _, ref := range stringsOf(listValue(proof, keyEvidenceRefs)) {
				refs[ref] = true
			}
		}
	}
	for ref := range refs {
		result.EvidenceRefs = append(result.EvidenceRefs, ref)
	}
	slices.Sort(result.EvidenceRefs)
	result.Passed = !errorsPresent(result.Diagnostics)
	return result, nil
}
func temporalFailed(result portable.Case) portable.Case {
	appendFailure(&result, "conformance.participant-temporal-guarantee-failed", "participant.temporal")
	return result
}
func temporalRequired(model processor.RuntimeModel) map[string]bool {
	required := map[string]bool{}
	for _, value := range mapValue(model.Document(), "behavior_specifications") {
		behavior, ok := value.(map[string]any)
		if !ok {
			continue
		}
		for _, bound := range objectRows(listValue(mapValue(behavior, "autonomous_execution"), "temporal_bindings")) {
			if digest := stringValue(bound, "contract_digest"); digest != "" {
				required[digest] = true
			}
		}
	}
	return required
}
func temporalAssessments(snapshot map[string]any) []map[string]any {
	out := []map[string]any{}
	for _, value := range mapValue(snapshot, "participant_behavior_history") {
		events, _ := value.([]any)
		for _, event := range objectRows(events) {
			out = append(out, objectRows(listValue(event, "temporal_assessments"))...)
		}
	}
	return out
}
func temporalGuaranteesHold(required map[string]bool, assessments []map[string]any) bool {
	if len(required) == 0 {
		return false
	}
	observed := map[string]bool{}
	for _, assessment := range assessments {
		if assessment["status"] != "met" {
			return false
		}
		digest := stringValue(mapValue(mapValue(assessment, "context"), "binding"), "contract_digest")
		if !required[digest] {
			return false
		}
		observed[digest] = true
	}
	return len(observed) == len(required)
}
func executeTemporal(ctx context.Context, owner *probeOwner, request TemporalRequest, plan planning.ExecutionPlan) (binding.RuntimeSnapshotV1, []diagnostic.Diagnostic, error) {
	scope := request.Runtime.RunScope
	if scope == "" {
		scope = "run:default"
	}
	run, err := owner.plane.Run(ctx, request.Identity, scope)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, nil, err
	}
	if err = advanceTemporalPlan(ctx, run, request.Identity, plan); err != nil {
		return binding.RuntimeSnapshotV1{}, nil, err
	}
	service, err := control.SchedulingServiceFor(owner.plane)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, nil, err
	}
	for _, action := range []string{"initialize", "run-due"} {
		if err = applyTemporalScheduling(ctx, owner, service, request.Identity, action); err != nil {
			return binding.RuntimeSnapshotV1{}, nil, err
		}
	}
	clock, ok := owner.plane.(control.TimeControl)
	if !ok {
		return binding.RuntimeSnapshotV1{}, nil, invalid()
	}
	ds := []diagnostic.Diagnostic{}
	for _, advance := range request.Advances {
		applied, advanceErr := clock.ApplyTime(ctx, request.Identity, control.TimeRequest{Action: control.AdvanceTime, Clock: advance.Clock, Tick: advance.Ticks})
		if advanceErr != nil {
			return binding.RuntimeSnapshotV1{}, nil, advanceErr
		}
		for _, finding := range applied.Diagnostics {
			ds = append(ds, diagnostic.FromExtension(finding))
		}
		if !applied.Success {
			return applied.Snapshot, ds, invalid()
		}
	}
	snapshot, err := owner.plane.Snapshot(ctx, request.Identity)
	return snapshot.Snapshot, ds, err
}

func applyTemporalScheduling(ctx context.Context, owner *probeOwner, service control.SchedulingService, identity control.Identity, action string) error {
	receipt, err := service.ApplyScheduling(ctx, identity, control.SchedulingRequest{Action: action})
	if err != nil {
		return err
	}
	_, state, err := operationState(ctx, owner.plane, identity, receipt)
	if err != nil {
		return err
	}
	if state != stateSucceeded {
		return invalid()
	}
	return nil
}

func temporalProbePlan(ctx context.Context, target Target, request TemporalRequest, scope *planning.Scope) (planning.Result, error) {
	return planProbeScoped(ctx, target, request.Source, request.Envelope, scope)
}

//nolint:ireturn // Only an authentic planner result provides the execution plan.
func prepareTemporalPlan(ctx context.Context, target Target, request TemporalRequest, scope *planning.Scope) (planning.ExecutionPlan, map[string]bool, error) {
	planned, err := temporalProbePlan(ctx, target, request, scope)
	if err != nil || planned.Plan == nil {
		if canceled(ctx) != nil {
			return nil, nil, canceled(ctx)
		}
		return nil, nil, invalid()
	}
	required := temporalRequired(planned.Plan.Model())
	if len(required) == 0 || errorsPresent(planned.Diagnostics) {
		return nil, nil, invalid()
	}
	return planned.Plan, required, nil
}

func advanceTemporalPlan(ctx context.Context, run control.RunContext, identity control.Identity, plan planning.ExecutionPlan) error {
	complete := false
	for range 8 {
		progress, advanceErr := run.AdvancePlan(ctx, identity, plan, "temporal-conformance")
		if advanceErr != nil {
			return advanceErr
		}
		if progress.State != stateSucceeded && progress.State != "progress" {
			return invalid()
		}
		if progress.Phase >= 6 {
			complete = true
			break
		}
	}
	if !complete {
		return invalid()
	}
	return nil
}

func closeTemporalRuntime(ctx context.Context, runtimeOwner *probeRuntimeOwner, result *portable.Case) {
	if closeErr := runtimeOwner.close(ctx); closeErr != nil {
		appendFailure(result, "conformance.participant-clock-driver-stop-failed", "participant.temporal")
		result.CleanupVerified = new(false)
		result.ResidualState = []string{"Probe-owned runtime shutdown is unconfirmed."}
	}
}
