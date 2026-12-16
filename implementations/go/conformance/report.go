package conformance

import (
	"encoding/json"
	"slices"
	"strconv"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

// ExecutionBasis names the execution substrate of one case.
type ExecutionBasis string

// The execution bases of a conformance case.
const (
	FixtureOnly  ExecutionBasis = "fixture-only"
	HermeticLive ExecutionBasis = "hermetic-live"
	NativeLive   ExecutionBasis = "native-live"
)

// Case outcomes. A case passes only with OutcomePassed.
const (
	OutcomePassed        = "passed"
	OutcomeFailed        = "failed"
	OutcomeUnsupported   = "unsupported"
	OutcomeNotApplicable = "not-applicable"
)

// Case is the result of one fixture or probe case. An empty optional text
// field is absent and the JSON form writes it as null. A nil state flag is
// unknown.
type Case struct {
	PolicyBinding                      *ParticipantPolicyBinding
	MixedBinding                       *MixedBackendCaseBinding
	ModularControl                     *ModularControlEvidence
	Name, Contract                     string
	Valid, Passed                      bool
	Outcome                            string
	Diagnostics                        []diagnostic.Diagnostic
	Basis                              ExecutionBasis
	Strength                           string
	ProbeKind                          string
	ProbeDigest                        string
	ProbeSetDigest                     string
	EnvelopeDigest                     string
	Configuration                      string
	TargetBinding                      string
	Expected                           []string
	Accounted                          []string
	ExpectedStrengths, ActualStrengths []string
	PortableUnchanged, NativeUnchanged *bool
	CleanupVerified                    *bool
	ResidualState, EvidenceRefs        []string
	Feature, Declared, Effective       string
	FiniteScope                        string
	Limitations, ExplicitNonClaims     []string
	ClaimBindings                      []Claim
	RealizationOwner, EvidenceOrigin   string
	ProfileDigest, ManifestDigest      string
	ToolDigest, EnvironmentDigest      string
}

// outcome returns the closed outcome. An unset outcome follows Passed, and a
// passed outcome on a failed case becomes failed.
func (c Case) outcome() string {
	if c.Outcome == "" || c.Outcome == OutcomePassed && !c.Passed {
		if c.Passed {
			return OutcomePassed
		}
		return OutcomeFailed
	}
	return c.Outcome
}

// basis returns the execution basis; the default is FixtureOnly.
func (c Case) basis() ExecutionBasis {
	if c.Basis == "" {
		return FixtureOnly
	}
	return c.Basis
}

// ref returns the claim reference of the case.
func (c Case) ref() string { return "conformance-case:" + c.Contract + ":" + c.Name }

// Report is the machine-readable conformance result.
type Report struct {
	Profile           string
	Passed            bool
	Claim             Claim
	Cases             []Case
	ContractVersions  map[string]string
	ContractGaps      []string
	CapabilityGaps    []string
	Diagnostics       []diagnostic.Diagnostic
	ProbeSetDigest    string
	NativeConformance bool
	SubjectKind       string
	SubjectName       string
	SubjectVersion    string
	ProfileVersion    string
	ProfileDigest     string
	ToolVersion       string
	ContractDigests   map[string]string
	RequiredCaseRefs  []string
	Provenance        map[string]any
}

// subjectKind returns the subject kind; the default is backend.
func (r Report) subjectKind() string {
	if r.SubjectKind == "" {
		return subjectBackend
	}
	return r.SubjectKind
}

const (
	subjectBackend   = "backend"
	subjectProcessor = "processor"
)

type diagnosticJSON struct {
	Code     string `json:"code"`
	Domain   string `json:"domain"`
	Address  string `json:"address"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

type caseJSON struct {
	Name              string                    `json:"name"`
	Contract          string                    `json:"contract_name"`
	Valid             bool                      `json:"valid"`
	Passed            bool                      `json:"passed"`
	Basis             ExecutionBasis            `json:"execution_basis"`
	Strength          *string                   `json:"validation_strength"`
	Outcome           string                    `json:"outcome"`
	ProbeKind         *string                   `json:"probe_kind"`
	ProbeDigest       *string                   `json:"probe_digest"`
	ProbeSetDigest    *string                   `json:"probe_set_digest"`
	EnvelopeDigest    *string                   `json:"envelope_digest"`
	Configuration     *string                   `json:"configuration_digest"`
	TargetBinding     *string                   `json:"target_binding"`
	Expected          []string                  `json:"expected_operations"`
	Accounted         []string                  `json:"accounted_operations"`
	ExpectedStrengths []string                  `json:"expected_observation_strengths"`
	ActualStrengths   []string                  `json:"actual_observation_strengths"`
	PortableUnchanged *bool                     `json:"portable_state_unchanged"`
	NativeUnchanged   *bool                     `json:"native_state_unchanged"`
	CleanupVerified   *bool                     `json:"cleanup_verified"`
	ResidualState     []string                  `json:"residual_state"`
	EvidenceRefs      []string                  `json:"evidence_refs"`
	Feature           *string                   `json:"capability_feature"`
	Declared          *string                   `json:"declared_support_level"`
	Effective         *string                   `json:"effective_support_level"`
	FiniteScope       *string                   `json:"finite_scope"`
	Limitations       []string                  `json:"limitations"`
	ExplicitNonClaims []string                  `json:"explicit_non_claims"`
	PolicyBinding     *ParticipantPolicyBinding `json:"policy_binding"`
	ClaimBindings     []Claim                   `json:"claim_bindings"`
	RealizationOwner  *string                   `json:"realization_owner"`
	EvidenceOrigin    *string                   `json:"evidence_origin"`
	ProfileDigest     *string                   `json:"profile_digest"`
	ManifestDigest    *string                   `json:"manifest_digest"`
	ToolDigest        *string                   `json:"tool_digest"`
	EnvironmentDigest *string                   `json:"environment_digest"`
	MixedBinding      *MixedBackendCaseBinding  `json:"mixed_binding"`
	ModularControl    map[string]any            `json:"modular_control"`
	Diagnostics       []diagnosticJSON          `json:"diagnostics"`
}

type supportJSON struct {
	Check          string  `json:"check"`
	Feature        string  `json:"feature"`
	Declared       *string `json:"declared"`
	Effective      *string `json:"effective"`
	Observed       *string `json:"observed"`
	EvidenceOrigin *string `json:"evidence_origin"`
}

type basisJSON struct {
	Bases            []ExecutionBasis `json:"execution_bases"`
	EvidenceScope    string           `json:"evidence_scope"`
	QuantifierScope  string           `json:"quantifier_scope"`
	EvidenceBoundary string           `json:"evidence_boundary"`
}

type summaryJSON struct {
	RequestedProfile  string        `json:"requested_profile"`
	AchievedProfile   *string       `json:"achieved_profile"`
	Checks            orderedCounts `json:"checks"`
	MissingChecks     []string      `json:"missing_checks"`
	ValidationBasis   basisJSON     `json:"validation_basis"`
	Support           []supportJSON `json:"support"`
	Limitations       []string      `json:"limitations"`
	ExplicitNonClaims []string      `json:"explicit_non_claims"`
}

type reportJSON struct {
	Profile           string            `json:"profile"`
	SubjectKind       string            `json:"subject_kind"`
	SubjectName       *string           `json:"subject_name"`
	SubjectVersion    *string           `json:"subject_version"`
	ProfileVersion    *string           `json:"profile_version"`
	ProfileDigest     *string           `json:"profile_digest"`
	ToolVersion       *string           `json:"tool_version"`
	ReporterVersion   string            `json:"reporter_version"`
	ContractDigests   map[string]string `json:"contract_digests"`
	RequiredCaseRefs  []string          `json:"required_case_refs"`
	Provenance        map[string]any    `json:"provenance"`
	Summary           summaryJSON       `json:"summary"`
	Passed            bool              `json:"passed"`
	NativeConformance bool              `json:"native_conformance"`
	ProbeSetDigest    *string           `json:"probe_set_digest"`
	Claim             Claim             `json:"claim"`
	ContractVersions  map[string]string `json:"contract_versions"`
	ContractGaps      []string          `json:"unsupported_contract_gaps"`
	CapabilityGaps    []string          `json:"unsupported_capability_gaps"`
	Cases             []caseJSON        `json:"cases"`
	Diagnostics       []diagnosticJSON  `json:"diagnostics"`
}

// orderedCounts is a JSON object whose members keep their insertion order.
type orderedCounts struct {
	keys   []string
	counts map[string]int
}

func (o orderedCounts) MarshalJSON() ([]byte, error) {
	buffer := []byte{'{'}
	for index, key := range o.keys {
		if index > 0 {
			buffer = append(buffer, ',')
		}
		name, err := json.Marshal(key)
		if err != nil {
			return nil, err
		}
		buffer = append(append(append(buffer, name...), ':'), []byte(strconv.Itoa(o.counts[key]))...)
	}
	return append(buffer, '}'), nil
}

// encodeReport writes the machine-readable report projection. The caller
// validates the report first.
func encodeReport(r Report, reporterVersion string) ([]byte, error) {
	cases := make([]caseJSON, 0, len(r.Cases))
	for _, item := range r.Cases {
		cases = append(cases, encodeCase(item))
	}
	return json.Marshal(reportJSON{
		Profile: r.Profile, SubjectKind: r.subjectKind(), SubjectName: optional(r.SubjectName), SubjectVersion: optional(r.SubjectVersion),
		ProfileVersion: optional(r.ProfileVersion), ProfileDigest: optional(r.ProfileDigest), ToolVersion: optional(r.ToolVersion),
		ReporterVersion: reporterVersion, ContractDigests: mapOf(r.ContractDigests), RequiredCaseRefs: list(r.RequiredCaseRefs),
		Provenance: provenanceOf(r.Provenance), Summary: summary(r), Passed: r.Passed, NativeConformance: r.NativeConformance,
		ProbeSetDigest: optional(r.ProbeSetDigest), Claim: r.Claim, ContractVersions: mapOf(r.ContractVersions),
		ContractGaps: list(r.ContractGaps), CapabilityGaps: list(r.CapabilityGaps), Cases: cases, Diagnostics: encodeDiagnostics(r.Diagnostics),
	})
}

func encodeCase(c Case) caseJSON {
	return caseJSON{
		PolicyBinding: c.PolicyBinding, MixedBinding: mixedJSON(c.MixedBinding), ModularControl: modularJSON(c.ModularControl),
		Name: c.Name, Contract: c.Contract, Valid: c.Valid, Passed: c.Passed, Basis: c.basis(), Strength: optional(c.Strength),
		Outcome: c.outcome(), ProbeKind: optional(c.ProbeKind), ProbeDigest: optional(c.ProbeDigest), ProbeSetDigest: optional(c.ProbeSetDigest),
		EnvelopeDigest: optional(c.EnvelopeDigest), Configuration: optional(c.Configuration), TargetBinding: optional(c.TargetBinding),
		Expected: list(c.Expected), Accounted: list(c.Accounted), ExpectedStrengths: list(c.ExpectedStrengths), ActualStrengths: list(c.ActualStrengths),
		PortableUnchanged: c.PortableUnchanged, NativeUnchanged: c.NativeUnchanged, CleanupVerified: c.CleanupVerified,
		ResidualState: list(c.ResidualState), EvidenceRefs: list(c.EvidenceRefs), Feature: optional(c.Feature), Declared: optional(c.Declared),
		Effective: optional(c.Effective), FiniteScope: optional(c.FiniteScope), Limitations: list(c.Limitations), ExplicitNonClaims: list(c.ExplicitNonClaims),
		ClaimBindings: claims(c.ClaimBindings), RealizationOwner: optional(c.RealizationOwner), EvidenceOrigin: optional(c.EvidenceOrigin),
		ProfileDigest: optional(c.ProfileDigest), ManifestDigest: optional(c.ManifestDigest), ToolDigest: optional(c.ToolDigest),
		EnvironmentDigest: optional(c.EnvironmentDigest), Diagnostics: encodeDiagnostics(c.Diagnostics),
	}
}

func encodeDiagnostics(items []diagnostic.Diagnostic) []diagnosticJSON {
	result := make([]diagnosticJSON, 0, len(items))
	for _, item := range items {
		result = append(result, diagnosticJSON{Code: item.Code, Domain: item.Domain, Address: item.Address, Severity: item.Severity, Message: item.Message})
	}
	return result
}

func claims(values []Claim) []Claim {
	if values == nil {
		return []Claim{}
	}
	return values
}

func mapOf(values map[string]string) map[string]string {
	if values == nil {
		return map[string]string{}
	}
	return values
}

func provenanceOf(values map[string]any) map[string]any {
	if values == nil {
		return map[string]any{}
	}
	return values
}

// summary describes the selected finite scope of the report.
func summary(r Report) summaryJSON {
	result := summaryJSON{RequestedProfile: r.Profile, MissingChecks: missingChecks(r), Support: []supportJSON{}}
	if r.Passed {
		result.AchievedProfile = optional(r.Profile)
	}
	result.Checks = outcomeCounts(r.Cases)
	bases := []ExecutionBasis{}
	for _, item := range r.Cases {
		if !slices.Contains(bases, item.basis()) {
			bases = append(bases, item.basis())
		}
		if item.Feature != "" {
			support := supportJSON{Check: item.ref(), Feature: item.Feature, Declared: optional(item.Declared), Effective: optional(item.Effective), EvidenceOrigin: optional(item.EvidenceOrigin)}
			if item.EvidenceOrigin == originObserved {
				support.Observed = optional(item.outcome())
			}
			result.Support = append(result.Support, support)
		}
	}
	slices.Sort(bases)
	result.ValidationBasis = basisJSON{Bases: bases, EvidenceScope: r.Claim.EvidenceScope, QuantifierScope: r.Claim.QuantifierScope, EvidenceBoundary: r.Claim.EvidenceBoundary}
	limitations, nonClaims := slices.Clone(r.Claim.Limitations), slices.Clone(r.Claim.ExplicitNonClaims)
	for _, item := range r.Cases {
		limitations = append(limitations, item.Limitations...)
		nonClaims = append(nonClaims, item.ExplicitNonClaims...)
	}
	result.Limitations, result.ExplicitNonClaims = unique(limitations), unique(nonClaims)
	return result
}

const originObserved = "observed-execution"

// outcomeCounts counts the passed, failed and unsupported outcomes, then any
// other outcome in case order.
func outcomeCounts(cases []Case) orderedCounts {
	counts := orderedCounts{keys: []string{OutcomePassed, OutcomeFailed, OutcomeUnsupported}, counts: map[string]int{}}
	for _, item := range cases {
		outcome := item.outcome()
		if !slices.Contains(counts.keys, outcome) {
			counts.keys = append(counts.keys, outcome)
		}
		counts.counts[outcome]++
	}
	return counts
}

// missingChecks returns the required case references without a case, sorted.
func missingChecks(r Report) []string {
	present := map[string]bool{}
	for _, item := range r.Cases {
		present[item.ref()] = true
	}
	missing := []string{}
	for _, ref := range r.RequiredCaseRefs {
		if !present[ref] && !slices.Contains(missing, ref) {
			missing = append(missing, ref)
		}
	}
	slices.Sort(missing)
	return missing
}

// unique keeps the first occurrence of each value, in order.
func unique(values []string) []string {
	result := []string{}
	for _, value := range values {
		if !slices.Contains(result, value) {
			result = append(result, value)
		}
	}
	return result
}
