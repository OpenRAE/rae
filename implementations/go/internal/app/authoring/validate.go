package authoring

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/internal/app/pipeline"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

// The sections that the authoring and inspection tools count, in report order.
var authoringSections = []string{termNodes, termInfrastructure, termFeatures, termConditions, termEntities, termInjects, termEvents, termScripts, termStories, termContent, termAccounts, termRelationships, termAgents, termObjectives, termWorkflows, "variables"} //nolint:gochecknoglobals // A fixed table.

// Validate reports admission success or every finding.
func (s *Service) Validate(ctx context.Context, content string, structuralOnly, acceptMigration bool) (string, error) {
	if utf8Size(content) > maxInputBytes {
		return tooLarge, nil
	}
	through := pipeline.SemanticValidation
	if structuralOnly {
		through = pipeline.Parse
	}
	admitted, err := pipeline.Run(ctx, pipeline.Request{Source: []byte(content), MigrationPolicy: policy(acceptMigration), Through: through})
	if err != nil {
		return validationRefusal(err)
	}
	fields, err := documentFields(admitted.Document.JSON())
	if err != nil {
		return "", err
	}
	parts := []string{"VALID — scenario '" + scenarioName(fields) + "' parsed successfully."}
	parts = append(parts, populatedLines(fields)...)
	parts = append(parts, advisoryLines(admitted)...)
	if structuralOnly {
		parts = append(parts, "\nNote: semantic validation was skipped. Run without `structural_only` for full cross-reference checking.")
	}
	return strings.Join(parts, "\n"), nil
}

// validationRefusal renders an invalid source as the reference tool does.
func validationRefusal(err error) (string, error) {
	failure := pipeline.Classify(pipeline.Parse, err)
	if failure.Class != pipeline.Invalid {
		return "", err
	}
	if failure.Phase == pipeline.Parse {
		return "PARSE ERROR — the YAML could not be loaded or the structure does not match the SDL schema.\n\nDetails:\n" + parseDetails(failure.Source), nil
	}
	count := len(failure.Diagnostics)
	return fmt.Sprintf("VALIDATION ERRORS — %d semantic issue%s found.\n\n", count, plural(count)) + bullets(failure.Diagnostics), nil
}

// populatedLines lists the populated sections and their sizes.
func populatedLines(fields map[string]any) []string {
	counts := sectionCounts(fields, authoringSections)
	if len(counts) == 0 {
		return nil
	}
	lines := []string{"\nSections populated:"}
	for _, item := range counts {
		lines = append(lines, fmt.Sprintf("  %s: %d element%s", item.name, item.count, plural(item.count)))
	}
	return lines
}

// advisoryLines lists the semantic and source migration advisories.
func advisoryLines(admitted pipeline.Result) []string {
	var lines []string
	if len(admitted.Advisories) > 0 {
		lines = append(lines, fmt.Sprintf("\nAdvisories (%d):", len(admitted.Advisories)))
		for _, advisory := range admitted.Advisories {
			lines = append(lines, "  - "+advisory.Message)
		}
	}
	if len(admitted.SourceDiagnostics) > 0 {
		lines = append(lines, fmt.Sprintf("\nSource migration advisories (%d):", len(admitted.SourceDiagnostics)))
		for _, item := range admitted.SourceDiagnostics {
			lines = append(lines, fmt.Sprintf("  - [%s] line %d, column %d", item.Code, item.Range.Start.Line, item.Range.Start.Column))
		}
	}
	return lines
}

func plural(count int) string {
	if count == 1 {
		return ""
	}
	return "s"
}

func bullets(findings []diagnostic.Diagnostic) string {
	lines := make([]string, 0, len(findings))
	for _, finding := range findings {
		lines = append(lines, "  - "+finding.Message)
	}
	return strings.Join(lines, "\n")
}

// parseDetails names each structured parse finding by code and location.
func parseDetails(findings []source.Diagnostic) string {
	if len(findings) == 0 {
		return "The SDL source was rejected."
	}
	lines := make([]string, 0, len(findings))
	for _, item := range findings {
		location := item.Pointer
		if location == "" {
			location = "/"
		}
		lines = append(lines, "["+item.Code+"] "+location)
	}
	return strings.Join(lines, "; ")
}

// ValidateSection validates one section within a minimal scenario. Semantic
// validation runs only when context is supplied.
func (s *Service) ValidateSection(ctx context.Context, section, sectionYAML, contextYAML string) (string, error) {
	if utf8Size(sectionYAML, contextYAML) > maxInputBytes {
		return tooLarge, nil
	}
	normalized := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(section)), "-", "_")
	if !slices.Contains(authoringSections, normalized) {
		valid := slices.Clone(authoringSections)
		slices.Sort(valid)
		return "Unknown section '" + normalized + "'. Valid sections: " + strings.Join(valid, ", "), nil
	}
	literal := source.DefaultOptions()
	literal.KeyScope, literal.BasePointer = "data", "/"+normalized
	sectionData, err := source.Decode([]byte(sectionYAML), literal)
	if err != nil {
		return fragmentRefusal(err, "section content")
	}
	wrapper := map[string]any{}
	if contextYAML != "" {
		contextData, contextErr := source.Decode([]byte(contextYAML), source.DefaultOptions())
		if contextErr != nil {
			return fragmentRefusal(contextErr, "context_yaml")
		}
		if fields, ok := contextData.Value().(map[string]any); ok {
			maps.Copy(wrapper, fields)
		}
	}
	// The synthetic name is set last, so context cannot replace it.
	wrapper[termName] = "mcp-validation-fragment"
	wrapper[normalized] = sectionData.Value()
	combined, err := json.Marshal(wrapper)
	if err != nil {
		return "", err
	}
	through, mode := pipeline.Parse, "structural"
	if contextYAML != "" {
		through, mode = pipeline.SemanticValidation, "structural + semantic"
	}
	if _, err = pipeline.Run(ctx, pipeline.Request{Source: combined, MigrationPolicy: policy(false), Through: through}); err != nil {
		failure := pipeline.Classify(pipeline.Parse, err)
		if failure.Class != pipeline.Invalid {
			return "", err
		}
		if failure.Phase == pipeline.Parse {
			return "PARSE ERROR in '" + normalized + "' section:\n" + parseDetails(failure.Source), nil
		}
		return fmt.Sprintf("VALIDATION ERRORS in '%s' section (%d):\n", normalized, len(failure.Diagnostics)) + bullets(failure.Diagnostics), nil
	}
	return "VALID — '" + normalized + "' section passes " + mode + " validation.", nil
}

func fragmentRefusal(err error, where string) (string, error) {
	findings := source.Diagnostics(err)
	if len(findings) == 0 {
		return "", err
	}
	label := "YAML ERROR"
	if slices.ContainsFunc(findings, func(item source.Diagnostic) bool { return item.Code != "sdl.parse" }) {
		label = "PARSE ERROR"
	}
	return label + " in " + where + ":\n" + parseDetails(findings), nil
}

// Instantiate binds parameters and summarizes the concrete scenario.
func (s *Service) Instantiate(ctx context.Context, content, parameters string) (string, error) {
	if utf8Size(content, parameters) > maxInputBytes {
		return tooLarge, nil
	}
	bound, refusal, err := parseParameters(parameters, "parameter_parsing", "parameters_json must be a JSON object (dictionary).")
	if err != nil {
		return "", err
	}
	if refusal != nil {
		return refusalMessage(refusal), nil
	}
	instantiated, err := pipeline.Run(ctx, pipeline.Request{Source: []byte(content), MigrationPolicy: policy(false), Through: pipeline.Instantiation, Parameters: bound})
	if err != nil {
		failure := pipeline.Classify(pipeline.Parse, err)
		if failure.Class != pipeline.Invalid {
			return "", err
		}
		switch failure.Phase {
		case pipeline.Parse:
			return "PARSE ERROR:\n" + parseDetails(failure.Source), nil
		case pipeline.SemanticValidation:
			return "VALIDATION ERRORS:\n" + bullets(failure.Diagnostics), nil
		case pipeline.Instantiation, pipeline.Compilation, pipeline.Planning:
		}
		return fmt.Sprintf("INSTANTIATION ERRORS (%d):\n", len(failure.Diagnostics)) + bullets(failure.Diagnostics), nil
	}
	summary, err := instantiationSummary(instantiated.Instance)
	if err != nil {
		return "", err
	}
	fields, err := genericDocument(instantiated.Instance.Document())
	if err != nil {
		return "", err
	}
	parts := []string{"INSTANTIATED - scenario '" + scenarioName(fields) + "' fully resolved.", "Bindings resolved: " + strconv.Itoa(bindingCount(summary))}
	if counts := sectionCounts(fields, authoringSections); len(counts) > 0 {
		parts = append(parts, "\nSections:")
		for _, item := range counts {
			parts = append(parts, fmt.Sprintf("  %s: %d", item.name, item.count))
		}
	}
	return strings.Join(parts, "\n"), nil
}

// refusalMessage returns the first free-text message of a stage refusal.
func refusalMessage(refusal map[string]any) string {
	findings, _ := refusal[termDiagnostics].([]any)
	if len(findings) == 0 {
		return ""
	}
	finding, _ := findings[0].(stageDiagnostic)
	return finding.Message
}

// bindingCount returns the binding count of an instantiation summary.
func bindingCount(summary map[string]any) int {
	count, _ := summary["binding_count"].(int)
	return count
}

// scenarioName returns the name of an admitted scenario, which is always text.
func scenarioName(fields map[string]any) string {
	name, _ := fields[termName].(string)
	return name
}
