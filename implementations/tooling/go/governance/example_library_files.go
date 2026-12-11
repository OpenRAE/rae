package governance

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	exampleSDLObserve        = "admit-sdl-example"
	exampleExperimentObserve = "admit-experiment-example"
	examplePathMissing       = "path-missing"
)

type exampleSourceInput struct {
	Entry   string            `json:"entry"`
	Sources map[string][]byte `json:"sources"`
	Kind    string            `json:"kind,omitempty"`
}

func (check *exampleLibraryCheck) observe(ctx context.Context, operation string, input any) (*mapping, *observationRefusal, error) {
	if check.observer == nil {
		observer, err := openResearchObserver(check.request.ObserverPath, check.request.ObserverSHA256)
		if err != nil {
			return nil, nil, err
		}
		check.observer = observer
	}
	return check.observer.request(ctx, operation, input)
}

func (check *exampleLibraryCheck) loadSections(ctx context.Context) error {
	if check.sections != nil {
		return nil
	}
	result, refusal, err := check.observe(ctx, "catalog-facts", struct{}{})
	if err != nil {
		return err
	}
	if refusal != nil {
		return errors.New("SDL catalog observation was refused")
	}
	rows, ok := scientificRows(result.get("fields"))
	if !ok || len(rows) == 0 {
		return errors.New("invalid SDL field catalog observation")
	}
	check.sections = map[string]bool{}
	for _, row := range rows {
		if scientificString(row, researchKindField) == catalogSectionKind {
			check.sections[scientificString(row, "name")] = true
		}
	}
	return nil
}

func (check *exampleLibraryCheck) entryFile(ctx context.Context, surface, field, owner string, entry *mapping) ([]Finding, error) {
	name, valid := entry.get(researchPathField).(string)
	switch {
	case !valid || name == "":
		return []Finding{exampleCatalogFinding(researchPathField, owner+" path must be a non-empty string")}, nil
	case path.IsAbs(name) || slices.Contains(strings.Split(name, "/"), ".."):
		return []Finding{exampleFinding(researchPathField, owner+" path must be repo-relative: "+name, name)}, nil
	}
	_, exists := researchRegularPath(check.repo, name)
	if !exists {
		return []Finding{exampleFinding(examplePathMissing, "referenced path does not exist: "+name, name)}, nil
	}
	switch field {
	case exampleTemplates:
		return check.template(ctx, name, surface, entry)
	case examplePatterns:
		return check.pattern(name, surface, entry.get("id"))
	}
	if entry.get("validation_status") != exampleValidated {
		return nil, nil
	}
	nameToRead := path.Clean(name)
	data, err := researchBytes(check.repo, nameToRead)
	if err != nil {
		return nil, err
	}
	return check.scenario(ctx, exampleScenarioInput{name: name, entryPath: nameToRead, kind: "worked-example", subject: "worked example", entry: entry, data: data, localFiles: true})
}

func exampleArtifactCommon(raw *mapping, name, kind, surface string, catalogID any) []Finding {
	var failures []Finding
	if id := raw.get("id"); !relatedWorkEqual(id, catalogID) {
		message := kind + " id must match catalog id " + pythonRepr(catalogID) + researchActualValueSeparator + pythonRepr(id)
		failures = append(failures, exampleFinding(kind+"-id", message, name))
	}
	if actual := raw.get("surface"); actual != surface {
		message := kind + " surface must match catalog surface " + pythonRepr(surface) + researchActualValueSeparator + pythonRepr(actual)
		failures = append(failures, exampleFinding(kind+"-surface", message, name))
	}
	if raw.has(keyVersion) && !examplePositiveVersion(raw.get(keyVersion)) {
		failures = append(failures, exampleFinding(kind+"-version", "version must be a positive integer", name))
	}
	for _, field := range exampleReferenceFields() {
		if _, ok := stringList(raw.get(field), true); raw.has(field) && !ok {
			failures = append(failures, exampleFinding(kind+"-field-type", field+" must be a string list", name))
		}
	}
	if refs, valid := stringList(raw.get(exampleRequirementRefs), true); valid && !slices.Contains(refs, exampleRequirement) {
		failures = append(failures, exampleFinding(kind+"-requirement-ref", "requirement_refs must include "+exampleRequirement, name))
	}
	if !exampleSubstantive(raw.get(exampleSummaryField)) {
		failures = append(failures, exampleFinding(kind+"-summary", "summary must be substantive", name))
	}
	return failures
}

func exampleArtifactFields(raw *mapping, name, kind string, fields []string) []Finding {
	var findings []Finding
	requiredValue := "raes-library-" + kind
	if raw.has(kind) && raw.get(kind) != requiredValue {
		findings = append(findings, exampleFinding(kind+"-kind", kind+" must be "+pythonRepr(requiredValue), name))
	}
	for _, key := range fields {
		if !raw.has(key) {
			findings = append(findings, exampleFinding(kind+"-field", "missing required "+kind+" field: "+key, name))
		}
	}
	return findings
}

func (check *exampleLibraryCheck) pattern(name, surface string, catalogID any) ([]Finding, error) {
	raw, failures, err := loadExampleYAML(check.repo, name)
	if err != nil || raw == nil {
		return failures, err
	}
	failures = append(failures, exampleArtifactCommon(raw, name, "pattern", surface, catalogID)...)
	fields := []string{"pattern", keyVersion, "id", "surface", exampleRequirementRefs, researchSourceRefs, exampleSummaryField, "intent", "authoring_steps", exampleValidationField}
	failures = append(failures, exampleArtifactFields(raw, name, "pattern", fields)...)
	for _, field := range []string{"use_when", "authoring_steps", exampleValidationField} {
		if _, valid := raw.get(field).([]any); raw.has(field) && !valid {
			failures = append(failures, exampleFinding("pattern-field-type", field+" must be a list", name))
		}
	}
	return failures, nil
}

func (check *exampleLibraryCheck) template(ctx context.Context, name, surface string, entry *mapping) ([]Finding, error) {
	contract := exampleBodyContract(entry)
	data, err := researchBytes(check.repo, name)
	if err != nil {
		return nil, err
	}
	raw, bodySource, failure, err := check.readTemplate(ctx, name, contract == exampleExperiment, data)
	if err != nil {
		return nil, err
	}
	if failure.RuleID != "" {
		return []Finding{failure}, nil
	}
	failures := exampleArtifactCommon(raw, name, exampleTemplateKind, surface, entry.get("id"))
	fields := []string{exampleTemplateKind, keyVersion, "id", "surface", exampleRequirementRefs, researchSourceRefs, exampleSummaryField, exampleValidationField, "body"}
	failures = append(failures, exampleArtifactFields(raw, name, exampleTemplateKind, fields)...)
	if raw.has(exampleValidationField) && !exampleValidationList(raw.get(exampleValidationField)) {
		failures = append(failures, exampleFinding("template-validation", "validation must be a non-empty list of mappings with non-empty command and expected strings", name))
	}
	body := object(raw.get("body"))
	if body == nil {
		return append(failures, exampleFinding("template-body", "template body must be a mapping", name)), nil
	}
	switch contract {
	case exampleExperiment:
		failure, err := check.experiment(ctx, name, bodySource)
		if err != nil {
			return nil, err
		}
		if failure.RuleID != "" {
			failures = append(failures, failure)
		}
	case exampleSDL:
		data, err := encodeBehavioralJSON(nil, body, 0)
		if err != nil {
			return nil, err
		}
		data = escapeExampleSDLScalars(data)
		rows, err := check.scenario(ctx, exampleScenarioInput{name: name, entryPath: path.Base(name), kind: exampleTemplateKind, subject: "template body", entry: entry, data: data})
		if err != nil {
			return nil, err
		}
		failures = append(failures, rows...)
	}
	return failures, nil
}

func (check *exampleLibraryCheck) readTemplate(ctx context.Context, name string, experiment bool, data []byte) (*mapping, []byte, Finding, error) {
	var raw *mapping
	var body []byte
	if experiment {
		var readErr error
		raw, body, readErr = readExampleExperimentTemplate(data)
		if readErr != nil {
			return nil, nil, exampleFinding("parse", fmt.Sprintf("failed to parse %s: %v", name, readErr), name), nil
		}
	} else {
		var refusal *observationRefusal
		var observeErr error
		raw, refusal, observeErr = check.readSDLTemplate(ctx, name, data)
		if observeErr != nil {
			return nil, nil, Finding{}, observeErr
		}
		if refusal != nil {
			return nil, nil, exampleFinding("parse", "failed to parse "+name+": "+refusal.message, name), nil
		}
	}

	if raw == nil {
		return nil, nil, exampleFinding("shape", name+" must be a YAML mapping at the top level", name), nil
	}
	return raw, body, Finding{}, nil
}

func (check *exampleLibraryCheck) readSDLTemplate(ctx context.Context, name string, data []byte) (*mapping, *observationRefusal, error) {
	entry := path.Clean(name)
	result, refusal, err := check.observe(ctx, exampleSDLObserve, exampleSourceInput{Entry: entry, Sources: map[string][]byte{entry: data}, Kind: exampleTemplateKind})
	if err != nil || refusal != nil {
		return nil, refusal, err
	}
	if result.size() != 3 || !result.has("document") {
		return nil, nil, errors.New("invalid SDL template observation")
	}
	return object(result.get("document")), nil, nil
}

func readExampleExperimentTemplate(data []byte) (*mapping, []byte, error) {
	node, err := yamlDocument(data)
	if err != nil {
		return nil, nil, err
	}
	if keyErr := checkExperimentTemplateKeys(node, 0); keyErr != nil {
		return nil, nil, keyErr
	}
	value, err := constructYAML(node, map[*yaml.Node]any{}, 0)
	if err != nil {
		return nil, nil, err
	}
	raw := object(value)
	if raw == nil {
		return nil, nil, nil
	}
	root := node.Content[0]
	for i := 0; i < len(root.Content); i += 2 {
		if root.Content[i].Value == "body" {
			body, err := yaml.Marshal(root.Content[i+1])
			return raw, body, err
		}
	}
	return raw, nil, nil
}

func checkExperimentTemplateKeys(node *yaml.Node, depth int) error {
	if node.Kind == yaml.AliasNode || depth > workflowYAMLDepth {
		return errors.New("experiment YAML does not allow aliases or excess nesting")
	}
	if node.Kind == yaml.MappingNode {
		if err := experimentMappingKeys(node, depth); err != nil {
			return err
		}
	}

	for _, child := range node.Content {
		if err := checkExperimentTemplateKeys(child, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func experimentMappingKeys(node *yaml.Node, depth int) error {
	seen := map[any]bool{}
	for i := 0; i < len(node.Content); i += 2 {
		member := node.Content[i]
		if member.Tag == "!!merge" {
			return errors.New("experiment YAML does not allow merge keys")
		}
		key, err := constructYAMLKey(member, map[*yaml.Node]any{}, depth+1)
		if err != nil {
			return err
		}
		identity := yamlKey(key)
		if seen[identity] {
			return errors.New("experiment YAML does not allow duplicate keys")
		}
		seen[identity] = true
	}
	return nil
}

func exampleValidationList(value any) bool {
	items, _ := value.([]any)
	if len(items) == 0 {
		return false
	}
	for _, item := range items {
		entry := object(item)
		for _, field := range []string{"command", "expected"} {
			if strings.TrimFunc(scientificString(entry, field), pythonWhitespace) == "" {
				return false
			}
		}
	}
	return true
}
