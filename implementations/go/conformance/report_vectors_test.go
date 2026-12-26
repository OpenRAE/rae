package conformance

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

// recordedReport is the reference report projection without its summary.
type recordedReport struct {
	Profile           string            `json:"profile"`
	SubjectKind       string            `json:"subject_kind"`
	SubjectName       *string           `json:"subject_name"`
	SubjectVersion    *string           `json:"subject_version"`
	ProfileVersion    *string           `json:"profile_version"`
	ProfileDigest     *string           `json:"profile_digest"`
	ToolVersion       *string           `json:"tool_version"`
	ContractDigests   map[string]string `json:"contract_digests"`
	RequiredCaseRefs  []string          `json:"required_case_refs"`
	Provenance        map[string]any    `json:"provenance"`
	Passed            bool              `json:"passed"`
	NativeConformance bool              `json:"native_conformance"`
	ProbeSetDigest    *string           `json:"probe_set_digest"`
	Claim             claimJSON         `json:"claim"`
	ContractVersions  map[string]string `json:"contract_versions"`
	ContractGaps      []string          `json:"unsupported_contract_gaps"`
	CapabilityGaps    []string          `json:"unsupported_capability_gaps"`
	Cases             []recordedCase    `json:"cases"`
	Diagnostics       []diagnosticJSON  `json:"diagnostics"`
}

// recordedCase decodes a case with its claim bindings in the published form.
type recordedCase struct {
	caseJSON

	ClaimBindings []claimJSON `json:"claim_bindings"`
}

func text(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (c claimJSON) claim() Claim {
	return Claim{
		TaxonomyID: c.TaxonomyID, TaxonomyRevision: c.TaxonomyRevision, RelationID: c.RelationID, Subject: c.Subject,
		LeftCarrierRef: text(c.LeftCarrierRef), RightCarrierRef: text(c.RightCarrierRef),
		ObservationProjectionRef: text(c.ObservationProjectionRef), ObservationProjectionRevision: text(c.ObservationProjectionRevision),
		RelationParameterProfileRef: text(c.RelationParameterProfileRef), RelationParameterProfileRevision: text(c.RelationParameterProfileRevision),
		QuantifierScope: c.QuantifierScope, EvidenceScope: c.EvidenceScope, AssuranceAxis: text(c.AssuranceAxis), EvidenceBoundary: c.EvidenceBoundary,
		AssuranceStatus: c.AssuranceStatus, EvidenceRefs: c.EvidenceRefs, Limitations: c.Limitations, ExplicitNonClaims: c.ExplicitNonClaims,
	}
}

func diagnostics(items []diagnosticJSON) []diagnostic.Diagnostic {
	result := []diagnostic.Diagnostic{}
	for _, item := range items {
		result = append(result, diagnostic.Diagnostic{Code: item.Code, Domain: item.Domain, Address: item.Address, Severity: item.Severity, Message: item.Message})
	}
	return result
}

func (c recordedCase) result() Case {
	bindings := []Claim{}
	for _, binding := range c.ClaimBindings {
		bindings = append(bindings, binding.claim())
	}
	return Case{
		Name: c.Name, Contract: c.Contract, Valid: c.Valid, Passed: c.Passed, Outcome: c.Outcome, Diagnostics: diagnostics(c.Diagnostics),
		Basis: c.Basis, Strength: text(c.Strength), ProbeKind: text(c.ProbeKind), ProbeDigest: text(c.ProbeDigest), ProbeSetDigest: text(c.ProbeSetDigest),
		EnvelopeDigest: text(c.EnvelopeDigest), Configuration: text(c.Configuration), TargetBinding: text(c.TargetBinding),
		Expected: c.Expected, Accounted: c.Accounted, ExpectedStrengths: c.ExpectedStrengths, ActualStrengths: c.ActualStrengths,
		PortableUnchanged: c.PortableUnchanged, NativeUnchanged: c.NativeUnchanged, CleanupVerified: c.CleanupVerified,
		ResidualState: c.ResidualState, EvidenceRefs: c.EvidenceRefs, Feature: text(c.Feature), Declared: text(c.Declared), Effective: text(c.Effective),
		FiniteScope: text(c.FiniteScope), Limitations: c.Limitations, ExplicitNonClaims: c.ExplicitNonClaims, ClaimBindings: bindings,
		RealizationOwner: text(c.RealizationOwner), EvidenceOrigin: text(c.EvidenceOrigin), ProfileDigest: text(c.ProfileDigest),
		ManifestDigest: text(c.ManifestDigest), ToolDigest: text(c.ToolDigest), EnvironmentDigest: text(c.EnvironmentDigest),
	}
}

func (r recordedReport) report() Report {
	cases := []Case{}
	for _, item := range r.Cases {
		cases = append(cases, item.result())
	}
	return Report{
		Profile: r.Profile, Passed: r.Passed, Claim: r.Claim.claim(), Cases: cases, ContractVersions: r.ContractVersions,
		ContractGaps: r.ContractGaps, CapabilityGaps: r.CapabilityGaps, Diagnostics: diagnostics(r.Diagnostics), ProbeSetDigest: text(r.ProbeSetDigest),
		NativeConformance: r.NativeConformance, SubjectKind: r.SubjectKind, SubjectName: text(r.SubjectName), SubjectVersion: text(r.SubjectVersion),
		ProfileVersion: text(r.ProfileVersion), ProfileDigest: text(r.ProfileDigest), ToolVersion: text(r.ToolVersion),
		ContractDigests: r.ContractDigests, RequiredCaseRefs: r.RequiredCaseRefs, Provenance: r.Provenance,
	}
}

// The reference recorded each verdict from its targeted tests; see
// testdata/reference_reports.py.
func TestReportValidationMatchesRecordedVectors(t *testing.T) {
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	raw := gunzipFile(t, os.DirFS("testdata"), "report-vectors.json.gz")
	var vectors []struct {
		Name     string         `json:"name"`
		Report   recordedReport `json:"report"`
		Accepted bool           `json:"accepted"`
	}
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	for _, v := range vectors {
		t.Run(v.Name, func(t *testing.T) {
			err := checker.ValidateReport(v.Report.report())
			if (err == nil) != v.Accepted {
				t.Errorf("ValidateReport() error = %v, reference accepted = %v", err, v.Accepted)
			}
		})
	}
}

// A policy case binds its own claim. A valid report claim does not cover it.
func TestPolicyCaseClaimsStayWithinFiniteEvidence(t *testing.T) {
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	report := func(edit func(*Claim)) Report {
		item := Case{Name: "withholding", Contract: "participant-crossing-occurrence-v1", Valid: true, Passed: true, Basis: HermeticLive}
		result := Report{Profile: "provisioning-only", Passed: true, Cases: []Case{item}}
		result.Claim = BoundedClaim(result.Profile, result.Cases, ClaimScope{Left: "backend-target:stub"})
		claim := result.Claim
		edit(&claim)
		result.Cases[0].PolicyBinding = &ParticipantPolicyBinding{Obligation: "withholding", Claim: claim}
		return result
	}
	for name, tc := range map[string]struct {
		edit     func(*Claim)
		accepted bool
	}{
		"finite cases":     {func(*Claim) {}, true},
		"universal traces": {func(c *Claim) { c.QuantifierScope = "all-traces" }, false},
		"unknown relation": {func(c *Claim) { c.RelationID = "noninterference-everywhere" }, false},
		"unknown catalog":  {func(c *Claim) { c.TaxonomyRevision = "rev0" }, false},
	} {
		t.Run(name, func(t *testing.T) {
			if err := checker.ValidateReport(report(tc.edit)); (err == nil) != tc.accepted {
				t.Errorf("ValidateReport() error = %v, want acceptance %v", err, tc.accepted)
			}
		})
	}
}
