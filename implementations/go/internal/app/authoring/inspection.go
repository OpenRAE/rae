package authoring

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/internal/app/pipeline"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

// maxDisplayDepth bounds recursive rendering of nested values and entities.
const maxDisplayDepth = 20

// scenarioView is a structurally admitted scenario with its authored order.
type scenarioView struct {
	fields map[string]any
	source source.View
}

// inspect parses structurally, or returns the refusal text.
func (s *Service) inspect(ctx context.Context, content string) (scenarioView, string, error) {
	if utf8Size(content) > maxInputBytes {
		return scenarioView{}, tooLarge, nil
	}
	admitted, err := pipeline.Run(ctx, pipeline.Request{Source: []byte(content), MigrationPolicy: policy(false), Through: pipeline.Parse})
	if err != nil {
		failure := pipeline.Classify(pipeline.Parse, err)
		if failure.Class != pipeline.Invalid {
			return scenarioView{}, "", err
		}
		return scenarioView{}, "PARSE ERROR:\n" + parseDetails(failure.Source), nil
	}
	fields, err := documentFields(admitted.Document.JSON())
	if err != nil {
		return scenarioView{}, "", err
	}
	return scenarioView{fields: fields, source: admitted.Document.SourceView()}, "", nil
}

// entries returns the entries of a mapping in authored order. A shorthand
// list keeps its list order; other keys follow in sorted order.
func (v scenarioView) entries(tokens ...string) ([]string, map[string]any) {
	value := v.value(tokens...)
	mapping, _ := value.(map[string]any)
	cursor := v.source
	for _, token := range tokens {
		cursor = cursor.Child(token)
	}
	order := cursor.Keys()
	if order == nil {
		for _, item := range cursor.Elements() {
			if name, ok := item.Scalar(); ok {
				order = append(order, name)
			}
		}
	}
	keys := []string{}
	for _, key := range order {
		if _, present := mapping[key]; present && !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	var rest []string
	for key := range mapping {
		if !slices.Contains(keys, key) {
			rest = append(rest, key)
		}
	}
	slices.Sort(rest)
	return append(keys, rest...), mapping
}

func (v scenarioView) value(tokens ...string) any {
	var current any = v.fields
	for _, token := range tokens {
		mapping, _ := current.(map[string]any)
		current = mapping[token]
	}
	return current
}

// Summarize describes the scenario structure.
func (s *Service) Summarize(ctx context.Context, content string) (string, error) {
	view, refusal, err := s.inspect(ctx, content)
	if refusal != "" || err != nil {
		return refusal, err
	}
	lines := headerLines(view)
	lines = append(lines, sectionLines(view)...)
	lines = append(lines, topologyLines(view)...)
	lines = append(lines, variableLines(view)...)
	if names, entities := view.entries(termEntities); len(names) > 0 {
		lines = append(lines, "\n--- Entities ---")
		lines = entityLines(view, []string{termEntities}, names, entities, lines, 2, 0)
	}
	lines = append(lines, objectiveLines(view)...)
	lines = append(lines, workflowLines(view)...)
	return strings.Join(lines, "\n"), nil
}

// headerLines names the scenario, its description and a pinned version.
func headerLines(view scenarioView) []string {
	lines := []string{"Scenario: " + pyText(view.fields[termName])}
	if description, _ := view.fields["description"].(string); description != "" {
		lines = append(lines, "Description: "+strings.TrimSpace(description))
	}
	if version, present := view.fields["version"]; present && pyText(version) != "*" {
		lines = append(lines, "Version: "+pyText(version))
	}
	return lines
}

// sectionLines counts the elements of each populated section.
func sectionLines(view scenarioView) []string {
	lines := []string{"\n--- Sections ---"}
	total := 0
	for _, item := range sectionCounts(view.fields, authoringSections) {
		total += item.count
		lines = append(lines, fmt.Sprintf("  %s: %d", item.name, item.count))
	}
	return append(lines, fmt.Sprintf("  (total named elements: %d)", total))
}

// topologyLines counts the compute nodes and switches.
func topologyLines(view scenarioView) []string {
	names, nodes := view.entries(termNodes)
	if len(names) == 0 {
		return nil
	}
	compute, switches := 0, 0
	for _, name := range names {
		switch nodeType(nodes[name]) {
		case "compute":
			compute++
		case "switch":
			switches++
		}
	}
	return []string{"\n--- Topology ---", fmt.Sprintf("  Compute nodes: %d", compute), fmt.Sprintf("  Switches: %d", switches)}
}

// workflowLines summarizes each workflow.
func workflowLines(view scenarioView) []string {
	names, workflows := view.entries(termWorkflows)
	if len(names) == 0 {
		return nil
	}
	lines := []string{"\n--- Workflows ---"}
	for _, name := range names {
		workflow, _ := workflows[name].(map[string]any)
		lines = append(lines, fmt.Sprintf("  %s: %d steps, start=%s", name, members(workflow["steps"]), pyText(workflow["start"])))
	}
	return lines
}

func nodeType(value any) string {
	node, _ := value.(map[string]any)
	return strings.ToLower(pyText(node["type"]))
}

func variableLines(view scenarioView) []string {
	names, variables := view.entries("variables")
	if len(names) == 0 {
		return nil
	}
	lines := []string{"\n--- Variables ---"}
	for _, name := range names {
		variable, _ := variables[name].(map[string]any)
		line := "  ${" + name + "}: " + pyText(variable["type"])
		if value, present := variable["default"]; present && value != nil {
			line += " (default: " + pyText(value) + ")"
		}
		if required, _ := variable["required"].(bool); required {
			line += " [required]"
		}
		lines = append(lines, line)
	}
	return lines
}

func entityLines(view scenarioView, tokens, names []string, entities map[string]any, lines []string, indent, depth int) []string {
	prefix := strings.Repeat(" ", indent)
	if depth > maxDisplayDepth {
		return append(lines, prefix+"(truncated — max depth reached)")
	}
	for _, name := range names {
		entity, _ := entities[name].(map[string]any)
		display := pyText(entity[termName])
		if entity[termName] == nil || display == "" {
			display = name
		}
		role := ""
		if value, present := entity["role"]; present && value != nil {
			role = " (" + pyText(value) + ")"
		}
		lines = append(lines, prefix+name+": "+display+role)
		path := append(slices.Clone(tokens), name, termEntities)
		if childNames, children := view.entries(path...); len(childNames) > 0 {
			lines = entityLines(view, path, childNames, children, lines, indent+2, depth+1)
		}
	}
	return lines
}

func objectiveLines(view scenarioView) []string {
	names, objectives := view.entries(termObjectives)
	if len(names) == 0 {
		return nil
	}
	lines := []string{"\n--- Objectives ---"}
	for _, name := range names {
		objective, _ := objectives[name].(map[string]any)
		depends := ""
		if values := textList(objective["depends_on"]); len(values) > 0 {
			depends = " (depends: " + strings.Join(values, ", ") + ")"
		}
		lines = append(lines, "  "+name+": owner="+orNone(objective["owner"])+", assigned_participant="+orNone(objective["assigned_participant"])+depends)
	}
	return lines
}

func orNone(value any) string {
	if text := pyText(value); value != nil && text != "" {
		return text
	}
	return "none"
}

// ListElements lists named elements, optionally for one section.
func (s *Service) ListElements(ctx context.Context, content, section string) (string, error) {
	view, refusal, err := s.inspect(ctx, content)
	if refusal != "" || err != nil {
		return refusal, err
	}
	filter := strings.ToLower(strings.TrimSpace(section))
	all := filter == termAll || filter == ""
	var lines []string
	for _, field := range authoringSections {
		if all || field == filter {
			lines = append(lines, elementLines(view, field)...)
		}
	}
	switch {
	case len(lines) > 0:
		return strings.Join(lines, "\n"), nil
	case !all:
		return "Section '" + filter + "' is empty or does not exist.", nil
	default:
		return "Scenario has no named elements.", nil
	}
}

// elementLines lists the named elements of one section, with nested entities.
func elementLines(view scenarioView, field string) []string {
	names, _ := view.entries(field)
	if len(names) == 0 {
		return nil
	}
	lines := []string{"\n" + field + ":"}
	for _, name := range names {
		lines = append(lines, "  - "+name)
	}
	if field != termEntities {
		return lines
	}
	if nested := nestedEntities(view, []string{termEntities}, "", 0); len(nested) > 0 {
		lines = append(lines, "  (nested entities):")
		for _, name := range nested {
			lines = append(lines, "    - "+name)
		}
	}
	return lines
}

// nestedEntities returns the dotted names of entities below the top level.
func nestedEntities(view scenarioView, tokens []string, prefix string, depth int) []string {
	if depth > maxDisplayDepth {
		return nil
	}
	names, _ := view.entries(tokens...)
	var result []string
	for _, name := range names {
		dotted := prefix + name
		if prefix != "" {
			result = append(result, dotted)
		}
		result = append(result, nestedEntities(view, append(slices.Clone(tokens), name, termEntities), dotted+".", depth+1)...)
	}
	return result
}

// flatEntity finds a nested entity by its dotted name.
func flatEntity(view scenarioView, name string) (any, bool) {
	tokens := []string{termEntities}
	parts := strings.Split(name, ".")
	for i, part := range parts {
		if i > 0 {
			tokens = append(tokens, termEntities)
		}
		tokens = append(tokens, part)
	}
	value := view.value(tokens...)
	return value, value != nil
}

// Element describes one named element.
func (s *Service) Element(ctx context.Context, content, name string) (string, error) {
	view, refusal, err := s.inspect(ctx, content)
	if refusal != "" || err != nil {
		return refusal, err
	}
	name = strings.TrimSpace(name)
	if sectionName, element, qualified := strings.Cut(name, "."); qualified && slices.Contains(authoringSections, sectionName) {
		// Only known SDL sections are read; never arbitrary members.
		if entries, ok := view.fields[sectionName].(map[string]any); ok {
			if value, present := entries[element]; present {
				return formatElement(sectionName, element, value), nil
			}
		}
	}
	matches := sectionsHolding(view, name)
	switch len(matches) {
	case 0:
		if value, ok := flatEntity(view, name); ok {
			return formatElement(termEntities, name, value), nil
		}
		return "Element '" + name + "' not found. Use `sdl_list_elements` to see all available elements, or try a qualified ref like 'nodes.my-node'.", nil
	case 1:
		entries, _ := view.fields[matches[0]].(map[string]any)
		return formatElement(matches[0], name, entries[name]), nil
	default:
		lines := []string{"Ambiguous name '" + name + "' found in multiple sections:"}
		for _, field := range matches {
			lines = append(lines, "  - "+field+"."+name)
		}
		return strings.Join(append(lines, "Use a qualified ref to disambiguate."), "\n"), nil
	}
}

// sectionsHolding returns the sections that declare an unqualified name.
func sectionsHolding(view scenarioView, name string) []string {
	var matches []string
	for _, field := range authoringSections {
		if entries, ok := view.fields[field].(map[string]any); ok {
			if _, present := entries[name]; present {
				matches = append(matches, field)
			}
		}
	}
	return matches
}

func formatElement(section, name string, value any) string {
	lines := []string{section + "." + name}
	fields, ok := value.(map[string]any)
	if !ok {
		return strings.Join(append(lines, "  "+pyText(value)), "\n")
	}
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		if members(fields[key]) == 0 && isContainer(fields[key]) || fields[key] == nil {
			continue
		}
		lines = append(lines, "  "+key+": "+displayValue(fields[key], 4, 0))
	}
	return strings.Join(lines, "\n")
}

func isContainer(value any) bool {
	switch value.(type) {
	case map[string]any, []any:
		return true
	default:
		return false
	}
}

func displayValue(value any, indent, depth int) string {
	if depth > maxDisplayDepth {
		return "(...)"
	}
	prefix := strings.Repeat(" ", indent)
	switch typed := value.(type) {
	case map[string]any:
		if len(typed) == 0 {
			return "{}"
		}
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		parts := make([]string, 0, len(keys))
		for _, key := range keys {
			parts = append(parts, prefix+key+": "+displayValue(typed[key], indent+2, depth+1))
		}
		return "\n" + strings.Join(parts, "\n")
	case []any:
		if len(typed) == 0 {
			return "[]"
		}
		if texts := textList(typed); len(texts) == len(typed) {
			return "[" + strings.Join(texts, ", ") + "]"
		}
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			parts = append(parts, prefix+"- "+displayValue(item, indent+2, depth+1))
		}
		return "\n" + strings.Join(parts, "\n")
	default:
		return pyText(value)
	}
}
