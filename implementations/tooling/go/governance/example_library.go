package governance

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	exampleEntrySectionsRule = "entry-sections"
	exampleSurfacePrefix     = "surfaces."
)

const (
	exampleLibraryTool = "example-library"
	exampleCatalogPath = "examples/library/catalog.yaml"
	exampleLibraryName = "raes-example-pattern-library"
	exampleRequirement = "AUT-806"
	exampleSDL         = "sdl-yaml/v1"
	exampleExperiment  = "experiment-authoring-input-v1"
	exampleValidated   = "validated"
	exampleGuidance    = "guidance"
	exampleTemplates   = "templates"
	examplePatterns    = "patterns"
	exampleWorked      = "worked_examples"
)

func exampleSurfaces() []string {
	return []string{"scenario", "workflow", "participant_behavior", "task", "run", "study"}
}

func exampleReferenceFields() []string {
	return []string{exampleRequirementRefs, researchSourceRefs}
}

type exampleLibraryCheck struct {
	repo     *repository
	request  ResearchRequest
	observer *researchObserver
	sections map[string]bool
	seenIDs  map[string]bool
}

func checkExampleLibrary(ctx context.Context, repo *repository, request ResearchRequest) (Report, error) {
	catalog, failures, err := loadExampleYAML(repo, exampleCatalogPath)
	if err != nil {
		return Report{}, err
	}
	if catalog == nil {
		return researchVerdict(repo, failures)
	}
	failures = append(failures, checkExampleCatalog(catalog)...)
	surfaces := object(catalog.get(exampleSurfacesField))
	if surfaces == nil {
		return researchVerdict(repo, failures)
	}
	check := exampleLibraryCheck{repo: repo, request: request, seenIDs: map[string]bool{}}
	defer func() {
		if check.observer != nil {
			_ = check.observer.file.Close()
		}
	}()
	for _, name := range exampleSurfaces() {
		surface := object(surfaces.get(name))
		if surface == nil {
			failures = append(failures, exampleCatalogFinding("surface", exampleSurfacePrefix+name+" must be a mapping"))
			continue
		}
		rows, err := check.surface(ctx, name, surface)
		if err != nil {
			return Report{}, err
		}
		failures = append(failures, rows...)
	}
	for _, name := range sortedMappingKeys(surfaces) {
		if !slices.Contains(exampleSurfaces(), name) {
			failures = append(failures, exampleCatalogFinding("surface-extra", "unexpected surface: "+name))
		}
	}
	return researchVerdict(repo, failures)
}

func exampleCatalogFinding(rule, message string) Finding {
	return exampleFinding(rule, message, exampleCatalogPath)
}

func exampleFinding(rule, message, path string) Finding {
	return finding(exampleLibraryTool+"-"+rule, message, path)
}

func loadExampleYAML(repo *repository, path string) (*mapping, []Finding, error) {
	resolved, exists := researchRegularPath(repo, path)
	if !exists {
		return nil, []Finding{exampleFinding(researchMissing, "missing "+path, path)}, nil
	}
	data, err := researchBytes(repo, resolved)
	if err != nil {
		return nil, nil, err
	}
	value, err := yamlValue(data, false)
	if err != nil {
		message := "failed to parse " + path
		if _, syntax := errors.AsType[*yamlSyntaxError](err); syntax && utf8.Valid(data) {
			message += ": " + yamlFailureText(data, err)
		}
		return nil, []Finding{exampleFinding("parse", message, path)}, nil
	}
	if raw := object(value); raw != nil {
		return raw, nil, nil
	}
	return nil, []Finding{exampleFinding("shape", path+" must be a YAML mapping at the top level", path)}, nil
}

func checkExampleCatalog(catalog *mapping) []Finding {
	var failures []Finding
	for _, field := range []string{"library", keyVersion, exampleRequirementRefs, researchSourceRefs, exampleSurfacesField} {
		if !catalog.has(field) {
			failures = append(failures, exampleCatalogFinding("field", "missing required top-level field: "+field))
		}
	}
	if name := catalog.get("library"); catalog.has("library") && name != exampleLibraryName {
		failures = append(failures, exampleCatalogFinding("name", "library must be "+pythonRepr(exampleLibraryName)+researchActualValueSeparator+pythonRepr(name)))
	}
	if catalog.has(keyVersion) && !examplePositiveVersion(catalog.get(keyVersion)) {
		failures = append(failures, exampleCatalogFinding(keyVersion, "version must be a positive integer"))
	}
	for _, field := range exampleReferenceFields() {
		if _, ok := stringList(catalog.get(field), true); catalog.has(field) && !ok {
			failures = append(failures, exampleCatalogFinding("field-type", field+" must be a list of non-empty strings"))
		}
	}
	if refs, ok := stringList(catalog.get(exampleRequirementRefs), true); ok && !slices.Contains(refs, exampleRequirement) {
		failures = append(failures, exampleCatalogFinding("requirement-ref", "requirement_refs must include "+exampleRequirement))
	}
	if catalog.has(exampleSurfacesField) && object(catalog.get(exampleSurfacesField)) == nil {
		failures = append(failures, exampleCatalogFinding("field-type", "surfaces must be a mapping"))
	}
	return failures
}

func examplePositiveVersion(value any) bool {
	number, valid := pythonInteger(value, true)
	return valid && number.Sign() > 0
}

func exampleSubstantive(value any) bool {
	text, valid := value.(string)
	return valid && utf8.RuneCountInString(strings.TrimFunc(text, pythonWhitespace)) >= 20
}

func (check *exampleLibraryCheck) surface(ctx context.Context, name string, surface *mapping) ([]Finding, error) {
	var failures []Finding
	for _, field := range []string{exampleSummaryField, exampleWorked, exampleTemplates, examplePatterns} {
		if !surface.has(field) {
			failures = append(failures, exampleCatalogFinding("surface-field", exampleSurfacePrefix+name+" missing "+field))
		}
	}
	if !exampleSubstantive(surface.get(exampleSummaryField)) {
		failures = append(failures, exampleCatalogFinding("surface-summary", exampleSurfacePrefix+name+".summary must be substantive"))
	}
	for _, field := range []string{exampleWorked, exampleTemplates, examplePatterns} {
		prefix := exampleSurfacePrefix + name + "." + field
		entries, _ := surface.get(field).([]any)
		if len(entries) == 0 {
			failures = append(failures, exampleCatalogFinding("surface-entry", prefix+" must be a non-empty list"))
			continue
		}
		for index, raw := range entries {
			owner := fmt.Sprintf("%s[%d]", prefix, index)
			entry := object(raw)
			if entry == nil {
				failures = append(failures, exampleCatalogFinding("entry-shape", owner+" must be a mapping; got "+pythonType(raw)))
				continue
			}
			rows, err := check.entry(ctx, name, field, owner, entry)
			if err != nil {
				return nil, err
			}
			failures = append(failures, rows...)
		}
	}
	return failures, nil
}

func (check *exampleLibraryCheck) entry(ctx context.Context, surface, field, owner string, entry *mapping) ([]Finding, error) {
	var failures []Finding
	for _, required := range []string{"id", researchPathField} {
		if !entry.has(required) {
			failures = append(failures, exampleCatalogFinding("entry-field", owner+" missing "+required))
		}
	}
	id, _ := entry.get("id").(string)
	switch {
	case id == "":
		failures = append(failures, exampleCatalogFinding("entry-id", owner+".id must be a non-empty string"))
	case check.seenIDs[id]:
		failures = append(failures, exampleCatalogFinding("entry-duplicate", "duplicate library id: "+id))
	default:
		check.seenIDs[id] = true
	}
	if sections, _ := stringList(entry.get("sdl_sections"), true); len(sections) > 0 && exampleBodyContract(entry) == exampleSDL {
		if err := check.loadSections(ctx); err != nil {
			return nil, err
		}
	}
	failures = append(failures, check.metadata(surface, field, owner, entry)...)
	rows, err := check.entryFile(ctx, surface, field, owner, entry)
	if err != nil {
		return nil, err
	}
	failures = append(failures, rows...)
	if _, ok := stringList(entry.get(researchSourceRefs), true); field == exampleWorked && entry.has(researchSourceRefs) && !ok {
		failures = append(failures, exampleCatalogFinding("entry-field-type", owner+".source_refs must be a list"))
	}
	return failures, nil
}

func (check *exampleLibraryCheck) metadata(surface, field, owner string, entry *mapping) []Finding {
	var failures []Finding
	status := entry.get("validation_status")
	statuses := []string{exampleValidated, exampleGuidance}
	switch field {
	case exampleTemplates:
		statuses = []string{exampleValidated}
	case examplePatterns:
		statuses = []string{exampleGuidance}
	}
	text, _ := status.(string)
	if !slices.Contains(statuses, text) {
		message := owner + ".validation_status must be one of " + pythonRepr(statuses) + researchActualValueSeparator + pythonRepr(status)
		failures = append(failures, exampleCatalogFinding("entry-status", message))
	}
	if limits, _ := stringList(entry.get("limits"), true); len(limits) == 0 {
		failures = append(failures, exampleCatalogFinding("entry-limits", owner+".limits must be a non-empty list of strings"))
	}
	contracts := []string{exampleSDL}
	if field == exampleTemplates && (surface == "run" || surface == "study") {
		contracts = append(contracts, exampleExperiment)
	}
	raw := exampleBodyContract(entry)
	contract, _ := raw.(string)
	if !slices.Contains(contracts, contract) {
		message := owner + ".contract must be one of " + pythonRepr(contracts) + researchActualValueSeparator + pythonRepr(raw)
		return append(failures, exampleCatalogFinding("entry-contract", message))
	}
	user := "sdl-author"
	if contract == exampleExperiment {
		user = "experiment-author"
	}
	if actual := entry.get("intended_user"); actual != user {
		message := fmt.Sprintf("%s.intended_user must be %s for %s; got %s", owner, pythonRepr(user), contract, pythonRepr(actual))
		failures = append(failures, exampleCatalogFinding("entry-user", message))
	}
	return append(failures, check.metadataSections(owner, contract, entry)...)
}

func exampleBodyContract(entry *mapping) any {
	if entry.has("contract") {
		return entry.get("contract")
	}
	return exampleSDL
}

func (check *exampleLibraryCheck) isSection(name string) bool {
	return check.sections[name]
}

func (check *exampleLibraryCheck) metadataSections(owner, contract string, entry *mapping) []Finding {
	if contract != exampleSDL {
		if entry.has("sdl_sections") {
			return []Finding{exampleCatalogFinding(exampleEntrySectionsRule, owner+".sdl_sections must be absent for "+contract)}
		}
		return nil
	}
	sections, _ := stringList(entry.get("sdl_sections"), true)
	slices.Sort(sections)
	if len(sections) == 0 || len(slices.Compact(slices.Clone(sections))) != len(sections) {
		return []Finding{exampleCatalogFinding(exampleEntrySectionsRule, owner+".sdl_sections must be a non-empty list of distinct names")}
	}
	var unknown []string
	for _, section := range sections {
		if !check.isSection(section) {
			unknown = append(unknown, section)
		}
	}
	if len(unknown) > 0 {
		message := owner + ".sdl_sections names values that are not SDL sections: " + pythonRepr(unknown)
		return []Finding{exampleCatalogFinding(exampleEntrySectionsRule, message)}
	}
	return nil
}
