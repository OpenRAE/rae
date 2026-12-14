package conformance

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"strconv"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
)

const (
	processorSuite        = "processor-compile-plan/v1"
	processorContract     = "processor-manifest-v2"
	backendContract       = "backend-manifest-v2"
	featureCompilation    = "compilation"
	featurePlanning       = "planning"
	processorLimitation   = "Finite processor checks only; no full semantic-profile qualification or native backend execution."
	probeSourceLimit      = 1 << 20
	manifestByteLimit     = 1 << 20
	manifestDepthLimit    = 64
	addressProcessor      = "processor"
	semanticProfileID     = "reference-stack-v1"
	semanticProfileFile   = "profiles/semantic/reference-stack-v1.json"
	validationProfileID   = "raes-structural-validation"
	validationProfileVer  = "v1"
	validationSubjectKind = "published_claim"
)

// ErrParseRefused marks a source that the SDL parser refused. A Processor
// wraps it to distinguish a parse refusal from any other failure.
var ErrParseRefused = errors.New("conformance: SDL parse refused")

// Processor is the processor implementation under check. The caller selects
// it explicitly; the suite loads no implementation itself.
type Processor interface {
	// Manifest returns the processor manifest.
	Manifest() (binding.ProcessorManifestV2, error)
	// Realize compiles and plans one SDL source against a backend manifest.
	// A parse refusal wraps ErrParseRefused.
	Realize(ctx context.Context, source []byte, backend binding.BackendManifestV2) (Realization, error)
}

// Realization is the result of one Realize call. Diagnostics holds any
// result-level diagnostic that is not part of a stage.
type Realization struct {
	Compilation, Planning, Diagnostics []diagnostic.Diagnostic
	Plan                               planning.ExecutionPlan
}

// Probe is one finite SDL input. A negative probe without error codes
// needs a parse refusal; with codes it needs those compilation errors.
type Probe struct {
	Name                  string   `json:"name"`
	Source                string   `json:"source"`
	Valid                 bool     `json:"valid"`
	ExpectedErrorCodes    []string `json:"expected_error_codes"`
	ExpectedPlanAddresses []string `json:"expected_plan_addresses"`
}

// MarshalJSON writes the probe identity form, with empty lists for absent
// expectations.
func (p Probe) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Name                  string   `json:"name"`
		Source                string   `json:"source"`
		Valid                 bool     `json:"valid"`
		ExpectedErrorCodes    []string `json:"expected_error_codes"`
		ExpectedPlanAddresses []string `json:"expected_plan_addresses"`
	}{p.Name, p.Source, p.Valid, list(p.ExpectedErrorCodes), list(p.ExpectedPlanAddresses)})
}

// DefaultProbes returns the built-in probes: one valid scenario and one
// syntax error.
func DefaultProbes() []Probe {
	return []Probe{
		{Name: "valid-scenario", Source: "name: conformance\nnodes:\n  vm:\n    type: compute\n    resources: {ram: 1 gib, cpu: 1}\n", Valid: true, ExpectedPlanAddresses: []string{"provision.node.vm"}},
		{Name: "invalid-syntax", Source: "name: [\n"},
	}
}

// ProcessorRequest selects the features and probes of a processor check.
// A nil Features selects compilation and planning; a nil Probes selects the
// default probes. The backend manifest is a planning input only.
type ProcessorRequest struct {
	Backend  binding.BackendManifestV2
	Features []string
	Probes   []Probe
}

var probeName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

// selectionInvalid is the refusal of an invalid probe or feature selection.
func selectionInvalid() error {
	return fault.New(fault.InvalidInput, "conformance-selection-invalid", nil)
}

// CheckProcessor checks a processor with the finite probe suite. It does not
// qualify the full semantic profile. Unknown or unchecked features stay
// unsupported, whatever the manifest declares. An invalid selection is an
// InvalidInput fault. A canceled context is an Operational fault and gives
// no report.
func (c *Checker) CheckProcessor(ctx context.Context, target Processor, request ProcessorRequest) (Report, error) {
	if err := ctx.Err(); err != nil {
		return Report{}, fault.New(fault.Operational, "conformance-canceled", err)
	}
	features, probes := request.Features, request.Probes
	if features == nil {
		features = []string{featureCompilation, featurePlanning}
	}
	if probes == nil {
		probes = DefaultProbes()
	}
	if err := checkSelection(features, probes); err != nil {
		return Report{}, err
	}
	semantic, err := c.semanticProfile()
	if err != nil {
		return Report{}, err
	}
	backendDigest, err := c.backendDigest(request.Backend)
	if err != nil {
		return Report{}, err
	}
	run := processorRun{checker: c, target: target, backend: request.Backend, backendDigest: backendDigest, features: features, probes: probes}
	return run.report(ctx, semantic)
}

func checkSelection(features []string, probes []Probe) error {
	if len(features) == 0 || len(unique(features)) != len(features) {
		return selectionInvalid()
	}
	names := []string{}
	for _, probe := range probes {
		if !probeName.MatchString(probe.Name) || len(probe.Source) > probeSourceLimit || slices.Contains(names, probe.Name) {
			return selectionInvalid()
		}
		names = append(names, probe.Name)
	}
	return nil
}

// semanticProcessing is the processing part of a semantic profile.
type semanticProcessing struct {
	ID        string
	Version   string
	Digest    string
	Contracts []string
	Bindings  [][2]string
}

// semanticProfile reads the reference semantic profile with its defaults.
func (c *Checker) semanticProfile() (semanticProcessing, error) {
	for _, document := range c.profiles.Documents() {
		if document.Path != semanticProfileFile {
			continue
		}
		defaulted, err := c.schemas.Defaulted(document.ContractID, document.JSON, ingress.Limits{MaxBytes: manifestByteLimit, MaxDepth: manifestDepthLimit})
		if err != nil {
			return semanticProcessing{}, err
		}
		digestValue, err := jcsDigest(defaulted)
		if err != nil {
			return semanticProcessing{}, err
		}
		var profile struct {
			ID         string `json:"profile_id"`
			Version    string `json:"schema_version"`
			Processing struct {
				Contracts []string `json:"required_contracts"`
				Bindings  []struct {
					Scope  string `json:"scope"`
					Family string `json:"family"`
				} `json:"required_bindings"`
			} `json:"processing"`
		}
		if err := json.Unmarshal(document.JSON, &profile); err != nil {
			return semanticProcessing{}, fault.New(fault.Operational, "semantic-profile-invalid", nil)
		}
		result := semanticProcessing{ID: profile.ID, Version: profile.Version, Digest: digestValue, Contracts: profile.Processing.Contracts}
		for _, item := range profile.Processing.Bindings {
			result.Bindings = append(result.Bindings, [2]string{item.Scope, item.Family})
		}
		return result, nil
	}
	return semanticProcessing{}, fault.New(fault.Operational, "semantic-profile-missing", nil)
}

// backendDigest returns the digest of the published backend manifest
// payload. The model projection applies the serializer omissions. The
// payload then omits an absent realization envelope and time declaration.
func (c *Checker) backendDigest(manifest binding.BackendManifestV2) (string, error) {
	normalized, err := admission.NormalizeBackendManifest(c.admission, manifest)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(normalized)
	if err != nil {
		return "", err
	}
	projected, err := admission.ManifestModelProjection(c.admission, backendContract, raw)
	if err != nil {
		return "", err
	}
	var payload map[string]any
	if err := json.Unmarshal(projected, &payload); err != nil {
		return "", err
	}
	dropNull(payload, "realization_envelope")
	if capabilities, ok := payload["capabilities"].(map[string]any); ok {
		dropNull(capabilities, "time")
	}
	return jcsDigest(payload)
}

// dropNull removes a member whose value is null.
func dropNull(object map[string]any, name string) {
	if value, present := object[name]; present && value == nil {
		delete(object, name)
	}
}

// processorManifest is the checked processor manifest.
type processorManifest struct {
	Name, Version, Digest string
	Contracts, Features   []string
	Bindings              [][2]string
}

type processorRun struct {
	checker       *Checker
	target        Processor
	backend       binding.BackendManifestV2
	backendDigest string
	features      []string
	probes        []Probe
}

func (p processorRun) report(ctx context.Context, semantic semanticProcessing) (Report, error) {
	manifest, diagnostics := p.manifest(ctx)
	cases := []Case{}
	var contractGaps, capabilityGaps []string
	if manifest != nil {
		for _, required := range semantic.Contracts {
			if !slices.Contains(manifest.Contracts, required) {
				contractGaps = append(contractGaps, required)
			}
		}
		slices.Sort(contractGaps)
		cases, capabilityGaps = p.featureCases(ctx, *manifest)
		diagnostics = append(diagnostics, p.scopeDiagnostics(semantic, *manifest)...)
	}
	// A run that the caller canceled is no evidence: a canceled call could
	// look like a refusal that a negative probe expects.
	if err := ctx.Err(); err != nil {
		return Report{}, fault.New(fault.Operational, "conformance-canceled", err)
	}
	for index := range cases {
		cases[index].Configuration = p.backendDigest
	}
	refs := make([]string, 0, len(cases))
	for _, item := range cases {
		refs = append(refs, item.ref())
	}
	suiteDigest, err := jcsDigest(map[string]any{"suite": processorSuite, "features": p.features, "probes": p.probes})
	if err != nil {
		return Report{}, err
	}
	digests, err := p.checker.contractDigests(semantic.Contracts)
	if err != nil {
		return Report{}, err
	}
	provenance, err := p.checker.processorProvenance(semantic, p.features, p.probes, p.backendDigest)
	if err != nil {
		return Report{}, err
	}
	versions := map[string]string{}
	for _, id := range semantic.Contracts {
		versions[id] = id
	}
	report := Report{
		Profile: processorSuite, Cases: cases, Diagnostics: diagnostics, SubjectKind: subjectProcessor,
		ProfileVersion: "v1", ProfileDigest: suiteDigest, ToolVersion: p.checker.version, ContractVersions: versions,
		ContractDigests: digests, ContractGaps: contractGaps, CapabilityGaps: capabilityGaps, RequiredCaseRefs: refs, Provenance: provenance,
		Claim: boundedClaim(processorSuite, cases, claimScope{
			left: "processor-conformance:selected-implementation", right: "processor-suite:" + processorSuite,
			subject:  "Finite processor compile and plan conformance",
			boundary: "Only the selected processor inputs, requested features, and planning backend. No full semantic profile or native backend qualification.",
		}),
	}
	if manifest != nil {
		report.SubjectName, report.SubjectVersion = manifest.Name, manifest.Version
	}
	report.Passed = len(cases) > 0 && len(diagnostics) == 0 && len(contractGaps) == 0 && allPassed(cases)
	return report, nil
}

func allPassed(cases []Case) bool {
	for _, item := range cases {
		if !item.Passed {
			return false
		}
	}
	return true
}

// manifest checks the processor manifest. A refused manifest gives a
// diagnostic, and the suite runs no probe.
func (p processorRun) manifest(ctx context.Context) (*processorManifest, []diagnostic.Diagnostic) {
	refused := []diagnostic.Diagnostic{newDiagnostic(codeProcessorManifest, addressProcessor, "The processor manifest failed contract validation.")}
	transport, err := p.target.Manifest()
	if err != nil {
		slog.ErrorContext(ctx, "processor manifest failed", slog.String("failure_class", "foreign"))
		return nil, refused
	}
	raw, err := json.Marshal(transport)
	if err != nil {
		return nil, refused
	}
	limits := ingress.Limits{MaxBytes: manifestByteLimit, MaxDepth: manifestDepthLimit}
	if p.checker.admission.CheckPortable(processorContract, raw, limits) != nil {
		return nil, refused
	}
	projected, err := admission.ManifestModelProjection(p.checker.admission, processorContract, raw)
	if err != nil {
		return nil, refused
	}
	canonical, err := canonjson.JCS(projected)
	if err != nil {
		return nil, refused
	}
	manifestDigest := digest.SHA256(canonical)
	var fields struct {
		Identity struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"identity"`
		Contracts    []string `json:"supported_contract_versions"`
		Capabilities struct {
			Features []string `json:"supported_features"`
		} `json:"capabilities"`
		Bindings []struct {
			Scope  string `json:"scope"`
			Family string `json:"family"`
		} `json:"concept_bindings"`
	}
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, refused
	}
	result := &processorManifest{Name: fields.Identity.Name, Version: fields.Identity.Version, Digest: manifestDigest, Contracts: fields.Contracts, Features: fields.Capabilities.Features}
	for _, item := range fields.Bindings {
		result.Bindings = append(result.Bindings, [2]string{item.Scope, item.Family})
	}
	return result, nil
}

// featureCases returns the manifest case, an unsupported case for each
// unchecked feature and the probe cases of each checked feature.
func (p processorRun) featureCases(ctx context.Context, manifest processorManifest) ([]Case, []string) {
	cases := []Case{{Name: "manifest", Contract: processorContract, Valid: true, Passed: true, Strength: StrengthStructural, EvidenceOrigin: originDeclared}}
	var gaps []string
	for _, feature := range p.features {
		if !slices.Contains(manifest.Features, feature) || feature != featureCompilation && feature != featurePlanning {
			gaps = append(gaps, feature)
			cases = append(cases, unsupportedFeature(feature, slices.Contains(manifest.Features, feature), len(cases)))
			continue
		}
		for _, probe := range p.probes {
			if probe.Valid || feature == featureCompilation {
				cases = append(cases, p.probeCase(ctx, probe, feature, manifest.Digest))
			}
		}
	}
	return cases, gaps
}

func unsupportedFeature(feature string, declared bool, ordinal int) Case {
	level := "undeclared"
	if declared {
		level = originDeclared
	}
	return Case{
		Name: "support-" + strconv.Itoa(ordinal), Contract: processorContract, Valid: true, Outcome: OutcomeUnsupported,
		Feature: feature, Declared: level, Limitations: []string{"No behavioral check is available for this requested feature in this suite."},
		Diagnostics: []diagnostic.Diagnostic{newDiagnostic(codeProcessorUnverified, addressProcessor, "Select an available and declared feature, or supply a governed specialist check.")},
	}
}

// scopeDiagnostics reports missing concept bindings and a missing positive
// probe.
func (p processorRun) scopeDiagnostics(semantic semanticProcessing, manifest processorManifest) []diagnostic.Diagnostic {
	var diagnostics []diagnostic.Diagnostic
	for _, required := range semantic.Bindings {
		if !slices.Contains(manifest.Bindings, required) {
			diagnostics = append(diagnostics, newDiagnostic(codeProcessorBindings, addressProcessor, "Declare the processing profile's required concept bindings."))
			break
		}
	}
	if !slices.ContainsFunc(p.probes, func(probe Probe) bool { return probe.Valid }) {
		diagnostics = append(diagnostics, newDiagnostic(codeProcessorProbesMissing, addressProcessor, "Select at least one positive processor probe; absent execution cannot qualify support."))
	}
	return diagnostics
}

// probeCase runs one probe for one feature.
func (p processorRun) probeCase(ctx context.Context, probe Probe, feature, manifestDigest string) Case {
	passed, diagnostics := p.evaluate(ctx, probe, feature)
	if !passed {
		diagnostics = append(diagnostics, newDiagnostic(codeProcessorCheckFailed, addressProcessor, "The requested processor check did not meet its expectation. Repair the implementation or narrow its declaration."))
	}
	probeDigest, err := jcsDigest(probe)
	if err != nil {
		probeDigest = ""
	}
	result := Case{
		Name: probe.Name + "-" + feature, Contract: processorContract, Valid: probe.Valid, Passed: passed, Diagnostics: diagnostics,
		Basis: HermeticLive, ProbeKind: addressProcessor, Feature: feature, Declared: originDeclared, EvidenceOrigin: originObserved,
		RealizationOwner: addressProcessor, ManifestDigest: manifestDigest, ProbeDigest: probeDigest,
		EvidenceRefs: []string{"processor-probe:" + probe.Name + ":" + probeDigest},
		FiniteScope:  "The selected SDL input and planning backend only.", Limitations: []string{processorLimitation},
	}
	if passed && probe.Valid && feature == featurePlanning {
		result.Strength = StrengthStructural
	}
	return result
}

// evaluate runs the processor and judges the result against the probe.
func (p processorRun) evaluate(ctx context.Context, probe Probe, feature string) (bool, []diagnostic.Diagnostic) {
	result, err := p.target.Realize(ctx, []byte(probe.Source), p.backend)
	if errors.Is(err, ErrParseRefused) {
		return !probe.Valid && len(probe.ExpectedErrorCodes) == 0, []diagnostic.Diagnostic{newDiagnostic(codeProcessorParseRefused, addressProcessor, "The SDL parser refused the source.")}
	}
	if err != nil {
		slog.ErrorContext(ctx, "processor conformance call failed", slog.String("failure_class", "foreign"))
		return false, []diagnostic.Diagnostic{newDiagnostic(codeProcessorCheckFailed, addressProcessor, "The processor call failed.")}
	}
	diagnostics := stageDiagnostics(result)
	if feature == featureCompilation {
		diagnostics = slices.DeleteFunc(diagnostics, func(item diagnostic.Diagnostic) bool { return item.Address == "/processor/planning" })
	}
	if !probe.Valid {
		observed := []string{}
		for _, item := range result.Compilation {
			if item.Severity == severityError {
				observed = append(observed, item.Code)
			}
		}
		return len(probe.ExpectedErrorCodes) > 0 && containsAll(observed, probe.ExpectedErrorCodes), diagnostics
	}
	compiled := !hasError(result.Compilation)
	if feature == featurePlanning {
		diagnostics = append(diagnostics, p.planningDiagnostics(result, probe)...)
		compiled = compiled && result.Plan != nil && result.Plan.Valid()
	}
	return compiled && !hasError(diagnostics), diagnostics
}

func containsAll(values, required []string) bool {
	for _, item := range required {
		if !slices.Contains(values, item) {
			return false
		}
	}
	return true
}

var safeCode = regexp.MustCompile(`^[a-z0-9]+(?:[.-][a-z0-9]+)*$`)

// stageDiagnostics keeps each stage's codes and severities without the
// processor's own messages or values. A result-level code that a stage
// already reported is not repeated.
func stageDiagnostics(result Realization) []diagnostic.Diagnostic {
	type key struct{ stage, code string }
	order := []key{}
	byKey := map[key]diagnostic.Diagnostic{}
	seen := map[string]bool{}
	stages := []struct {
		name  string
		items []diagnostic.Diagnostic
	}{{featureCompilation, result.Compilation}, {featurePlanning, result.Planning}, {"result", result.Diagnostics}}
	for _, stage := range stages {
		for _, item := range stage.items {
			if stage.name == "result" && seen[item.Code] {
				continue
			}
			code := item.Code
			if !safeCode.MatchString(code) || len(code) > 128 {
				code = codeProcessorDiagnostic
			}
			k := key{stage.name, code}
			if _, present := byKey[k]; !present {
				order = append(order, k)
			}
			byKey[k] = diagnostic.Diagnostic{Code: code, Domain: addressProcessor, Address: "/processor/" + stage.name, Severity: item.Severity,
				Message: "Processor returned a diagnostic. Inspect that stage through the implementation's safe diagnostic interface."}
			seen[item.Code] = true
		}
	}
	diagnostics := make([]diagnostic.Diagnostic, 0, len(order))
	for _, k := range order {
		diagnostics = append(diagnostics, byKey[k])
	}
	return diagnostics
}

// planningDiagnostics checks each phase plan with its contract check, the
// expected plan addresses and the backend manifest of the plan.
func (p processorRun) planningDiagnostics(result Realization, probe Probe) []diagnostic.Diagnostic {
	if result.Plan == nil {
		return []diagnostic.Diagnostic{newDiagnostic(codeProcessorPlan, addressProcessor, "The processor returned no plan.")}
	}
	var diagnostics []diagnostic.Diagnostic
	addresses := []string{}
	for _, phase := range []struct {
		contract string
		plan     any
	}{
		{"provisioning-plan-v1", result.Plan.Provisioning()},
		{"orchestration-plan-v1", result.Plan.Orchestration()},
		{"evaluation-plan-v1", result.Plan.Evaluation()},
	} {
		raw, err := json.Marshal(phase.plan)
		if err != nil {
			diagnostics = append(diagnostics, newDiagnostic(CodeSchemaInvalid, phase.contract, "The plan could not be encoded."))
			continue
		}
		diagnostics = append(diagnostics, p.checker.schemaGate(phase.contract, raw)...)
		addresses = append(addresses, planAddresses(raw)...)
	}
	if !containsAll(addresses, probe.ExpectedPlanAddresses) {
		diagnostics = append(diagnostics, newDiagnostic(codeProcessorPlan, addressProcessor, "The plan omits an expected probe address. Repair planning coverage."))
	}
	if planDigest, err := p.checker.backendDigest(result.Plan.Manifest()); err != nil || planDigest != p.backendDigest {
		diagnostics = append(diagnostics, newDiagnostic(codeProcessorBackend, addressProcessor, "The returned plan uses a different backend declaration."))
	}
	return diagnostics
}

// planAddresses returns the operation addresses of one phase plan.
func planAddresses(raw []byte) []string {
	var plan struct {
		Operations []struct {
			Address string `json:"address"`
		} `json:"operations"`
	}
	if json.Unmarshal(raw, &plan) != nil {
		return nil
	}
	addresses := make([]string, 0, len(plan.Operations))
	for _, operation := range plan.Operations {
		addresses = append(addresses, operation.Address)
	}
	return addresses
}
