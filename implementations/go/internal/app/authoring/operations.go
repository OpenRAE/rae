package authoring

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/internal/app/pipeline"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

// The sections that the operation tools count, in report order.
var operationSections = []string{termNodes, termInfrastructure, termFeatures, termConditions, termEntities, termInjects, termEvents, termScripts, termStories, termContent, termAccounts, termRelationships, termAgents, termActionContracts, termObservationBoundaries, termOutcomeInterpretationRules, termObjectives, termWorkflows} //nolint:gochecknoglobals // A fixed table.

// Parse summarizes structural or semantic admission.
func (s *Service) Parse(ctx context.Context, content string, semantic, acceptMigration bool) (string, error) {
	if refusal, err := sizeRefusal(content); refusal != "" || err != nil {
		return refusal, err
	}
	through := pipeline.Parse
	if semantic {
		through = pipeline.SemanticValidation
	}
	admitted, err := pipeline.Run(ctx, pipeline.Request{Source: []byte(content), MigrationPolicy: policy(acceptMigration), Through: through})
	if err != nil {
		return failureText(err)
	}
	fields, err := documentFields(admitted.Document.JSON())
	if err != nil {
		return "", err
	}
	performed := "skipped"
	if semantic {
		performed = "performed"
	}
	advisories := make([]string, 0, len(admitted.Advisories))
	for _, advisory := range admitted.Advisories {
		advisories = append(advisories, advisory.Message)
	}
	description, _ := fields["description"].(string)
	version, present := fields["version"]
	if !present {
		version = "*"
	}
	return jsonText(map[string]any{termStatus: "parsed", "semantic_validation": performed, termScenario: map[string]any{
		termName: fields[termName], "description_present": description != "", "version": version,
		termPopulatedSections: sectionCounts(fields, operationSections), "advisories": advisories,
		"source_diagnostics": sourceRecords(admitted.SourceDiagnostics),
	}})
}

// Compile summarizes the compiled runtime model.
func (s *Service) Compile(ctx context.Context, content, parameters string, acceptMigration bool) (string, error) {
	compiled, refusal, err := s.compile(ctx, content, parameters, acceptMigration, pipeline.Compilation)
	if refusal != "" || err != nil {
		return refusal, err
	}
	model := compiled.Compilation.Model().View()
	status := "compiled"
	if hasErrors(model.Diagnostics) {
		status = "compiled_with_errors"
	}
	instantiation, err := instantiationSummary(compiled.Instance)
	if err != nil {
		return "", err
	}
	return jsonText(map[string]any{termStatus: status, termStages: stages(compiled.Completed), termScenario: map[string]any{termName: model.Name, termInstantiation: instantiation},
		"runtime_model": runtimeSummary(model), termDiagnostics: modelDiagnostics(model.Diagnostics, "compilation"), "source_diagnostics": sourceRecords(compiled.SourceDiagnostics)})
}

// Plan summarizes a dry-run plan against the reference target.
func (s *Service) Plan(ctx context.Context, content, parameters string) (string, error) {
	planned, refusal, err := s.compile(ctx, content, parameters, false, pipeline.Planning)
	if refusal != "" || err != nil {
		return refusal, err
	}
	status := "planned"
	if !planned.Plan.Plan.Valid() {
		status = "planned_with_errors"
	}
	summary, err := planSummary(planned)
	if err != nil {
		return "", err
	}
	instantiation, err := instantiationSummary(planned.Instance)
	if err != nil {
		return "", err
	}
	backend, err := s.backendDocument()
	if err != nil {
		return "", err
	}
	identity, _ := backend["identity"].(map[string]any)
	versions := textList(backend["supported_contract_versions"])
	slices.Sort(versions)
	return jsonText(map[string]any{termStatus: status, termStages: append(stages(planned.Completed[:len(planned.Completed)-1]), stageOK("planning", "ok")), termScenario: map[string]any{termName: planned.Compilation.Model().View().Name, termInstantiation: instantiation},
		"manifest": map[string]any{"backend": identity[termName], "version": identity["version"], "supported_contract_versions": versions},
		"plan":     summary, termDiagnostics: modelDiagnostics(planned.Plan.Diagnostics, "planning"),
		"claim_boundary": "This is a reference-manifest dry run. It supports capability and planning claims, not claims that a live range actually ran."})
}

// compile runs the shared flow for the operation tools and maps refusals to
// their JSON result.
func (s *Service) compile(ctx context.Context, content, parameters string, acceptMigration bool, through pipeline.Phase) (pipeline.Result, string, error) {
	if refusal, err := sizeRefusal(content, parameters); refusal != "" || err != nil {
		return pipeline.Result{}, refusal, err
	}
	bound, refusal, err := parseParameters(parameters, "parameter_parsing", "parameters_json must be a JSON object.")
	if refusal != nil || err != nil {
		text, renderErr := jsonText(refusal)
		return pipeline.Result{}, text, renderErr
	}
	result, err := pipeline.Run(ctx, pipeline.Request{Source: []byte(content), MigrationPolicy: policy(acceptMigration), Through: through, Parameters: bound, Manifest: s.manifest})
	if err != nil {
		text, failureErr := failureText(err)
		return result, text, failureErr
	}
	return result, "", nil
}

// parseParameters decodes a JSON object with the strict ingress owner.
// Every refusal is an invalid result at the named stage.
func parseParameters(text, stage, rootMessage string) (map[string]any, map[string]any, error) {
	value, err := ingress.Parse([]byte(text), ingress.Limits{MaxBytes: maxInputBytes + 1, MaxDepth: parameterDepth}, ingress.Object)
	if err != nil {
		var refused *ingress.Error
		if !asIngress(err, &refused) {
			return nil, nil, err
		}
		message := "Invalid JSON in parameters_json: syntax error: the document is not valid JSON."
		switch refused.Code {
		case ingress.InvalidRoot:
			message = rootMessage
		case ingress.TooDeep, ingress.IntegerTooLong:
			message = "Invalid JSON in parameters_json: the document exceeds the decoder limits."
		}
		return nil, invalidStage(stage, textDiagnostics(stage, message)), nil
	}
	bound, _ := value.(map[string]any)
	return bound, nil, nil
}

// parameterDepth matches the reference decoder's recursion limit.
const parameterDepth = 1000

// backendDocument returns the reference target as a generic JSON document.
func (s *Service) backendDocument() (map[string]any, error) {
	raw, err := json.Marshal(s.manifest)
	if err != nil {
		return nil, err
	}
	var document map[string]any
	return document, json.Unmarshal(raw, &document)
}

func textList(value any) []string {
	items, _ := value.([]any)
	result := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			result = append(result, text)
		}
	}
	return result
}

func policy(accept bool) sdl.MigrationPolicy {
	if accept {
		return sdl.AcceptMigration
	}
	return sdl.RejectMigration
}

// failureText maps a classified refusal to the operation result. Compiler and
// planner refusals name only their stage, because their text can quote input.
func failureText(err error) (string, error) {
	failure := pipeline.Classify(pipeline.Parse, err)
	if failure.Class != pipeline.Invalid {
		return "", err
	}
	stage := failure.Phase.String()
	switch failure.Phase {
	case pipeline.Parse:
		if len(failure.Source) > 0 {
			return jsonText(invalidStage(stage, sourceRecords(failure.Source)))
		}
		return jsonText(invalidStage(stage, textDiagnostics(stage, "The scenario was rejected at the parse stage.")))
	case pipeline.SemanticValidation, pipeline.Instantiation:
		messages := make([]string, 0, len(failure.Diagnostics))
		for _, finding := range failure.Diagnostics {
			messages = append(messages, finding.Message)
		}
		if len(messages) == 0 {
			messages = []string{"The scenario was rejected at the " + stage + " stage."}
		}
		return jsonText(invalidStage(stage, textDiagnostics(stage, messages...)))
	case pipeline.Compilation, pipeline.Planning:
	}
	return jsonText(invalidStage(stage, textDiagnostics(stage, "The scenario was rejected at the "+stage+" stage.")))
}

// sourceRecords renders parse findings as the reference tool does. A related
// range of a key conflict carries the reference note that names the first
// authored spelling; the note holds only that authored key.
func sourceRecords(items []source.Diagnostic) []any {
	result := make([]any, 0, len(items))
	for _, item := range items {
		record := item.Machine()
		if item.Related != nil && len(item.AuthoredKeys) > 0 {
			record["related"] = []map[string]any{{"range": *item.Related, termMessage: "First authored key '" + item.AuthoredKeys[0] + "'."}}
		}
		result = append(result, record)
	}
	return result
}

func documentFields(raw []byte) (map[string]any, error) {
	var fields map[string]any
	return fields, json.Unmarshal(raw, &fields)
}

// sectionCounts reports each populated section, in table order.
func sectionCounts(fields map[string]any, sections []string) orderedCounts {
	counts := orderedCounts{}
	for _, section := range sections {
		if count := members(fields[section]); count > 0 {
			counts = append(counts, namedCount{section, count})
		}
	}
	return counts
}

type namedCount struct {
	name  string
	count int
}

// orderedCounts encodes as a JSON object; renderers sort its keys.
type orderedCounts []namedCount

// MarshalJSON writes the counts as one object.
func (c orderedCounts) MarshalJSON() ([]byte, error) {
	object := make(map[string]int, len(c))
	for _, item := range c {
		object[item.name] = item.count
	}
	return json.Marshal(object)
}

func members(value any) int {
	switch typed := value.(type) {
	case map[string]any:
		return len(typed)
	case []any:
		return len(typed)
	default:
		return 0
	}
}

func stages(completed []pipeline.Phase) []any {
	result := make([]any, 0, len(completed))
	for _, phase := range completed {
		result = append(result, stageOK(phase.String(), "ok"))
	}
	return result
}

func stageOK(stage, detail string) map[string]string {
	return map[string]string{termStage: stage, termStatus: "ok", "detail": detail}
}

func hasErrors(findings []diagnostic.Diagnostic) bool {
	for _, finding := range findings {
		if finding.Severity != termWarning && finding.Severity != termInfo {
			return true
		}
	}
	return false
}

func modelDiagnostics(findings []diagnostic.Diagnostic, stage string) []any {
	result := make([]any, 0, len(findings))
	for _, finding := range findings {
		result = append(result, map[string]string{termStage: stage, termSeverity: finding.Severity, termCode: finding.Code, "domain": finding.Domain, "address": finding.Address, termMessage: finding.Message})
	}
	return result
}

// instantiationSummary summarizes an instance. A request without an instance
// has an empty summary.
func instantiationSummary(instance sdl.InstantiatedScenario) (map[string]any, error) {
	if instance == nil {
		return map[string]any{}, nil
	}
	var provenance struct {
		Provenance struct {
			Bindings        []any `json:"bindings"`
			SelectedProfile any   `json:"selected_profile"`
			Imports         []struct {
				Bindings []any `json:"bindings"`
			} `json:"imports"`
		} `json:"instantiation_provenance"`
	}
	raw, err := json.Marshal(instance.Document())
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(raw, &provenance); err != nil {
		return nil, err
	}
	count := len(provenance.Provenance.Bindings)
	for _, imported := range provenance.Provenance.Imports {
		count += len(imported.Bindings)
	}
	return map[string]any{"binding_count": count, "import_count": len(provenance.Provenance.Imports), "profile": provenance.Provenance.SelectedProfile}, nil
}

func runtimeSummary(model processor.CompiledScenario) map[string]any {
	resources, participants, definitions := map[string]int{}, map[string]int{}, map[string]int{}
	for _, resource := range model.Resources {
		resources[resource.Kind]++
	}
	for _, resource := range model.ParticipantResources {
		participants[resource.Kind]++
	}
	for _, definition := range model.Definitions {
		definitions[definition.Kind]++
	}
	return map[string]any{
		"templates": map[string]int{termFeatures: definitions["feature"], termConditions: definitions["condition"], termInjects: definitions["inject"]},
		"metadata":  map[string]int{termEntities: definitions["entity"], termAgents: definitions["agent"], termRelationships: definitions["relationship"], "capability_constraints": len(model.CapabilityConstraints)},
		"domains": map[string]any{
			termProvisioning:  map[string]int{"networks": resources["network"], termNodes: resources["node"], "feature_bindings": resources["feature-binding"], "content_placements": resources["content-placement"], "account_placements": resources["account-placement"]},
			termOrchestration: map[string]int{termInjects: resources["inject"], "inject_bindings": resources["inject-binding"], termEvents: resources["event"], termScripts: resources["script"], termStories: resources["story"], termWorkflows: resources["workflow"]},
			termEvaluation:    map[string]int{"condition_bindings": resources["condition-binding"], termObjectives: resources["objective"]},
			"participant":     map[string]int{termActionContracts: participants["action-contract"], termObservationBoundaries: participants["observation-boundary"], termOutcomeInterpretationRules: participants["outcome-interpretation-rule"], "participant_behaviors": participants["participant-behavior"]},
		},
		"diagnostic_count": len(model.Diagnostics),
	}
}

func planSummary(planned pipeline.Result) (map[string]any, error) {
	plan := planned.Plan.Plan
	domains := map[string]any{termProvisioning: plan.Provisioning(), termOrchestration: plan.Orchestration(), termEvaluation: plan.Evaluation()}
	operations, startup := map[string]any{}, map[string]any{}
	for name, domain := range domains {
		var projected struct {
			Operations []struct {
				Action string `json:"action"`
			} `json:"operations"`
			StartupOrder []string `json:"startup_order"`
		}
		raw, err := json.Marshal(domain)
		if err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &projected); err != nil {
			return nil, err
		}
		counts := map[string]int{}
		for _, operation := range projected.Operations {
			counts[operation.Action]++
		}
		operations[name] = counts
		if name != termProvisioning {
			startup[name] = append([]string{}, projected.StartupOrder...)
		}
	}
	resources := map[string]int{termProvisioning: planned.Plan.Resources[termProvisioning], termOrchestration: planned.Plan.Resources[termOrchestration], termEvaluation: planned.Plan.Resources[termEvaluation]}
	return map[string]any{"is_valid": plan.Valid(), "resources": resources, "operations": operations, "startup_order": startup, "diagnostic_count": len(planned.Plan.Diagnostics)}, nil
}
