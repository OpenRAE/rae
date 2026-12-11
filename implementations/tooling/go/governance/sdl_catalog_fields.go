package governance

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const catalogActualValueSeparator = ", catalog says "

var sdlCatalogSummary = regexp.MustCompile(`<!-- sdl-catalog-summary top-level=(\d+) metadata-composition=(\d+) sections=(\d+) maps=(\d+) lists=(\d+) -->`)

type sdlCatalogTop struct {
	field, kind, shape, presence, identity, references, owner string
	lifecycle                                                 []string
}

func (facts sdlCatalogFacts) checkTop(text string, schema *mapping) ([]Finding, []sdlCatalogTop) {
	rows, err := sdlCatalogTable(text, sdlCatalogTopHeading, "top-level field", 8)
	if err != nil {
		return []Finding{sdlCatalogFinding(sdlCatalogSections, "parse", err.Error())}, nil
	}
	top := make([]sdlCatalogTop, 0, len(rows))
	byName := map[string]sdlCatalogTop{}
	for _, row := range rows {
		cells := row.cells
		entry := sdlCatalogTop{
			field: sdlCatalogUnquote(cells[0]), kind: strings.ToLower(cells[1]), shape: strings.ToLower(cells[2]),
			lifecycle: sdlCatalogNonemptyTokens(strings.ToLower(cells[3])), presence: strings.ToLower(cells[4]),
			identity: sdlCatalogUnquote(cells[5]), references: strings.ToLower(cells[6]), owner: cells[7],
		}
		top, byName[entry.field] = append(top, entry), entry
	}
	provided := object(schema.get(researchPropertiesField))
	schemaFields := sdlCatalogSet(sortedMappingKeys(provided))
	modelFields, catalogFields := sdlCatalogMapKeys(facts.fields), sdlCatalogMapKeys(byName)
	var findings []Finding
	if len(sdlCatalogSymmetric(modelFields, schemaFields))+len(sdlCatalogSymmetric(modelFields, catalogFields)) > 0 {
		message := fmt.Sprintf("field sets differ: catalog-only=%s, model-only=%s, schema-only=%s, model-only-vs-schema=%s",
			pythonRepr(sdlCatalogDifference(catalogFields, modelFields)), pythonRepr(sdlCatalogDifference(modelFields, catalogFields)),
			pythonRepr(sdlCatalogDifference(schemaFields, modelFields)), pythonRepr(sdlCatalogDifference(modelFields, schemaFields)),
		)
		findings = append(findings, sdlCatalogFinding(sdlCatalogSections, "field-set", message))
	}
	for _, name := range sortedMappingKeys(provided) {
		row, exists := byName[name]
		model, known := facts.fields[name]
		if exists && known {
			findings = append(findings, facts.checkField(row, model, object(provided.get(name)))...)
		}
	}
	findings = append(findings, facts.checkMapSet(top)...)
	findings = append(findings, sdlCatalogCheckSummary(text, top)...)
	required, _ := stringList(schema.get(catalogPhaseRequired), true)
	modelRequired := map[string]bool{}
	for name, row := range facts.fields {
		if row.required {
			modelRequired[name] = true
		}
	}
	if difference := sdlCatalogSymmetric(modelRequired, sdlCatalogSet(required)); len(difference) > 0 {
		message := "published schema required set differs from model: " + pythonRepr(difference)
		findings = append(findings, sdlCatalogFinding(sdlCatalogSchema, "schema-required", message))
	}
	return findings, top
}

func (facts sdlCatalogFacts) checkField(row sdlCatalogTop, model sdlCatalogField, schema *mapping) []Finding {
	id := pythonRepr(row.field)
	shape := sdlCatalogShape(schema, 0)
	if facts.maps[row.field] {
		shape = catalogMapShape
	}
	var findings []Finding
	if row.shape != shape {
		findings = append(findings, sdlCatalogFinding(sdlCatalogSections, "field-shape", id+" is "+shape+catalogActualValueSeparator+row.shape))
	}
	presence := sdlCatalogPresence(model)
	if row.presence != presence {
		findings = append(findings, sdlCatalogFinding(sdlCatalogSections, "field-default", id+" is "+presence+catalogActualValueSeparator+row.presence))
	}
	if row.identity != model.identity {
		message := id + " identity is " + pythonRepr(model.identity) + catalogActualValueSeparator + pythonRepr(row.identity)
		findings = append(findings, sdlCatalogFinding(sdlCatalogSections, "field-identity", message))
	}
	if row.kind != model.kind {
		findings = append(findings, sdlCatalogFinding(sdlCatalogSections, "field-kind", id+" has invalid kind "+pythonRepr(row.kind)))
	}
	var lifecycle []string
	for _, phase := range sdlCatalogPhaseOrder()[:3] {
		if facts.phase(phase, row.field) != catalogPhaseForbidden {
			lifecycle = append(lifecycle, phase)
		}
	}
	if !slices.Equal(row.lifecycle, lifecycle) {
		message := id + " lifecycle is " + sdlCatalogTuple(lifecycle) + catalogActualValueSeparator + sdlCatalogTuple(row.lifecycle)
		findings = append(findings, sdlCatalogFinding(sdlCatalogSections, "lifecycle", message))
	}
	if !slices.Contains([]string{"scalar", "mapping", catalogMapShape, catalogListShape}, row.shape) || row.identity == "" || row.owner == "" {
		findings = append(findings, sdlCatalogFinding(sdlCatalogSections, "row-incomplete", id+" has an incomplete classification"))
	}
	return findings
}

func sdlCatalogShape(schema *mapping, depth int) string {
	if depth > researchEnvelopeDepth {
		return catalogUnknownShape
	}
	if branches, ok := scientificRows(schema.get("anyOf")); ok {
		nonnull := slices.DeleteFunc(branches, func(branch *mapping) bool { return branch.get("type") == "null" })
		if len(nonnull) == 1 {
			return sdlCatalogShape(nonnull[0], depth+1)
		}
	}
	switch schema.get("type") {
	case "string":
		return "scalar"
	case "array":
		return catalogListShape
	case "object":
		return catalogMapShape
	case nil:
		if schema.get("default") == nil {
			return "mapping"
		}
	}
	return catalogUnknownShape
}

func sdlCatalogPresence(field sdlCatalogField) string {
	if field.required {
		return catalogPhaseRequired
	}
	const prefix = "optional; default "
	switch value := field.value.(type) {
	case nil:
		return prefix + "null"
	case string:
		if value == "" {
			return prefix + "empty string"
		}
	case []any:
		if len(value) == 0 {
			return prefix + "empty list"
		}
	case *mapping:
		if value.size() == 0 {
			return prefix + "empty map"
		}
	}
	return prefix + "`" + pythonStr(field.value) + "`"
}

func (facts sdlCatalogFacts) phase(phase, name string) string {
	if state := scientificString(facts.phases[phase], name); state != "" {
		return state
	}
	return catalogPhaseForbidden
}

func sdlCatalogNonemptyTokens(value string) []string {
	return slices.DeleteFunc(sdlCatalogSplit(value), func(value string) bool { return value == "" })
}

func sdlCatalogTuple(values []string) string {
	items := make(yamlTuple, len(values))
	for i, value := range values {
		items[i] = value
	}
	text := pythonRepr(items)
	if len(values) == 1 {
		return strings.TrimSuffix(text, ")") + ",)"
	}
	return text
}

func (facts sdlCatalogFacts) checkMapSet(rows []sdlCatalogTop) []Finding {
	maps := map[string]bool{}
	for _, row := range rows {
		if row.shape == catalogMapShape {
			maps[row.field] = true
		}
	}
	var findings []Finding
	if difference := sdlCatalogSymmetric(maps, facts.maps); len(difference) > 0 {
		findings = append(findings, sdlCatalogFinding(sdlCatalogSections, "map-set", "map fields differ from mapping registry: "+pythonRepr(difference)))
	}
	if slices.ContainsFunc(facts.moduleMaps, func(name string) bool { return !maps[name] }) {
		findings = append(findings, sdlCatalogFinding(sdlCatalogSections, "module-map-set", "module export maps are not a subset of catalogued maps"))
	}
	return findings
}

func sdlCatalogCheckSummary(text string, rows []sdlCatalogTop) []Finding {
	top, meta, maps, lists := len(rows), 0, 0, 0
	for _, row := range rows {
		if row.kind != catalogSectionKind {
			meta++
		} else if row.shape == catalogListShape {
			lists++
		}
		if row.shape == catalogMapShape {
			maps++
		}
	}
	counts := []int{top, meta, top - meta, maps, lists}
	if sdlCatalogSummaryMatches(sdlCatalogSummary.FindStringSubmatch(text), counts) {
		return nil
	}
	message := fmt.Sprintf("checked summary is absent or stale; expected {'top': %d, 'meta': %d, 'sections': %d, 'maps': %d, 'lists': %d}", top, meta, top-meta, maps, lists)
	return []Finding{sdlCatalogFinding(sdlCatalogSections, exampleSummaryField, message)}
}

func sdlCatalogSummaryMatches(fields []string, counts []int) bool {
	if len(fields) != len(counts)+1 {
		return false
	}
	for i, expected := range counts {
		digits := fields[i+1]
		trimmed := strings.TrimLeft(digits, "0")
		if trimmed == "" {
			trimmed = "0"
		}
		value, err := strconv.Atoi(trimmed)
		if len(digits) > 4300 || value != expected || err != nil {
			return false
		}
	}
	return true
}

func (facts sdlCatalogFacts) checkPhases(text string) []Finding {
	rows, err := sdlCatalogTable(text, sdlCatalogPhaseHeading, "phase-specific member", 6)
	if err != nil {
		return []Finding{sdlCatalogFinding(sdlCatalogPhases, "phase-parse", err.Error())}
	}
	var findings []Finding
	actual := map[string]sdlCatalogRow{}
	for _, row := range rows {
		actual[sdlCatalogUnquote(row.cells[0])] = row
	}
	expected := facts.phaseSpecific()
	byName := sdlCatalogMapKeys(actual)
	if len(sdlCatalogSymmetric(expected, byName)) != 0 {
		message := "phase-specific member set differs: catalog-only=" + pythonRepr(sdlCatalogDifference(byName, expected)) + ", model-only=" + pythonRepr(sdlCatalogDifference(expected, byName))
		findings = append(findings, sdlCatalogFinding(sdlCatalogPhases, "phase-members", message))
	}
	for _, name := range slices.Sorted(maps.Keys(expected)) {
		if row, found := actual[name]; found {
			findings = append(findings, facts.checkPhaseMember(name, row)...)
		}
	}
	if row, present := actual["realization"]; present {
		findings = append(findings, sdlCatalogRealizationTransfer(row.cells[5])...)
	}
	return findings
}

func (facts sdlCatalogFacts) checkPhaseMember(name string, row sdlCatalogRow) []Finding {
	var expectedStatus, actualStatus []string
	for i, phase := range sdlCatalogPhaseOrder() {
		expectedStatus = append(expectedStatus, facts.phase(phase, name))
		actualStatus = append(actualStatus, strings.ToLower(row.cells[i+1]))
	}
	id := pythonRepr(name)
	var findings []Finding
	if !slices.Equal(expectedStatus, actualStatus) {
		message := id + " phase membership is " + sdlCatalogTuple(expectedStatus) + catalogActualValueSeparator + sdlCatalogTuple(actualStatus)
		findings = append(findings, sdlCatalogFinding(sdlCatalogPhases, "phase-membership", message))
	}
	if row.cells[5] == "" {
		findings = append(findings, sdlCatalogFinding(sdlCatalogPhases, "phase-transfer", id+" has no phase-transfer disposition"))
	}
	return findings
}

func sdlCatalogRealizationTransfer(text string) []Finding {
	var missing []string
	for _, path := range []string{"expansion_provenance.realization_designations", "instantiation_provenance.realization_designations"} {
		if !strings.Contains(text, "`"+path+"`") {
			missing = append(missing, path)
		}
	}
	if len(missing) > 0 {
		return []Finding{sdlCatalogFinding(sdlCatalogPhases, "phase-transfer", "realization transfer omits portable designation paths: "+pythonRepr(missing))}
	}
	return nil
}

func (facts sdlCatalogFacts) phaseSpecific() map[string]bool {
	expected := map[string]bool{}
	for _, name := range sortedMappingKeys(facts.phases["normalized"]) {
		for _, phase := range sdlCatalogPhaseOrder() {
			if facts.phase(phase, name) == catalogPhaseForbidden {
				expected[name] = true
				break
			}
		}
	}
	return expected
}
