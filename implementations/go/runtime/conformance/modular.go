package conformance

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"sync"

	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

const modularProfile = "modular-control-runtime/v2"

// ModularObligations returns a detached copy of the finite runtime obligation catalog.
func ModularObligations() []string {
	return []string{modularApplicableSubset, modularMandatoryCoverage, modularDependency, "optional-failure", modularSupportStrength, modularConflict, modularPermissiveInfluence, modularStrictDenial, "phase-decision", modularNonIFC, modularAuthority, modularStaleCut, "duplicate", episodeRestart, "trigger-bound", "final-sink", modularIntegrity, modularAuthoredRecovery}
}

var liveSchemas = sync.OnceValues(func() (*validation.Validator, error) { return validation.New(nil) }) //nolint:gochecknoglobals // Immutable governed schema owner.
var modularName = regexp.MustCompile(`^[a-z0-9][a-z0-9_.:-]{0,95}$`)                                    //nolint:gochecknoglobals // Immutable bounded identifier grammar.

func modularEffectKinds() ([]string, error) {
	owner, err := liveSchemas()
	if err != nil {
		return nil, err
	}
	raw, err := owner.Schema(controlEvaluationContract)
	if err != nil {
		return nil, err
	}
	var schema map[string]any
	if err = json.Unmarshal(raw, &schema); err != nil {
		return nil, err
	}
	defs := mapValue(schema, "$defs")
	effect := mapValue(defs, "ControlEffectRequestV2Model")
	mapping := mapValue(mapValue(mapValue(mapValue(effect, "properties"), "target"), "discriminator"), "mapping")
	if len(mapping) == 0 {
		return nil, invalid()
	}
	kinds := make([]string, 0, len(mapping))
	for key := range mapping {
		kinds = append(kinds, key)
	}
	slices.Sort(kinds)
	return kinds, nil
}
func modularRequired(selection ModularSelection, kinds []string) ([]string, error) {
	if selection.Obligations == nil {
		selection.Obligations = ModularObligations()
	}
	required := slices.Clone(selection.Obligations)
	for _, kind := range selection.EffectKinds {
		if !slices.Contains(kinds, kind) {
			return nil, invalid()
		}
		required = append(required, "effect:"+kind)
	}
	seen := map[string]bool{}
	for _, name := range required {
		if seen[name] || (!strings.HasPrefix(name, "effect:") && !slices.Contains(ModularObligations(), name)) {
			return nil, invalid()
		}
		seen[name] = true
	}
	if len(required) == 0 {
		return nil, invalid()
	}
	return required, nil
}
func validateModularCases(cases []ModularCase, required []string) error {
	if len(cases) > 256 {
		return invalid()
	}
	seen := map[string]bool{}
	for _, c := range cases {
		if !slices.Contains(required, c.Obligation) || !modularName.MatchString(c.Name) || seen[c.Name] || len(c.Steps) < 1 || len(c.Steps) > 256 {
			return invalid()
		}
		seen[c.Name] = true
		for _, count := range c.ExpectedCalls {
			if count < 0 {
				return invalid()
			}
		}
		for _, step := range c.Steps {
			if modularStepCount(step) != 1 {
				return invalid()
			}
		}
	}
	return nil
}
func modularLimitations() []string {
	return []string{"Finite cases cover only the selected obligation/effect subset and exact installed bindings.", "Harness inputs and independent observation sources are trusted installed operator code.", "Runtime conformance does not establish native backend realization or experimental claims."}
}
func modularNonClaims() []string {
	return []string{"No universal noninterference, backend equivalence, native resume or exactly-once external-effect guarantee.", "No coverage of excluded mechanisms, effects, stores, deployments or undeclared channels."}
}
func modularEvidence(obligation string, selection ModularSelection, kinds []string) *portable.ModularControlEvidence {
	excluded := []string{}
	for _, kind := range kinds {
		if !slices.Contains(selection.EffectKinds, kind) {
			excluded = append(excluded, kind)
		}
	}
	return &portable.ModularControlEvidence{Obligation: obligation, SelectedObligations: slices.Clone(selection.Obligations), ClaimedEffectKinds: slices.Clone(selection.EffectKinds), ExcludedEffectKinds: excluded, ArtifactDigests: map[string]string{}, ExpectedCalls: map[string]int{}, ActualCalls: map[string]int{}, OwnerOutcomes: map[string]string{}}
}
func missingModular(obligation string, selection ModularSelection, kinds []string) portable.Case {
	return portable.Case{Name: obligation, Contract: controlEvaluationContract, Valid: true, Outcome: portable.OutcomeUnsupported, ProbeKind: probeModularControl, ModularControl: modularEvidence(obligation, selection, kinds), Diagnostics: []diagnostic.Diagnostic{failed("conformance.modular-coverage-missing", obligation)}, Limitations: modularLimitations(), ExplicitNonClaims: modularNonClaims()}
}

// CheckModular drives the selected finite subset through authorized, durable runtime services.
// The result grants no native backend certification.
func (r *Runner) CheckModular(ctx context.Context, target Target, harness ModularHarness, selection ModularSelection) (portable.Report, error) {
	report := portable.Report{Profile: modularProfile, ContractVersions: map[string]string{}}
	if err := canceled(ctx); err != nil {
		return report, err
	}
	if selection.Obligations == nil {
		selection.Obligations = ModularObligations()
	}
	kinds, err := modularEffectKinds()
	if err != nil {
		return report, err
	}
	required, subsetErr := modularRequired(selection, kinds)
	if subsetErr != nil {
		report.Diagnostics = []diagnostic.Diagnostic{failed("conformance.modular-harness-invalid", modularProfile)}
	} else {
		report.Cases, report.Diagnostics, err = r.modularSelectedCases(ctx, target, harness, selection, kinds, required)
		if err != nil {
			return report, err
		}
	}
	return r.finalizeModularReport(target, report)
}
func (r *Runner) modularSelectedCases(ctx context.Context, target Target, harness ModularHarness, selection ModularSelection, kinds, required []string) ([]portable.Case, []diagnostic.Diagnostic, error) {
	supplied, err := modularSupplied(ctx, target, harness, required)
	ds := []diagnostic.Diagnostic{}
	if err != nil {
		ds = append(ds, failed("conformance.modular-harness-invalid", modularProfile))
		supplied = nil
	}
	cases := []portable.Case{}
	for _, obligation := range required {
		selected, caseErr := r.modularObligationCases(ctx, target, obligation, supplied, selection, kinds)
		if caseErr != nil {
			return nil, nil, caseErr
		}
		cases = append(cases, selected...)
	}
	return cases, ds, nil
}
func modularSupplied(ctx context.Context, target Target, harness ModularHarness, required []string) ([]ModularCase, error) {
	var supplied []ModularCase
	if harness != nil {
		var err error
		supplied, err = isolated(ctx, func() ([]ModularCase, error) { return harness.Cases(ctx, target) })
		if err != nil {
			return nil, err
		}
	}
	return supplied, validateModularCases(supplied, required)
}
func (r *Runner) modularObligationCases(ctx context.Context, target Target, obligation string, supplied []ModularCase, selection ModularSelection, kinds []string) ([]portable.Case, error) {
	if obligation == modularAuthoredRecovery {
		result, err := r.authoredRecovery(ctx, target, selection, kinds)
		return []portable.Case{result}, err
	}
	cases := []portable.Case{}
	for _, probe := range supplied {
		if probe.Obligation != obligation {
			continue
		}
		result, runErr := isolated(ctx, func() (portable.Case, error) { return r.modularCase(ctx, target, probe, selection, kinds) })
		if canceled(ctx) != nil {
			return nil, canceled(ctx)
		}
		if runErr != nil {
			result = missingModular(obligation, selection, kinds)
			result.Name = probe.Name
			result.Outcome = portable.OutcomeFailed
			result.Diagnostics = []diagnostic.Diagnostic{failed("conformance.modular-probe-failed", obligation)}
		}
		cases = append(cases, result)
	}
	if len(cases) == 0 {
		cases = append(cases, missingModular(obligation, selection, kinds))
	}
	return cases, nil
}
func (r *Runner) finalizeModularReport(target Target, report portable.Report) (portable.Report, error) {
	versions, err := modularContractVersions()
	if err != nil {
		return report, err
	}
	report.ContractVersions = versions
	probes := []any{}
	report.Passed = len(report.Cases) > 0 && len(report.Diagnostics) == 0
	for _, c := range report.Cases {
		probes = append(probes, map[string]any{"name": c.Name, "obligation": c.ModularControl.Obligation, "probe": optionalString(c.ProbeDigest)})
		report.Passed = report.Passed && c.Passed
	}
	report.ProbeSetDigest, err = commitment(probes)
	if err != nil {
		return report, err
	}
	report.Claim = portable.BoundedClaim(modularProfile, report.Cases, portable.ClaimScope{Left: "backend-target:" + targetName(target), Right: "runtime-probe-suite:" + modularProfile, Subject: "Bounded modular-control runtime probes"})
	return report, r.checker.ValidateReport(report)
}
func modularContractVersions() (map[string]string, error) {
	owner, err := liveSchemas()
	if err != nil {
		return nil, err
	}
	versions := map[string]string{}
	for _, id := range []string{"participant-control-selection-v2", controlEvaluationContract} {
		raw, readErr := owner.Schema(id)
		if readErr != nil {
			return nil, readErr
		}
		var value any
		if json.Unmarshal(raw, &value) != nil {
			return nil, invalid()
		}
		versions[id], err = commitment(value)
		if err != nil {
			return nil, err
		}
	}
	return versions, nil
}
func (r *Runner) modularCase(ctx context.Context, target Target, probe ModularCase, selection ModularSelection, kinds []string) (portable.Case, error) {
	measured, runErr := r.executeModular(ctx, target, probe, selection.StoreRoot)
	evidence := modularEvidence(probe.Obligation, selection, kinds)
	evidence.ArtifactDigests = modularArtifacts(probe, measured)
	evidence.ExpectedCalls = probe.ExpectedCalls
	evidence.ActualCalls = measured.counts.snapshot()
	evidence.OwnerOutcomes = measured.outcomes
	evidence.OwnerObservations = measured.observations
	evidence.Reopened = measured.reopened
	evidence.ExactReplays = measured.exactReplays
	evidence.ReplayedAfterReopen = measured.replayedAfterReopen
	evidence.Support = modularSupport(measured.evaluations)
	result := portable.Case{Name: probe.Name, Contract: controlEvaluationContract, Valid: true, Passed: true, Basis: portable.HermeticLive, ProbeKind: probeModularControl, ModularControl: evidence, CleanupVerified: new(measured.cleanupVerified), ResidualState: measured.residual, Limitations: modularLimitations(), ExplicitNonClaims: modularNonClaims()}
	if runErr != nil {
		appendFailure(&result, "conformance.modular-probe-failed", probe.Obligation)
	} else if !modularChecks(probe, measured) {
		appendFailure(&result, "conformance.modular-obligation-failed", probe.Obligation)
	}
	evidence.RefusalCauses = slices.Clone(measured.refusalCauses)
	var err error
	result.ManifestDigest, err = r.checker.ManifestDigest(target.Manifest)
	if err != nil {
		return result, err
	}
	result.TargetBinding = result.ManifestDigest
	result.Configuration = evidence.ArtifactDigests["configuration"]
	result.ProfileDigest = evidence.ArtifactDigests["profiles"]
	result.ProbeDigest, err = commitment(map[string]any{"obligation": probe.Obligation, "expectations": []any{nonNilStrings(probe.ExpectedCompositions), nonNilCounts(probe.ExpectedCalls), nonNilStringMap(probe.ExpectedEffects)}, "artifacts": evidence.ArtifactDigests})
	if err != nil {
		return result, err
	}
	for key := range probe.ExpectedCalls {
		result.Expected = append(result.Expected, key)
	}
	slices.Sort(result.Expected)
	for key := range evidence.ActualCalls {
		result.Accounted = append(result.Accounted, key)
	}
	slices.Sort(result.Accounted)
	refs := map[string]bool{}
	for _, value := range evidence.ArtifactDigests {
		refs[value] = true
	}
	for _, o := range measured.observations {
		for _, ref := range o.EvidenceRefs {
			refs[ref] = true
		}
	}
	for ref := range refs {
		result.EvidenceRefs = append(result.EvidenceRefs, ref)
	}
	slices.Sort(result.EvidenceRefs)
	return result, nil
}
func nonNilStrings(input []string) []string {
	if input == nil {
		return []string{}
	}
	return input
}
func nonNilCounts(input map[string]int) map[string]int {
	if input == nil {
		return map[string]int{}
	}
	return input
}
func nonNilStringMap(input map[string]string) map[string]string {
	if input == nil {
		return map[string]string{}
	}
	return input
}
