package conformance

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/processor"
)

var portableChecker = sync.OnceValues(func() (*Checker, error) { return NewChecker("0.0.0+unknown") }) //nolint:gochecknoglobals // Only the immutable contract owner is shared.
var exactDigest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)                                          //nolint:gochecknoglobals // Immutable identity grammar.

// BoundedClaim binds a finite case set to its recorded scope.
func BoundedClaim(profile string, cases []Case, scope ClaimScope) Claim {
	return boundedClaim(profile, cases, claimScope{left: scope.Left, right: scope.Right, subject: scope.Subject, boundary: scope.Boundary})
}

// ValidateFixture resolves a fixture's schema version against the supported published contracts.
// A fixture without a unique contract identity fails closed.
func ValidateFixture(fixture map[string]any) ([]diagnostic.Diagnostic, error) {
	if err := admission.CheckTransportTree(fixture, ingress.Limits{MaxBytes: contractPayloadByteLimit, MaxDepth: contractPayloadDepth}); err != nil {
		return nil, err
	}
	checker, err := portableChecker()
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(fixture)
	if err != nil {
		return nil, fault.New(fault.InvalidInput, "conformance-fixture-invalid", nil)
	}
	version, ok := fixture["schema_version"].(string)
	if !ok {
		return nil, fault.New(fault.InvalidInput, "conformance-fixture-identity-required", nil)
	}
	id, err := checker.fixtureContractIdentity(fixture, version)
	if err != nil {
		return nil, err
	}
	return checker.CheckContract(id, raw, nil)
}

// ValidateProcessor returns the diagnostics of an authentic compilation.
func ValidateProcessor(compilation processor.Compilation) ([]diagnostic.Diagnostic, error) {
	admitted, err := processor.AdmitCompilation(compilation)
	if err != nil {
		return nil, err
	}
	return admitted.Diagnostics(), nil
}

// ValidateModularReport checks measured identities, counts and owner observations.
// Complete report validation additionally checks the selected subset and passing claims.
func ValidateModularReport(report ModularControlEvidence, owners []ModularOwnerObservation) ([]diagnostic.Diagnostic, error) {
	var diagnostics []diagnostic.Diagnostic
	if !modularMeasurementsHold(report) {
		diagnostics = append(diagnostics, newDiagnostic("conformance.modular-measurement-invalid", report.Obligation, "Modular measurements have invalid counts or artifact identities."))
	}
	if !slices.EqualFunc(report.OwnerObservations, owners, func(a, b ModularOwnerObservation) bool {
		return a.EffectID == b.EffectID && a.ReceiptRef == b.ReceiptRef && a.Disposition == b.Disposition && slices.Equal(a.EvidenceRefs, b.EvidenceRefs)
	}) {
		diagnostics = append(diagnostics, newDiagnostic("conformance.modular-owner-mismatch", report.Obligation, "Owner observations do not match the measured report."))
	}
	return diagnostics, nil
}

func modularMeasurementsHold(binding ModularControlEvidence) bool {
	for _, counts := range []map[string]int{binding.ExpectedCalls, binding.ActualCalls} {
		for _, count := range counts {
			if count < 0 {
				return false
			}
		}
	}
	for _, value := range binding.ArtifactDigests {
		if !exactDigest.MatchString(value) {
			return false
		}
	}
	return true
}

func modularReportHolds(report Report) bool {
	modular := modularCases(report.Cases)
	if len(modular) == 0 {
		return report.Profile != modularProfile || !report.Passed
	}
	if report.Profile == modularProfile && report.NativeConformance {
		return false
	}
	first := modular[0].ModularControl
	required := append(slices.Clone(first.SelectedObligations), effectObligations(first.ClaimedEffectKinds)...)
	if len(required) == 0 {
		return false
	}
	covered := map[string]bool{}
	for _, item := range modular {
		binding := item.ModularControl
		if !modularSubsetMatches(first, binding, required) {
			return false
		}
		covered[binding.Obligation] = true
		if item.Passed && !modularPassHolds(item) {
			return false
		}
	}
	for _, name := range required {
		if !covered[name] {
			return false
		}
	}
	return true
}

func effectObligations(kinds []string) []string {
	out := make([]string, 0, len(kinds))
	for _, kind := range kinds {
		out = append(out, "effect:"+kind)
	}
	return out
}

func modularPassHolds(item Case) bool {
	b := item.ModularControl
	if item.basis() != HermeticLive && item.basis() != FixtureOnly {
		return false
	}
	required := []string{"selection", "apparatus"}
	if b.Obligation == "authored-recovery" {
		required = []string{"policy"}
	}
	for _, key := range required {
		if _, ok := b.ArtifactDigests[key]; !ok {
			return false
		}
	}
	if item.ProbeDigest == "" || len(item.ResidualState) > 0 {
		return false
	}
	return modularReplayAndRefusalHold(b)
}
func modularReplayAndRefusalHold(b *ModularControlEvidence) bool {
	if b.Obligation == "duplicate" || b.Obligation == "restart" {
		if b.ExactReplays < 1 || b.ArtifactDigests["ledger"] == "" {
			return false
		}
	}
	if b.Obligation == "restart" && !b.ReplayedAfterReopen {
		return false
	}
	if slices.Contains([]string{"mandatory-coverage", "strict-denial", "authority", "stale-cut", "conflict", "integrity"}, b.Obligation) && !slices.Contains(b.RefusalCauses, b.Obligation) {
		return false
	}
	return true
}

func modularJSON(b *ModularControlEvidence) map[string]any {
	if b == nil {
		return nil
	}
	support := b.Support
	if support == nil {
		support = []map[string]any{}
	}
	observations := make([]map[string]any, 0, len(b.OwnerObservations))
	for _, o := range b.OwnerObservations {
		observations = append(observations, map[string]any{"effect_id": o.EffectID, "receipt_ref": o.ReceiptRef, "disposition": o.Disposition, "evidence_refs": list(o.EvidenceRefs)})
	}
	counts := func(m map[string]int) map[string]int {
		if m == nil {
			return map[string]int{}
		}
		return m
	}
	return map[string]any{"obligation": b.Obligation, "selected_obligations": list(b.SelectedObligations), "claimed_effect_kinds": list(b.ClaimedEffectKinds), "excluded_effect_kinds": list(b.ExcludedEffectKinds), "artifact_digests": mapOf(b.ArtifactDigests), "support": support, "expected_calls": counts(b.ExpectedCalls), "actual_calls": counts(b.ActualCalls), "owner_outcomes": mapOf(b.OwnerOutcomes), "owner_observations": observations, "reopened": b.Reopened, "exact_replays": b.ExactReplays, "replayed_after_reopen": b.ReplayedAfterReopen, "refusal_causes": list(b.RefusalCauses)}
}

func mixedJSON(b *MixedBackendCaseBinding) *MixedBackendCaseBinding {
	if b == nil {
		return nil
	}
	detached := *b
	detached.ControlPolicies = list(b.ControlPolicies)
	detached.Components = slices.Clone(b.Components)
	if detached.Components == nil {
		detached.Components = []MixedComponentCoordinate{}
	}
	detached.Services = slices.Clone(b.Services)
	if detached.Services == nil {
		detached.Services = []MixedServiceCoordinate{}
	}
	detached.Evidence = slices.Clone(b.Evidence)
	if detached.Evidence == nil {
		detached.Evidence = []MixedEvidenceRecord{}
	}
	for i := range detached.Evidence {
		detached.Evidence[i].EvidenceRefs = list(detached.Evidence[i].EvidenceRefs)
	}
	return &detached
}

func modularSubsetMatches(first, binding *ModularControlEvidence, required []string) bool {
	return slices.Equal(first.SelectedObligations, binding.SelectedObligations) && slices.Equal(first.ClaimedEffectKinds, binding.ClaimedEffectKinds) && slices.Contains(required, binding.Obligation) && modularMeasurementsHold(*binding)
}

func (c *Checker) fixtureContractIdentity(fixture map[string]any, version string) (string, error) {
	direct := strings.ReplaceAll(version, "/", "-")
	if _, known := contractRegistry()[direct]; known {
		return direct, nil
	}
	selected := ""
	for _, id := range SupportedContracts() {
		raw, err := c.schemas.Schema(id)
		if err != nil {
			return "", err
		}
		var schema struct {
			Properties map[string]struct {
				Const any `json:"const"`
			} `json:"properties"`
		}
		if err = json.Unmarshal(raw, &schema); err != nil {
			return "", err
		}
		versionConstraint := schema.Properties["schema_version"].Const
		if versionConstraint != version {
			continue
		}
		nameConstraint, hasName := schema.Properties["schema_name"]
		if hasName && nameConstraint.Const != nil && nameConstraint.Const != fixture["schema_name"] {
			continue
		}
		if selected != "" {
			return "", fault.New(fault.InvalidInput, "conformance-fixture-identity-ambiguous", nil)
		}
		selected = id
	}
	if selected == "" {
		return "", fault.New(fault.InvalidInput, "conformance-fixture-identity-unknown", nil)
	}
	return selected, nil
}

func mixedReportHolds(report Report) bool {
	for _, item := range report.Cases {
		if item.MixedBinding == nil {
			continue
		}
		if report.NativeConformance && item.basis() != NativeLive {
			return false
		}
		if item.Passed && (len(item.MixedBinding.Components) == 0 || !allSet(item.Configuration, item.ToolDigest, item.EnvironmentDigest)) {
			return false
		}
	}
	return true
}

func modularCases(cases []Case) []Case {
	var modular []Case
	for _, item := range cases {
		if item.ModularControl != nil {
			modular = append(modular, item)
		}
	}
	return modular
}
