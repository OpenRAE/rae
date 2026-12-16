package conformance

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

const (
	timeDomain   = "time-conformance"
	timeRequires = "time model requires "
)

func timeDiagnostic(code, address, message string) diagnostic.Diagnostic {
	return diagnostic.Diagnostic{Code: code, Domain: timeDomain, Address: address, Message: message, Severity: severityError}
}

// timeDeclaration is the part of a time model that the time check reads.
type timeDeclaration struct {
	Domains map[string]struct {
		Kind string `json:"kind"`
	} `json:"domains"`
	Clocks   map[string]timeClock `json:"clocks"`
	Policies map[string]struct {
		Address         string `json:"address"`
		Clock           string `json:"clock_address"`
		Advancement     string `json:"advancement_mode"`
		Synchronization string `json:"synchronization_mode"`
		Reset           string `json:"reset_behavior"`
		Replay          string `json:"replay_behavior"`
	} `json:"progression_policies"`
	Mappings map[string]struct {
		Kind string `json:"mapping_kind"`
	} `json:"mappings"`
	Constraints map[string]struct {
		Kind string `json:"kind"`
	} `json:"temporal_constraints"`
}

type timeClock struct {
	Domain        string  `json:"time_domain_address"`
	AuthorityKind string  `json:"authority_kind"`
	AuthorityRef  *string `json:"authority_ref"`
	Pause         bool    `json:"supports_pause"`
	Jump          bool    `json:"supports_jump"`
	Policy        *string `json:"progression_policy_address"`
}

// timeCapability is the time declaration of a backend manifest.
type timeCapability struct {
	Domains         []string `json:"supported_domain_kinds"`
	Authorities     []string `json:"supported_authority_kinds"`
	Advancement     []string `json:"supported_advancement_modes"`
	Synchronization []string `json:"supported_synchronization_modes"`
	Mappings        []string `json:"supported_mapping_kinds"`
	Constraints     []string `json:"supported_constraint_kinds"`
	Reset           []string `json:"supported_reset_behaviors"`
	Replay          []string `json:"supported_replay_behaviors"`
	MaxDomains      *int     `json:"max_time_domains"`
	MaxClocks       *int     `json:"max_clocks"`
	Pause           bool     `json:"supports_pause"`
	Jump            bool     `json:"supports_jump"`
	Rational        bool     `json:"supports_exact_rational_mappings"`
	History         bool     `json:"supports_append_only_history"`
	Provenance      bool     `json:"supports_run_provenance"`
}

// TimeEvidence holds the optional runtime readback and run disclosure of a
// time claim. A nil value is missing evidence.
type TimeEvidence struct {
	RuntimeState, Provenance *validation.Value
	RunID                    *string
}

// CheckTimeModel verifies a shared-time claim: the backend time capability,
// the runtime clock readback and the run-scoped realized-time disclosure.
func (c *Checker) CheckTimeModel(manifest binding.BackendManifestV2, declaration validation.Value, evidence TimeEvidence) []diagnostic.Diagnostic {
	diagnostics := []diagnostic.Diagnostic{}
	model, defaulted, digestValue, err := c.timeDeclaration(declaration)
	if err != nil {
		return []diagnostic.Diagnostic{timeDiagnostic("conformance.time-capability-gap", "capabilities.time", "The time model could not be read.")}
	}
	normalized, err := admission.NormalizeBackendManifest(c.admission, manifest)
	if err != nil {
		normalized = manifest
	}
	for _, gap := range timeGaps(normalized, model) {
		diagnostics = append(diagnostics, timeDiagnostic("conformance.time-capability-gap", "capabilities.time", gap))
	}
	if evidence.RuntimeState == nil {
		diagnostics = append(diagnostics, timeDiagnostic("conformance.time-runtime-state-missing", "runtime.snapshot.time-model-state", "Time conformance requires typed runtime clock readback."))
	} else if !runtimeStateHolds(model, digestValue, *evidence.RuntimeState) {
		diagnostics = append(diagnostics, timeDiagnostic("conformance.time-runtime-state-invalid", "runtime.snapshot.time-model-state", "The runtime clock readback does not match the admitted time model."))
	}
	if evidence.Provenance == nil {
		diagnostics = append(diagnostics, timeDiagnostic("conformance.realized-time-provenance-missing", "experiment.run.realized-time-model", "Time conformance requires run-scoped realized-time provenance."))
	} else if !c.provenanceHolds(defaulted, digestValue, *evidence.Provenance, evidence.RunID) {
		diagnostics = append(diagnostics, timeDiagnostic("conformance.realized-time-provenance-invalid", "experiment.run.realized-time-model", "The realized-time provenance does not match the admitted time model."))
	}
	return diagnostics
}

// timeDeclaration reads a time model with its defaults and its sorted ASCII
// JSON digest.
func (c *Checker) timeDeclaration(declaration validation.Value) (timeDeclaration, any, string, error) {
	defaulted, err := c.schemas.Defaulted("time-model-v1", declaration.JSON(), payloadLimits())
	if err != nil {
		return timeDeclaration{}, nil, "", err
	}
	raw, err := json.Marshal(defaulted)
	if err != nil {
		return timeDeclaration{}, nil, "", err
	}
	var model timeDeclaration
	if err = json.Unmarshal(raw, &model); err != nil {
		return timeDeclaration{}, nil, "", err
	}
	canonical, err := canonjson.Sorted(raw, true)
	if err != nil {
		return timeDeclaration{}, nil, "", err
	}
	return model, defaulted, digest.SHA256(canonical), nil
}

// timeGaps returns the capability gaps of a time declaration.
func timeGaps(manifest binding.BackendManifestV2, model timeDeclaration) []string {
	capability := declaredTimeCapability(manifest)
	if capability == nil {
		return []string{"backend does not declare time capabilities"}
	}
	gaps := []string{}
	versions, _ := manifest.SupportedContractVersions.Value()
	missing := []string{}
	for _, contract := range []string{contractExperimentRun, "realized-time-model-v1", contractRuntimeSnapshot, "time-model-v1", "time-runtime-state-v1"} {
		if !slices.Contains(versions, contract) {
			missing = append(missing, contract)
		}
	}
	if len(missing) > 0 {
		gaps = append(gaps, "capabilities.time missing required contracts: "+strings.Join(missing, ", "))
	}
	for _, term := range timeTerms(capability, model) {
		unsupported := []string{}
		for _, value := range term.required {
			if !slices.Contains(term.supported, value) {
				unsupported = append(unsupported, value)
			}
		}
		if len(unsupported) > 0 {
			gaps = append(gaps, "unsupported time "+term.label+": "+strings.Join(unsupported, ", "))
		}
	}
	return append(gaps, timeLimitGaps(capability, model)...)
}

// declaredTimeCapability returns the time capability of a backend manifest,
// or nil when the manifest declares none.
func declaredTimeCapability(manifest binding.BackendManifestV2) *timeCapability {
	raw, ok := manifest.Capabilities.Value()
	if !ok {
		return nil
	}
	var fields struct {
		Time *timeCapability `json:"time"`
	}
	encoded, err := json.Marshal(raw)
	if err != nil || json.Unmarshal(encoded, &fields) != nil {
		return nil
	}
	return fields.Time
}

// timeTerm is one family of time-model terms and the backend's support.
type timeTerm struct {
	label               string
	required, supported []string
}

// timeTerms pairs each family of required time-model terms with the terms
// the backend supports, in the reference order.
func timeTerms(capability *timeCapability, model timeDeclaration) []timeTerm {
	domains := make([]string, 0, len(model.Domains))
	for _, domain := range model.Domains {
		domains = append(domains, domain.Kind)
	}
	mappings := make([]string, 0, len(model.Mappings))
	for _, mapping := range model.Mappings {
		mappings = append(mappings, mapping.Kind)
	}
	constraints := make([]string, 0, len(model.Constraints))
	for _, constraint := range model.Constraints {
		constraints = append(constraints, constraint.Kind)
	}
	return []timeTerm{
		{"domain kinds", uniqueSorted(domains), capability.Domains},
		{"authority kinds", clockTerms(model.Clocks), capability.Authorities},
		{"advancement modes", policyTerms(model, "advancement"), capability.Advancement},
		{"synchronization modes", policyTerms(model, "synchronization"), capability.Synchronization},
		{"mapping kinds", uniqueSorted(mappings), capability.Mappings},
		{"constraint kinds", uniqueSorted(constraints), capability.Constraints},
		{"reset behaviors", policyTerms(model, "reset"), capability.Reset},
		{"replay behaviors", policyTerms(model, "replay"), capability.Replay},
	}
}

func timeLimitGaps(capability *timeCapability, model timeDeclaration) []string {
	gaps := []string{}
	if capability.MaxDomains != nil && len(model.Domains) > *capability.MaxDomains {
		gaps = append(gaps, timeRequires+strconv.Itoa(len(model.Domains))+" domains; backend limit is "+strconv.Itoa(*capability.MaxDomains))
	}
	if capability.MaxClocks != nil && len(model.Clocks) > *capability.MaxClocks {
		gaps = append(gaps, timeRequires+strconv.Itoa(len(model.Clocks))+" clocks; backend limit is "+strconv.Itoa(*capability.MaxClocks))
	}
	pause, jump := false, false
	for _, clock := range model.Clocks {
		pause, jump = pause || clock.Pause, jump || clock.Jump
	}
	for _, requirement := range []struct {
		required, supported bool
		label               string
	}{{pause, capability.Pause, "pause control"}, {jump, capability.Jump, "jump control"}, {len(model.Mappings) > 0, capability.Rational, "exact rational mappings"},
		{true, capability.History, "append-only clock transition history"}, {true, capability.Provenance, "realized run provenance"}} {
		if requirement.required && !requirement.supported {
			gaps = append(gaps, timeRequires+requirement.label)
		}
	}
	return gaps
}

// kinds returns the sorted distinct values of a field over map entries.
func kinds[T any](values map[string]T, field func(T) string) []string {
	result := []string{}
	for _, value := range values {
		result = append(result, field(value))
	}
	return uniqueSorted(result)
}

// uniqueSorted sorts the values and removes duplicates.
func uniqueSorted(values []string) []string {
	slices.Sort(values)
	return slices.Compact(values)
}

func clockTerms(clocks map[string]timeClock) []string {
	return kinds(clocks, func(clock timeClock) string { return clock.AuthorityKind })
}

func policyTerms(model timeDeclaration, field string) []string {
	result := []string{}
	for _, policy := range model.Policies {
		result = append(result, map[string]string{"advancement": policy.Advancement, "synchronization": policy.Synchronization, "reset": policy.Reset, "replay": policy.Replay}[field])
	}
	slices.Sort(result)
	return slices.Compact(result)
}

// runtimeStateHolds binds the runtime readback to the declaration: the
// digest, the clock set and each clock's domain, authority and policy.
func runtimeStateHolds(model timeDeclaration, digestValue string, value validation.Value) bool {
	var state struct {
		Digest string               `json:"declaration_digest"`
		Clocks map[string]timeClock `json:"clocks"`
	}
	if json.Unmarshal(value.JSON(), &state) != nil || state.Digest != digestValue || len(state.Clocks) != len(model.Clocks) {
		return false
	}
	policies := map[string]string{}
	for _, policy := range model.Policies {
		policies[policy.Clock] = policy.Address
	}
	for address, clock := range state.Clocks {
		declared, ok := model.Clocks[address]
		if !ok || clock.Domain != declared.Domain || clock.AuthorityKind != declared.AuthorityKind || !samePointer(clock.AuthorityRef, declared.AuthorityRef) {
			return false
		}
		expected, bound := policies[address]
		if clock.Policy == nil && bound || clock.Policy != nil && (!bound || *clock.Policy != expected) {
			return false
		}
	}
	return true
}

func samePointer(left, right *string) bool {
	return left == nil && right == nil || left != nil && right != nil && *left == *right
}

// provenanceHolds binds the run disclosure to the declaration: the declared
// model, its digest and the run.
func (c *Checker) provenanceHolds(declaration any, digestValue string, value validation.Value, runID *string) bool {
	defaulted, err := c.schemas.Defaulted("realized-time-model-v1", value.JSON(), payloadLimits())
	fields, ok := defaulted.(map[string]any)
	if err != nil || !ok {
		return false
	}
	if !sameJSON(fields["declared_model"], declaration) || fields["declaration_digest"] != digestValue {
		return false
	}
	return runID == nil || fields["run_id"] == *runID
}

// sameJSON reports whether two values have the same RFC 8785 form. Equal
// numbers compare equal whatever their source text.
func sameJSON(left, right any) bool {
	leftRaw, leftErr := json.Marshal(left)
	rightRaw, rightErr := json.Marshal(right)
	if leftErr != nil || rightErr != nil {
		return false
	}
	leftCanonical, leftErr := canonjson.JCS(leftRaw)
	rightCanonical, rightErr := canonjson.JCS(rightRaw)
	return leftErr == nil && rightErr == nil && bytes.Equal(leftCanonical, rightCanonical)
}
