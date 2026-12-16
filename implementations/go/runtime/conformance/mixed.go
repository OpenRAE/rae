package conformance

import (
	"context"
	"slices"

	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

// MixedCaseIDs returns the finite mixed-backend catalog in execution order.
func MixedCaseIDs() []string {
	catalog := mixedCatalog()
	ids := make([]string, 0, len(catalog))
	for _, c := range catalog {
		ids = append(ids, c.id)
	}
	return ids
}
func optionalString(value string) *string {
	if value == "" {
		return nil
	}
	return new(value)
}
func mixedProbeDigest(c mixedCaseDef) (string, error) {
	return commitment(map[string]any{keyRevision: mixedProbeRevision, "case": map[string]any{"case_id": c.id, "subject": c.subject, "claim": c.claim, "condition": c.condition, "condition_point": c.conditionPoint, "time_variant": c.timeVariant, "binding_variant": optionalString(c.bindingVariant), "expected_state": optionalString(c.expectedState)}})
}
func mixedSelection(ids []string) ([]mixedCaseDef, error) {
	if ids == nil {
		return mixedCatalog(), nil
	}
	if len(ids) == 0 {
		return nil, invalid()
	}
	catalogIDs := MixedCaseIDs()
	for _, id := range ids {
		if !slices.Contains(catalogIDs, id) {
			return nil, invalid()
		}
	}
	selected := []mixedCaseDef{}
	for _, c := range mixedCatalog() {
		if slices.Contains(ids, c.id) {
			selected = append(selected, c)
		}
	}
	return selected, nil
}
func mixedLimitations() []string {
	return []string{"Installed services ran in process under the shared runtime; this is not concrete backend realization.", "Native translation inside a pinned service is not observed independently of that service."}
}
func mixedNonClaims() []string {
	return []string{"Does not establish backend-native realization or conformance.", "Does not establish exactly-once external effects, physical timing or backend equivalence.", "Does not establish behavior for unexecuted cuts, conditions or configurations."}
}

// CheckMixed runs each selected catalog case with fresh, explicitly supplied configuration.
// A missing configuration is unsupported and prevents the report from passing.
func (r *Runner) CheckMixed(ctx context.Context, harness MixedHarness, ids []string) (portable.Report, error) {
	report := portable.Report{Profile: mixedProfile}
	if err := canceled(ctx); err != nil {
		return report, err
	}
	selected, err := mixedSelection(ids)
	if err != nil {
		return report, err
	}
	if harness == nil {
		return report, invalid()
	}
	environment, err := isolated(ctx, func() (string, error) { return harness.EnvironmentDigest(), nil })
	if err != nil || !validDigest(environment) {
		return report, invalid()
	}
	probes, setDigest, err := mixedCatalogCommitments(selected)
	if err != nil {
		return report, err
	}
	report.ProbeSetDigest = setDigest
	tool, err := commitment(map[string]any{"tool": "mixed-backend-executed/rev1", keyRaesVersion: r.version})
	if err != nil {
		return report, err
	}
	report.Passed = true
	for i, c := range selected {
		result, caseErr := r.runMixedCase(ctx, harness, c, probes[i], report.ProbeSetDigest, tool, environment)
		if caseErr != nil {
			return report, caseErr
		}
		if result.Outcome == portable.OutcomeUnsupported {
			report.CapabilityGaps = append(report.CapabilityGaps, result.Name)
		}
		report.Cases = append(report.Cases, result)
		report.Passed = report.Passed && result.Passed
	}
	report.Claim = portable.BoundedClaim(mixedProfile, report.Cases, portable.ClaimScope{Left: "mixed-backend-harness:" + environment, Subject: "Executable mixed-backend capability for the selected cases", Right: "mixed-backend-probe-catalog:" + mixedProbeRevision})
	return report, r.checker.ValidateReport(report)
}
func mixedUnsupported(result portable.Case, code string) portable.Case {
	result.Passed = false
	result.Outcome = portable.OutcomeUnsupported
	result.Diagnostics = []diagnostic.Diagnostic{failed(code, result.Name)}
	return result
}
func (r *Runner) mixedCase(ctx context.Context, harness MixedHarness, c mixedCaseDef, result portable.Case) (portable.Case, error) {
	request := MixedRequest{CaseID: c.id, Subject: c.subject, CollectionID: nonce()}
	if c.subject == mixedCombinationSubject {
		return r.mixedCombination(ctx, harness, c, request, result)
	}
	if c.subject == mixedControlSubject {
		configuration, err := harness.Control(ctx, request)
		if err != nil {
			return result, err
		}
		if configuration == nil {
			return mixedUnsupported(result, "conformance.mixed-configuration-unavailable"), nil
		}
		return r.driveMixedControl(ctx, harness, c, request, *configuration, result)
	}
	configuration, err := harness.Composition(ctx, request)
	if err != nil {
		return result, err
	}
	if configuration == nil {
		return mixedUnsupported(result, "conformance.mixed-configuration-unavailable"), nil
	}
	return r.driveMixedComposition(ctx, harness, c, request, *configuration, result)
}

func mixedCatalogCommitments(selected []mixedCaseDef) ([]string, string, error) {
	probes := []string{}
	for _, c := range selected {
		hash, hashErr := mixedProbeDigest(c)
		if hashErr != nil {
			return nil, "", hashErr
		}
		probes = append(probes, hash)
	}
	setDigest, err := commitment(map[string]any{keyRevision: mixedProbeRevision, "cases": probes})
	if err != nil {
		return nil, "", err
	}
	return probes, setDigest, nil
}

func (r *Runner) runMixedCase(ctx context.Context, harness MixedHarness, c mixedCaseDef, probeDigest, setDigest, tool, environment string) (portable.Case, error) {
	base := portable.Case{Name: c.id, Contract: "mixed-backend-execution-binding-v1", Valid: true, Basis: portable.HermeticLive, ProbeKind: "mixed-backend-executed-case", ProbeDigest: probeDigest, ProbeSetDigest: setDigest, ToolDigest: tool, EnvironmentDigest: environment, FiniteScope: "Case " + c.id + ": " + c.claim + " One execution of the configuration recorded in mixed_binding.", Limitations: mixedLimitations(), ExplicitNonClaims: mixedNonClaims()}
	if c.subject == mixedControlSubject {
		base.Contract = "participant-control-occurrence-v2"
	}
	result, runErr := isolated(ctx, func() (portable.Case, error) { return r.mixedCase(ctx, harness, c, base) })
	if canceled(ctx) != nil {
		return portable.Case{}, canceled(ctx)
	}
	if runErr != nil {
		if result.Name == "" {
			result = base
		}
		appendFailure(&result, "conformance.mixed-case-error", c.id)
	}
	return result, nil
}
