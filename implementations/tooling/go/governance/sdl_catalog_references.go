package governance

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

type sdlCatalogEdge struct {
	target, phase, failure string
}

type sdlCatalogReferencesFacts struct {
	edges       map[string]sdlCatalogEdge
	edgeOrder   []string
	completions *mapping
	families    []researchRuntimeFamily
}

type sdlCatalogReference struct {
	source, owner string
	edge          sdlCatalogEdge
}

func readSDLCatalogReferences(ctx context.Context, observer *researchObserver) (sdlCatalogReferencesFacts, error) {
	result, refusal, err := observer.request(ctx, "runtime-reference-facts", struct{}{})
	if err != nil {
		return sdlCatalogReferencesFacts{}, err
	}
	families, goodFamilies := researchRuntimeFamilies(result.get("runtime_families"))
	edges, goodEdges := scientificRows(result.get("reference_edges"))
	domains := object(result.get("completion_domains"))
	if refusal != nil || result.size() != 3 || !goodFamilies || !goodEdges || len(edges) == 0 || domains.size() == 0 {
		return sdlCatalogReferencesFacts{}, errors.New("invalid SDL reference observation")
	}
	facts := sdlCatalogReferencesFacts{edges: map[string]sdlCatalogEdge{}, completions: domains, families: families}
	for _, row := range edges {
		source := scientificString(row, "source")
		edge := sdlCatalogEdge{
			target: scientificString(row, "target"), phase: scientificString(row, "phase"), failure: scientificString(row, "failure"),
		}
		if _, exists := facts.edges[source]; exists || row.size() != 5 || source == "" || scientificString(row, "owner") == "" ||
			edge.target == "" || edge.phase == "" || edge.failure == "" {
			return sdlCatalogReferencesFacts{}, errors.New("invalid SDL reference edge observation")
		}
		facts.edges[source] = edge
		facts.edgeOrder = append(facts.edgeOrder, source)
	}
	for _, source := range sortedMappingKeys(domains) {
		if targets, valid := stringList(domains.get(source), true); !valid || len(targets) == 0 {
			return sdlCatalogReferencesFacts{}, errors.New("invalid SDL reference completion observation")
		}
	}
	return facts, nil
}

func (facts sdlCatalogReferencesFacts) check(repo *repository, text string, top []sdlCatalogTop, schema *mapping) []Finding {
	rows, err := sdlCatalogTable(text, sdlCatalogReferenceHeading, "reference edge", 5)
	if err != nil {
		return []Finding{sdlCatalogFinding(sdlCatalogReferences, "reference-parse", err.Error())}
	}
	actual := map[string]sdlCatalogEdge{}
	references := make([]sdlCatalogReference, 0, len(rows))
	for _, row := range rows {
		source := sdlCatalogUnquote(row.cells[0])
		edge := sdlCatalogEdge{
			target: sdlCatalogUnquote(row.cells[1]), phase: strings.ToLower(row.cells[2]), failure: strings.ToLower(row.cells[3]),
		}
		actual[source] = edge
		references = append(references, sdlCatalogReference{source: source, owner: row.cells[4], edge: edge})
	}
	var findings []Finding
	if differing := sdlCatalogDiffering(actual, facts.edges); len(differing) > 0 {
		message := "reference-edge contract differs for: " + pythonRepr(differing)
		findings = append(findings, sdlCatalogFinding(sdlCatalogReferences, "reference-row", message))
	}
	findings = append(findings, facts.checkCompletionTargets(references)...)
	findings = append(findings, facts.checkReferenceRows(repo, references, schema)...)
	for _, source := range facts.edgeOrder {
		if strings.HasPrefix(source, "behavior_specifications.*.") && facts.edges[source] != actual[source] {
			findings = append(findings, sdlCatalogFinding(sdlCatalogReferences, "behavior-edge", source+" must match its behavior reference contract"))
		}
	}
	findings = append(findings, sdlCatalogReferenceCoverage(references, top)...)
	return findings
}

func sdlCatalogDiffering[T comparable](left, right map[string]T) []string {
	var keys []string
	for k, value := range left {
		other, exists := right[k]
		if !exists || value != other {
			keys = append(keys, k)
		}
	}
	for k := range right {
		if _, exists := left[k]; !exists {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}

func sdlCatalogReferenceKey(source string) (string, string) {
	parts := strings.Split(strings.ReplaceAll(source, "[]", ""), ".")
	return parts[0], parts[len(parts)-1]
}

func (facts sdlCatalogReferencesFacts) checkCompletionTargets(rows []sdlCatalogReference) []Finding {
	byKey := map[[2]string]map[string]bool{}
	for _, row := range rows {
		section, field := sdlCatalogReferenceKey(row.source)
		key := [2]string{section, field}
		if byKey[key] == nil {
			byKey[key] = map[string]bool{}
		}
		byKey[key][row.edge.target] = true
	}
	var findings []Finding
	for _, source := range sortedMappingKeys(facts.completions) {
		section, field := sdlCatalogReferenceKey(source)
		actual := byKey[[2]string{section, field}]
		domains, _ := stringList(facts.completions.get(source), true)
		for _, expected := range domains {
			if actual[expected] {
				continue
			}
			var received any
			if len(actual) > 0 {
				received = slices.Sorted(maps.Keys(actual))
			}
			message := fmt.Sprintf("%s expects domain %s, catalog says %s", sdlCatalogTuple([]string{section, field}), pythonRepr(expected), pythonRepr(received))
			findings = append(findings, sdlCatalogFinding(sdlCatalogReferences, "reference-domain", message))
		}
	}
	return findings
}

func (facts sdlCatalogReferencesFacts) checkReferenceRows(repo *repository, rows []sdlCatalogReference, schema *mapping) []Finding {
	var findings []Finding
	for _, row := range rows {
		// Known paths come from the observer registry. Other paths must still
		// traverse the typed model before they can be compared with the registry.
		if _, known := facts.edges[row.source]; !known && !sdlCatalogSchemaPath(schema, row.source) {
			findings = append(findings, sdlCatalogFinding(sdlCatalogReferences, "reference-path", pythonRepr(row.source)+" does not traverse the typed SDL model"))
		}
		if !sdlCatalogNormativeOwner(repo, row.owner) {
			findings = append(findings, sdlCatalogFinding(sdlCatalogReferences, "reference-owner", pythonRepr(row.source)+" has no normative prose/ADR owner"))
		}
	}
	return findings
}

func sdlCatalogSchemaPath(schema *mapping, path string) bool {
	segments := strings.Split(path, ".")
	nodes := []*mapping{schema}
	for index, segment := range segments {
		if segment == "$key" {
			return index == len(segments)-1 && index > 0 && segments[index-1] == "*"
		}
		nodes = sdlCatalogSchemaMembers(schema, nodes, segment)
		if len(nodes) == 0 {
			return false
		}
	}
	return true
}

func sdlCatalogSchemaMembers(root *mapping, nodes []*mapping, segment string) []*mapping {
	var next []*mapping
	visited := map[*mapping]bool{}
	for len(nodes) > 0 {
		node := nodes[len(nodes)-1]
		nodes = nodes[:len(nodes)-1]
		if node == nil || visited[node] {
			continue
		}
		visited[node] = true
		nodes = append(nodes, sdlCatalogSchemaAlternatives(root, node)...)
		next = sdlCatalogAppendSchemaMember(next, root, node, segment)
	}
	return next
}

func sdlCatalogSchemaAlternatives(root, node *mapping) []*mapping {
	var branches []*mapping
	if pointer := scientificString(node, "$ref"); strings.HasPrefix(pointer, "#/") {
		value, _ := coveragePointer(root, pointer)
		branches = append(branches, object(value))
	}
	for _, key := range []string{"anyOf", "allOf", "oneOf"} {
		rows, _ := scientificRows(node.get(key))
		branches = append(branches, rows...)
	}
	return branches
}

func sdlCatalogAppendSchemaMember(next []*mapping, root, node *mapping, segment string) []*mapping {
	if segment == "*" {
		for _, name := range []string{researchAdditionalProperties, "items"} {
			if child := object(node.get(name)); child != nil {
				next = append(next, child)
			}
		}
		return next
	}
	name := strings.TrimSuffix(segment, "[]")
	child := object(object(node.get(researchPropertiesField)).get(name))
	if child == nil {
		return next
	}
	if name == segment {
		next = append(next, child)
	} else {
		next = append(next, sdlCatalogSchemaMembers(root, []*mapping{child}, "*")...)
	}
	return next
}

func sdlCatalogReferenceCoverage(references []sdlCatalogReference, top []sdlCatalogTop) []Finding {
	sections := map[string]bool{}
	for _, row := range references {
		section, _ := sdlCatalogReferenceKey(row.source)
		sections[section] = true
	}
	classifications := map[string]bool{}
	for _, row := range top {
		classifications[row.field] = row.references == "catalogued"
	}
	var findings []Finding
	for _, section := range slices.Sorted(maps.Keys(sections)) {
		if !classifications[section] {
			message := "reference source section " + pythonRepr(section) + " is not marked catalogued"
			findings = append(findings, sdlCatalogFinding(sdlCatalogSections, "reference-coverage", message))
		}
	}
	for _, row := range top {
		if classifications[row.field] && !sections[row.field] {
			message := pythonRepr(row.field) + " is marked catalogued but has no edge row"
			findings = append(findings, sdlCatalogFinding(sdlCatalogReferences, "reference-coverage", message))
		}
	}
	return findings
}

func (facts sdlCatalogReferencesFacts) checkRuntime(text string) []Finding {
	rows, err := sdlCatalogTable(text, sdlCatalogRuntimeHeading, "runtime family", 5)
	if err != nil {
		return []Finding{sdlCatalogFinding(sdlCatalogRuntime, "runtime-parse", err.Error())}
	}
	type familyRow struct{ collection, identity, children string }
	expected := map[string]familyRow{}
	for _, family := range facts.families {
		key := strings.ReplaceAll(family.collection, "_", "-")
		children := sdlCatalogFamilyChildren(family.children, "")
		expected[key] = familyRow{family.collection, family.identity, strings.Join(children, ",")}
	}
	actual := map[string]familyRow{}
	for _, row := range rows {
		cells := row.cells
		children := slices.DeleteFunc(sdlCatalogSplit(sdlCatalogUnquote(cells[3])), func(value string) bool { return value == catalogNoIdentity })
		actual[sdlCatalogUnquote(cells[0])] = familyRow{sdlCatalogUnquote(cells[1]), sdlCatalogUnquote(cells[2]), strings.Join(children, ",")}
	}
	if differing := sdlCatalogDiffering(actual, expected); len(differing) > 0 {
		return []Finding{sdlCatalogFinding(sdlCatalogRuntime, "runtime-family", "runtime-family catalog differs for: "+pythonRepr(differing))}
	}
	return nil
}

func sdlCatalogFamilyChildren(rows []researchRuntimeFamily, prefix string) []string {
	var children []string
	for _, row := range rows {
		path := prefix + row.collection + ":" + row.identity
		children = append(children, path)
		children = append(children, sdlCatalogFamilyChildren(row.children, path+"/")...)
	}
	return children
}
