package conformance

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/backend"
	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

// ProfileForManifest infers the nearest declared runtime capability profile.
func ProfileForManifest(manifest backend.Manifest) string {
	capabilities := mapValue(document(manifest), "capabilities")
	if capabilities["orchestrator"] != nil {
		if capabilities["evaluator"] != nil {
			if capabilities["participant_runtime"] != nil {
				return profileFullControlPlane
			}
			return profileOrchestrationEvaluation
		}
		return "orchestration-capable"
	}
	return profileProvisioningOnly
}

// CheckTarget checks the published fixtures and drives the selected disposable target.
func (r *Runner) CheckTarget(ctx context.Context, target Target, options TargetOptions) (portable.Report, error) {
	if err := canceled(ctx); err != nil {
		return portable.Report{}, err
	}
	profile := options.Profile
	if profile == "" {
		profile = ProfileForManifest(target.Manifest)
	}
	report, err := r.checker.CheckFixtures(portable.Fixtures{Profile: profile, Fixtures: options.Fixtures, Profiles: options.Profiles})
	if err != nil {
		return portable.Report{}, err
	}
	identity, _ := target.Manifest.Identity.Value()
	report.SubjectName, _ = identity.Name.Value()
	report.SubjectVersion, _ = identity.Version.Value()
	if slices.ContainsFunc(report.Diagnostics, func(d diagnostic.Diagnostic) bool { return d.Code == "conformance.profile-load-failed" }) {
		return report, nil
	}
	if !slices.Contains([]string{profileProvisioningOnly, "orchestration-capable", profileOrchestrationEvaluation, profileFullControlPlane}, profile) {
		report.Passed = false
		report.Diagnostics = append(report.Diagnostics, failed("conformance.profile-runtime-surface-unknown", profile))
		report.Claim = portable.BoundedClaim(profile, report.Cases, portable.ClaimScope{Left: "backend-target:" + targetName(target)})
		return report, nil
	}
	targetDeclarationGaps(&report, target, profile)
	cases, model, err := r.targetCases(ctx, target, profile, options)
	if err != nil {
		return portable.Report{}, err
	}

	additional, realized, err := r.targetFamilies(ctx, target, profile, model, options)
	if err != nil {
		return portable.Report{}, err
	}
	report.Cases = append(report.Cases, additional...)
	report.Cases = append(report.Cases, cases...)
	report.Cases = append(report.Cases, realized.cases...)
	report.ProbeSetDigest = realized.probeSet
	for _, c := range additional {
		if c.Name == "participant-episode-structure" {
			report.Diagnostics = append(report.Diagnostics, c.Diagnostics...)
		}
	}

	return r.finalizeTargetReport(report, target, realized)
}

func surfaceGaps(profile string, target Target) []string {
	var gaps []string
	if profile != profileProvisioningOnly && target.Components.Orchestrator == nil {
		gaps = append(gaps, "orchestrator")
	}
	if (profile == profileOrchestrationEvaluation || profile == profileFullControlPlane) && target.Components.Evaluator == nil {
		gaps = append(gaps, "evaluator")
	}
	if profile == profileFullControlPlane && target.Components.Participant == nil {
		gaps = append(gaps, "participant_runtime")
	}
	return gaps
}
func episodeNotApplicable() portable.Case {
	return portable.Case{Name: "participant-episode-structure", Contract: "participant-episode-history-event-stream-v1", Valid: true, Outcome: portable.OutcomeNotApplicable, FiniteScope: "No compiled authored episode policy and matching target episode capability were selected.", Limitations: []string{"Recorded history inspection does not establish native policy enforcement or condition evaluation."}}
}

const defaultSource = "name: conformance\nnodes:\n  vm:\n    type: compute\n    resources: {ram: 1 gib, cpu: 1}\n    conditions: {health: ops}\n    roles: {ops: operator}\nconditions:\n  health: {proposition: health-state, command: /bin/true, interval: 15}\nentities:\n  blue: {role: blue}\npropositions:\n  health-state:\n    description: The conformance VM is declared in the admitted scenario.\n    subjects: [nodes.vm]\n    basis: declared_state\n    predicate: {kind: presence, property: node, semantic_ref: 'urn:raes:declared-property:node', operator: exists}\nassertions:\n  health: {proposition: health-state, role: postcondition}\nobjectives:\n  validate: {owner: blue, success: {assertions: [health]}}\nworkflows:\n  response:\n    start: run\n    steps:\n      run: {type: objective, objective: validate, on_success: finish}\n      finish: {type: end}\n"

func planProbe(ctx context.Context, target Target, source []byte, envelope *binding.RealizationEnvelopeV1) (planning.Result, error) {
	return planProbeScoped(ctx, target, source, envelope, nil)
}
func planProbeScoped(ctx context.Context, target Target, source []byte, envelope *binding.RealizationEnvelopeV1, scope *planning.Scope) (planning.Result, error) {
	if source == nil {
		source = []byte(defaultSource)
	}
	scenario, err := sdl.ParseWithContext(ctx, source, sdl.DefaultParseOptions())
	if err != nil {
		return planning.Result{}, err
	}
	compilation, err := processor.Compile(scenario, nil)
	if err != nil {
		return planning.Result{}, err
	}
	return planning.PlanWithManifest(compilation, target.Manifest, planning.Options{RealizationEnvelope: envelope, Scope: scope})
}

//nolint:ireturn // The planning owner supplies an authentic compiled model.
func (r *Runner) targetCases(ctx context.Context, target Target, profile string, options TargetOptions) ([]portable.Case, processor.RuntimeModel, error) {
	raw, err := admittedBytes(target.Manifest)
	if err != nil {
		return []portable.Case{makeCase("target-manifest", manifestContract, []diagnostic.Diagnostic{failed("conformance.target-manifest-invalid", targetName(target))})}, nil, nil //nolint:nilerr // Manifest admission failure is recorded in the target case.
	}
	ds, err := r.checker.CheckContract(manifestContract, raw, nil)
	if err != nil {
		return nil, nil, err
	}
	cases := append([]portable.Case{}, makeCase("target-manifest", manifestContract, ds))
	if errorsPresent(ds) {
		return cases, nil, nil
	}
	scope := materializationProbeScope(target)
	plan, err := planProbeScoped(ctx, target, options.ReferenceSource, options.Envelope, scope)
	if err == nil && plan.Plan != nil && profile == profileProvisioningOnly {
		plan, err = planning.ProvisioningOnly(plan.Plan)
	}
	if err != nil || plan.Plan == nil || errorsPresent(plan.Diagnostics) {
		cases = append(cases, portable.Case{Name: "target-provisioning", Contract: "provisioning-plan-v1", Valid: false, Diagnostics: []diagnostic.Diagnostic{failed("conformance.provisioning-failed", "runtime.control-plane.provisioning")}})
		return cases, nil, nil //nolint:nilerr // Planning refusal is recorded in the provisioning case.
	}
	model := plan.Plan.Model()
	_, err = admitProbeTarget(target, target.Components)
	if err != nil {
		cases = append(cases, makeCase("target-provisioning", "operation-status-v1", []diagnostic.Diagnostic{failed("conformance.provisioning-failed", "runtime.control-plane.provisioning")}))
		return cases, model, nil //nolint:nilerr // Target admission refusal is recorded in the provisioning case.
	}
	runtimeCases, err := r.targetRuntimeCases(ctx, target, profile, options, scope, plan.Plan)
	return append(cases, runtimeCases...), model, err
}

func (r *Runner) targetFamilies(ctx context.Context, target Target, profile string, model processor.RuntimeModel, options TargetOptions) ([]portable.Case, realizationRun, error) {
	if options.EpisodeModel != nil {
		model = options.EpisodeModel
	}
	episode, err := r.episodeCase(target, model, options.EpisodeSnapshot)
	if err != nil {
		return nil, realizationRun{}, err
	}
	cases := []portable.Case{episode}
	features, err := r.featureCases(target, profile)
	if err != nil {
		return nil, realizationRun{}, err
	}
	cases = append(cases, features...)
	policy, err := r.policyCases(ctx, target, profile, options.Policy)
	if err != nil {
		return nil, realizationRun{}, err
	}
	cases = append(cases, policy...)
	basis := options.Basis
	if basis == "" {
		basis = portable.HermeticLive
	}
	opacity, err := r.opacityCases(ctx, target, options.Opacity, basis)
	if err != nil {
		return nil, realizationRun{}, err
	}
	cases = append(cases, opacity...)
	if options.Modular != nil || options.ModularSelection != nil {
		selection := ModularSelection{}
		if options.ModularSelection != nil {
			selection = *options.ModularSelection
		}
		modular, checkErr := r.CheckModular(ctx, target, options.Modular, selection)
		if checkErr != nil {
			return nil, realizationRun{}, checkErr
		}
		cases = append(cases, modular.Cases...)
		if len(modular.Diagnostics) > 0 {
			cases = append(cases, makeCase("modular-control-harness", controlEvaluationContract, modular.Diagnostics))
		}
	}
	realized, err := r.realizationCases(ctx, target, options)
	return cases, realized, err
}

func (r *Runner) targetSnapshotCase(snapshot binding.RuntimeSnapshotV1, materializationRequired bool) (portable.Case, error) {
	snapshotRaw, err := json.Marshal(snapshot)
	if err != nil {
		return portable.Case{}, err
	}
	snapshotDS, err := r.checker.CheckContract("runtime-snapshot-v1", snapshotRaw, nil)
	if err != nil {
		return portable.Case{}, err
	}
	mutated := false
	for _, entry := range mapValue(snapshotDocument(snapshot), "entries") {
		if value, ok := entry.(map[string]any); ok && value["domain"] == "provisioning" {
			mutated = true
		}
	}
	if !mutated {
		snapshotDS = append(snapshotDS, failed("conformance.snapshot-not-mutated", "runtime.snapshot.entries"))
	}
	attestations, _ := snapshot.MaterializationAttestations.Value()
	if materializationRequired && len(attestations) == 0 {
		snapshotDS = append(snapshotDS, failed("conformance.materialization-not-archived", "runtime.snapshot.materialization_attestations"))
	}
	return makeCase("target-snapshot", "runtime-snapshot-v1", snapshotDS), nil
}

func targetDeclarationGaps(report *portable.Report, target Target, profile string) {
	versions, _ := target.Manifest.SupportedContractVersions.Value()
	for contract := range report.ContractVersions {
		if !slices.Contains(versions, contract) {
			report.ContractGaps = append(report.ContractGaps, contract)
		}
	}
	slices.Sort(report.ContractGaps)
	if len(report.ContractGaps) > 0 {
		report.Diagnostics = append(report.Diagnostics, failed("conformance.unsupported-contract-declaration", targetName(target)))
	}
	gaps := surfaceGaps(profile, target)
	report.CapabilityGaps = append(report.CapabilityGaps, gaps...)
	if len(gaps) > 0 {
		report.Diagnostics = append(report.Diagnostics, failed("conformance.unsupported-surface", targetName(target)))
	}
}

func (r *Runner) finalizeTargetReport(report portable.Report, target Target, realized realizationRun) (portable.Report, error) {
	report.RequiredCaseRefs = nil
	for _, c := range report.Cases {
		report.RequiredCaseRefs = append(report.RequiredCaseRefs, "conformance-case:"+c.Contract+":"+c.Name)
	}
	report.Passed = report.Passed && len(report.ContractGaps) == 0 && len(report.CapabilityGaps) == 0
	for _, c := range report.Cases {
		report.Passed = report.Passed && (c.Passed || c.Outcome == portable.OutcomeNotApplicable)
	}

	report.Passed = report.Passed && !errorsPresent(report.Diagnostics)
	report.NativeConformance = report.Passed && realized.native
	left := "backend-target:" + targetName(target)
	if realized.targetBinding != "" {
		left = realized.targetBinding
	}
	report.Claim = portable.BoundedClaim(report.Profile, report.Cases, portable.ClaimScope{Left: left})
	return report, r.checker.ValidateReport(report)
}
