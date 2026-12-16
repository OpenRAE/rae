package conformance

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/profile"
)

const (
	modularProfile  = "modular-control-runtime/v2"
	claimContract   = "experiment-study-v1"
	claimDefinition = "#/$defs/BehavioralClaimBindingModel"
	ownerNative     = "backend-native"
	axisDeclaration = "backend-declaration"
	axisRealization = "backend-realization"
	axisConformance = "backend-conformance"
	probePositive   = "positive"
	probeNegative   = "negative"
	claimByteLimit  = 1 << 20
	claimDepthLimit = 16
)

// reportInvalid is the refusal of a report whose claim exceeds its evidence.
func reportInvalid() error { return fault.New(fault.InvalidInput, "conformance-report-invalid", nil) }

// ValidateReport checks that the report claims no more than its cases show.
// It checks the subject, the case identities and required coverage, the
// outcome fields, the claim strength, the native evidence and each claim
// binding against the behavioral-relation catalog.
func (c *Checker) ValidateReport(r Report) error {
	if !modularReportHolds(r) || !mixedReportHolds(r) {
		return reportInvalid()
	}
	if err := c.CheckClaim(r.Claim); err != nil {
		return err
	}
	for _, item := range r.Cases {
		if item.PolicyBinding != nil {
			if err := c.CheckClaim(item.PolicyBinding.Claim); err != nil {
				return err
			}
		}
		if err := c.checkCaseClaims(item); err != nil {
			return err
		}
	}
	checks := []func(Report) bool{claimStrengthHolds, caseEvidenceHolds, outcomesHold}
	for _, check := range checks {
		if !check(r) {
			return reportInvalid()
		}
	}
	return nil
}

// CheckClaim applies the claim-binding model rules and resolves the claim
// against its exact catalog and profile revisions. A claim that does not
// resolve is an InvalidInput fault.
func (c *Checker) CheckClaim(claim Claim) error {
	data, err := json.Marshal(claim)
	if err != nil {
		return reportInvalid()
	}
	if c.admission.CheckModelFragment(claimContract, claimDefinition, data, ingress.Limits{MaxBytes: claimByteLimit, MaxDepth: claimDepthLimit}) != nil {
		return reportInvalid()
	}
	record := profile.BehavioralClaim{
		TaxonomyID: claim.TaxonomyID, TaxonomyRevision: claim.TaxonomyRevision, RelationID: claim.RelationID,
		LeftCarrierRef: claim.LeftCarrierRef, RightCarrierRef: claim.RightCarrierRef,
		ObservationProjectionRef: claim.ObservationProjectionRef, ObservationProjectionRevision: claim.ObservationProjectionRevision,
		ProfileRef: claim.RelationParameterProfileRef, ProfileRevision: claim.RelationParameterProfileRevision, AssuranceAxis: claim.AssuranceAxis,
	}
	if c.profiles.CheckBehavioralClaim(c.authority, record, nil) != nil {
		return reportInvalid()
	}
	return nil
}

// checkCaseClaims requires declaration, realization and conformance claims
// of one case to stay distinct and to use one governed coordinate.
func (c *Checker) checkCaseClaims(item Case) error {
	for _, claim := range item.ClaimBindings {
		if err := c.CheckClaim(claim); err != nil {
			return err
		}
	}
	if len(item.ClaimBindings) == 0 {
		return nil
	}
	if !claimChainHolds(item) {
		return reportInvalid()
	}
	return nil
}

func claimChainHolds(item Case) bool {
	axes := map[string]bool{}
	coordinates := map[[5]string]bool{}
	for _, claim := range item.ClaimBindings {
		axes[claim.AssuranceAxis] = true
		coordinates[[5]string{claim.TaxonomyID, claim.TaxonomyRevision, claim.RelationID, claim.RelationParameterProfileRef, claim.RelationParameterProfileRevision}] = true
	}
	if axes[axisRealization] && !axes[axisDeclaration] || axes[axisConformance] && (!axes[axisRealization] || !axes[axisDeclaration]) {
		return false
	}
	if len(coordinates) != 1 {
		return false
	}
	if (axes[axisRealization] || axes[axisConformance]) && (item.RealizationOwner != ownerNative || item.EvidenceOrigin != originObserved) {
		return false
	}
	if axes[axisConformance] {
		return allSet(item.ProfileDigest, item.ManifestDigest, item.Configuration, item.ToolDigest, item.EnvironmentDigest, item.ProbeSetDigest)
	}
	return true
}

// claimStrengthHolds refuses a universal claim with finite evidence and a
// native claim without native evidence for every execution obligation.
func claimStrengthHolds(r Report) bool {
	universal := r.Claim.QuantifierScope == "all-admitted-inputs" || r.Claim.QuantifierScope == "all-traces" || r.Claim.QuantifierScope == "all-strategies"
	if universal && r.Claim.EvidenceScope != "model-check" && r.Claim.EvidenceScope != "proof" {
		return false
	}
	if !r.NativeConformance {
		return true
	}
	native := false
	for _, item := range r.Cases {
		native = native || item.basis() == NativeLive
		if item.basis() != FixtureOnly && item.basis() != NativeLive {
			return false
		}
	}
	return native && nativeEvidenceHolds(r)
}

// nativeEvidenceHolds requires bound observation and cleanup evidence from
// the native probe set.
func nativeEvidenceHolds(r Report) bool {
	positive := false
	for _, item := range r.Cases {
		if item.ProbeKind != probePositive && item.ProbeKind != probeNegative {
			continue
		}
		positive = positive || item.ProbeKind == probePositive
		if !nativeCaseHolds(item, r.ProbeSetDigest) {
			return false
		}
	}
	return r.ProbeSetDigest != "" && positive
}

// nativeCaseHolds requires one native probe case to be bound, cleaned up and
// observed as its probe kind requires.
func nativeCaseHolds(item Case, probeSetDigest string) bool {
	bound := allSet(item.ProbeDigest, item.EnvelopeDigest, item.Configuration, item.TargetBinding) && len(item.EvidenceRefs) > 0
	if !bound || item.ProbeSetDigest != probeSetDigest || !isTrue(item.CleanupVerified) || len(item.ResidualState) > 0 {
		return false
	}
	if item.ProbeKind == probePositive {
		return positiveObserved(item)
	}
	return isTrue(item.NativeUnchanged) && isTrue(item.PortableUnchanged)
}

func positiveObserved(item Case) bool {
	if len(item.ExpectedStrengths) == 0 {
		return false
	}
	for _, strength := range item.ExpectedStrengths {
		if !slices.Contains(item.ActualStrengths, strength) {
			return false
		}
	}
	return sameSet(item.Expected, item.Accounted)
}

// caseEvidenceHolds requires every cited case to be present and a passed
// report to carry no failed case.
func caseEvidenceHolds(r Report) bool {
	present := map[string]bool{}
	for _, item := range r.Cases {
		present[item.ref()] = true
	}
	for _, ref := range r.Claim.EvidenceRefs {
		if strings.HasPrefix(ref, caseRefPrefix) && !present[ref] {
			return false
		}
	}
	if !r.Passed {
		return true
	}
	for _, item := range r.Cases {
		if !item.Passed && item.outcome() != OutcomeNotApplicable {
			return false
		}
	}
	return true
}

const caseRefPrefix = "conformance-case:"

// outcomesHold keeps outcome and pass fields consistent and requires a
// passed report to cover every required case without gaps.
func outcomesHold(r Report) bool {
	if r.subjectKind() != subjectBackend && r.subjectKind() != subjectProcessor {
		return false
	}
	if r.Passed && len(r.Cases) == 0 || !coverageHolds(r) {
		return false
	}
	if r.NativeConformance && (!r.Passed || r.subjectKind() != subjectBackend) {
		return false
	}
	for _, item := range r.Cases {
		if item.Passed != (item.outcome() == OutcomePassed) {
			return false
		}
		if item.outcome() == OutcomeNotApplicable && (item.FiniteScope == "" || len(item.Limitations) == 0 || hasError(item.Diagnostics)) {
			return false
		}
	}
	return true
}

func coverageHolds(r Report) bool {
	seen := map[[2]string]bool{}
	for _, item := range r.Cases {
		key := [2]string{item.Contract, item.Name}
		if seen[key] {
			return false
		}
		seen[key] = true
	}
	if !r.Passed {
		return true
	}
	return len(r.ContractGaps) == 0 && len(r.CapabilityGaps) == 0 && !hasError(r.Diagnostics) && len(missingChecks(r)) == 0
}

func allSet(values ...string) bool {
	return !slices.Contains(values, "")
}

func isTrue(value *bool) bool { return value != nil && *value }

func sameSet(left, right []string) bool {
	for _, value := range left {
		if !slices.Contains(right, value) {
			return false
		}
	}
	for _, value := range right {
		if !slices.Contains(left, value) {
			return false
		}
	}
	return true
}
