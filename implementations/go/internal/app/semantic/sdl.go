package semantic

import (
	"context"
	"encoding/json"
	"slices"
	"unicode/utf8"

	"github.com/OpenRAE/rae/implementations/go/internal/app/pipeline"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/authoring"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

const (
	canonicalProfile = "raes-sdl-semantic/v2"
	parseDomain      = "sdl-parse"
	maxParseFindings = 20
)

// parseRefusalMessage is the fixed text of a parse refusal.
const parseRefusalMessage = "SDL input was rejected at the parse stage."

// The metadata fields that are not authoring planes.
var metadataFields = []string{"name", "version", "description", "semantic_revision", "module", "imports", "realization", "evidence_requirements"} //nolint:gochecknoglobals // A fixed set.

// runSDL dispatches one SDL source to its owning phase through the pipeline.
func (s *Service) runSDL(ctx context.Context, command Command, raw []byte) (Result, error) {
	result := newResult(command.Operation, command.Contract, command.MigrationPolicy)
	switch command.Operation {
	case termConformance:
		result.Status = Unsupported
		return result, nil
	case termParse, termValidate, "normalize", "resolve", termCompile, termTransform, termInspect:
	default:
		return refuse(result, Internal, diagnostic("cli.internal", "cli", "The semantic operation did not produce a result.")), nil
	}
	if !utf8.Valid(raw) {
		return refuse(result, Invalid, diagnostic("sdl.parse", parseDomain, parseRefusalMessage)), nil
	}
	request := pipeline.Request{Source: raw, MigrationPolicy: sdl.MigrationPolicy(command.MigrationPolicy), Through: pipeline.SemanticValidation}
	switch command.Operation {
	case termParse:
		request.Through = pipeline.Parse
	case termCompile:
		request.Through, request.Authored = pipeline.Compilation, true
	}
	admitted, err := pipeline.Run(ctx, request)
	if err != nil {
		return refusal(result, err)
	}
	result.Diagnostics = advisories(admitted)
	result.ValidationStrength = new("semantic")
	switch command.Operation {
	case termParse, termValidate:
		return s.admission(result, admitted)
	case termCompile:
		return compiled(result, admitted), nil
	case termInspect:
		return inspection(result, admitted.Document)
	default:
		return s.transformation(ctx, result, command, raw, admitted.Document)
	}
}

// refusal maps a classified pipeline failure to the value-free result.
func refusal(result Result, err error) (Result, error) {
	failure := pipeline.Classify(pipeline.Parse, err)
	if failure.Class != pipeline.Invalid {
		return Result{}, err
	}
	var findings []Diagnostic
	switch failure.Phase {
	case pipeline.SemanticValidation:
		findings = []Diagnostic{diagnostic("sdl.validation", "sdl-validation", "SDL semantic validation reported errors.")}
	case pipeline.Instantiation:
		findings = []Diagnostic{diagnostic("sdl.instantiation", "sdl-instantiation", "SDL instantiation reported errors.")}
	case pipeline.Compilation:
		findings = []Diagnostic{diagnostic("sdl.compile", "sdl-compile", "SDL input was rejected at the compile stage.")}
	case pipeline.Parse, pipeline.Planning:
		findings = parseFindings(failure)
	}
	return refuse(result, Invalid, findings...), nil
}

// parseFindings reports at most maxParseFindings source findings.
func parseFindings(failure *pipeline.Error) []Diagnostic {
	findings := make([]Diagnostic, 0, min(len(failure.Source), maxParseFindings))
	for _, item := range failure.Source[:min(len(failure.Source), maxParseFindings)] {
		findings = append(findings, Diagnostic{Code: item.Code, Domain: parseDomain, Address: item.Pointer, Message: parseRefusalMessage, Severity: item.Severity})
	}
	if len(findings) == 0 {
		findings = []Diagnostic{diagnostic("sdl.parse", parseDomain, parseRefusalMessage)}
	}
	return findings
}

func advisories(admitted pipeline.Result) []Diagnostic {
	findings := []Diagnostic{}
	for _, item := range admitted.SourceDiagnostics {
		findings = append(findings, Diagnostic{Code: item.Code, Domain: parseDomain, Address: item.Pointer, Message: "SDL source migration advisory.", Severity: item.Severity})
	}
	return findings
}

func (s *Service) admission(result Result, admitted pipeline.Result) (Result, error) {
	phase := "validated-authoring"
	if admitted.Document != nil && !admitted.Document.Validated() {
		phase, result.ValidationStrength = "parsed-authoring", new("structural")
	}
	summary, err := scenarioSummary(admitted.Document, phase)
	if err != nil {
		return Result{}, err
	}
	result.Payload = summary
	return result, nil
}

func scenarioSummary(document *authoring.Document, phase string) (map[string]any, error) {
	var fields map[string]any
	if err := json.Unmarshal(document.JSON(), &fields); err != nil {
		return nil, err
	}
	return map[string]any{termPhase: phase, termRootType: termObject, termScenarioName: fields["name"], "field_count": len(fields), "semantic_validated": document.Validated()}, nil
}

func compiled(result Result, admitted pipeline.Result) Result {
	model := admitted.Compilation.Model().View()
	counts := map[string]int{}
	sections := map[string]string{"network": "networks", "node": "node_deployments", "feature-binding": "feature_bindings", "proposition": "propositions", "assertion": "assertions", "inject": "injects", "event": "events", "script": "scripts", "story": "stories", "workflow": "workflows", "objective": "objectives"}
	for _, section := range sections {
		counts[section] = 0
	}
	for _, resource := range model.Resources {
		if section := sections[resource.Kind]; section != "" {
			counts[section]++
		}
	}
	for _, finding := range model.Diagnostics {
		result.Diagnostics = append(result.Diagnostics, Diagnostic{Code: finding.Code, Domain: finding.Domain, Address: finding.Address, Message: "The compiler reported a diagnostic.", Severity: finding.Severity})
	}
	result.Payload = map[string]any{termPhase: "compiled-runtime-summary", termRootType: termObject, termScenarioName: model.Name, "resource_counts": counts, "diagnostic_count": len(model.Diagnostics)}
	result.ProcessorProfile = new("raes-compiler/default")
	return result
}

func inspection(result Result, document *authoring.Document) (Result, error) {
	declarations, err := document.Declarations()
	if err != nil {
		return Result{}, err
	}
	records := make([]map[string]any, 0, len(declarations))
	for _, item := range declarations {
		records = append(records, map[string]any{"address": item.Address, "kind": item.Kind, "model_path": item.ModelPath, "referenceable": item.Referenceable, "targetable": item.Targetable})
	}
	var fields map[string]any
	if err = json.Unmarshal(document.JSON(), &fields); err != nil {
		return Result{}, err
	}
	result.Payload = map[string]any{termPhase: "inspection", termRootType: termObject, termScenarioName: fields["name"], "declaration_count": len(records), "declarations": records, "semantic_axes": semanticAxes(fields)}
	return result, nil
}

// semanticAxes presents authoring planes without inventing implementation or evidence.
func semanticAxes(fields map[string]any) map[string]any {
	authored := []string{}
	for name := range fields {
		if !slices.Contains(metadataFields, name) {
			authored = append(authored, name)
		}
	}
	slices.Sort(authored)
	delegation := map[string]any{"omission_policy": "legacy-closed-default"}
	if realization, ok := fields["realization"].(map[string]any); ok {
		delegation = realization
		delegation["omission_policy"] = "inherit-selected-scope"
	}
	observation := map[string]any{}
	requirements, _ := fields["evidence_requirements"].(map[string]any)
	for name, raw := range requirements {
		requirement, _ := raw.(map[string]any)
		if demand, ok := requirement["observation_demand"]; ok && demand != nil {
			observation[name] = demand
			continue
		}
		observation[name] = map[string]any{"source": "legacy-evidence-requirement"}
	}
	return map[string]any{"constraints": map[string]any{"authored_sections": authored}, "delegation": delegation, "observation": observation}
}

func (s *Service) transformation(ctx context.Context, result Result, command Command, raw []byte, document *authoring.Document) (Result, error) {
	if command.Operation == "resolve" {
		bindings, err := document.ReferenceBindings()
		if err != nil {
			return Result{}, err
		}
		var fields map[string]any
		if err = json.Unmarshal(document.JSON(), &fields); err != nil {
			return Result{}, err
		}
		result.Payload = map[string]any{termPhase: "resolved-references", termRootType: termObject, termScenarioName: fields["name"], "reference_binding_count": len(bindings), "reference_bindings": bindings}
		return result, nil
	}
	if command.Operation == termTransform && command.Transform != "format" {
		canonical, err := document.CanonicalBytes()
		if err != nil {
			return Result{}, err
		}
		identity, err := document.CanonicalDigest()
		if err != nil {
			return Result{}, err
		}
		result.Payload = map[string]any{termPhase: "transformed", termRootType: termObject, "content": string(canonical), "digest": digestRecord(identity)}
		result.TransformProfile = new("canonical")
		return result, nil
	}
	formatted, err := s.owners.parser.FormatContext(ctx, authoring.Request{Source: raw})
	if err != nil {
		return Result{}, err
	}
	if command.Operation == termTransform {
		result.Payload = map[string]any{termPhase: "transformed", termRootType: termObject, "content": string(formatted.Content)}
		result.TransformProfile = new("format")
		return result, nil
	}
	summary, err := scenarioSummary(document, "normalized-authoring")
	if err != nil {
		return Result{}, err
	}
	identity, err := document.CanonicalDigest()
	if err != nil {
		return Result{}, err
	}
	summary["content"], summary["digest"] = string(formatted.Content), digestRecord(identity)
	result.Payload = summary
	return result, nil
}

func digestRecord(identity string) map[string]any {
	return map[string]any{"algorithm": "sha256", "profile": canonicalProfile, "value": identity}
}
