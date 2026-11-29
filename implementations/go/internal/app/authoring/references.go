package authoring

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// edgeField names one member of an entry that the display graph follows.
// Keys reads the names of a mapping; other fields read a value or a list.
type edgeField struct {
	path []string
	keys bool
}

// edgeSection selects the displayed edges of one section. One table replaces
// per-section extractors and keeps the reference edge selection and order.
// keepEmpty records an entry even when it has no edges.
type edgeSection struct {
	section   string
	fields    []edgeField
	keepEmpty bool
}

var displayEdges = []edgeSection{ //nolint:gochecknoglobals // A fixed table.
	{section: termNodes, fields: []edgeField{{path: []string{termFeatures}, keys: true}, {path: []string{termConditions}, keys: true}}},
	{section: termInfrastructure, fields: []edgeField{{path: []string{"links"}}, {path: []string{"dependencies"}}}},
	{section: termFeatures, fields: []edgeField{{path: []string{"dependencies"}}}},
	{section: termEvents, fields: []edgeField{{path: []string{termAssertions}}, {path: []string{termInjects}}}},
	{section: "propositions", fields: []edgeField{{path: []string{"subjects"}}, {path: []string{"evidence_requirements"}}}, keepEmpty: true},
	{section: termAssertions, fields: []edgeField{{path: []string{"proposition"}}}, keepEmpty: true},
	{section: termScripts, fields: []edgeField{{path: []string{termEvents}, keys: true}}},
	{section: termStories, fields: []edgeField{{path: []string{termScripts}}}},
	{section: termRelationships, fields: []edgeField{{path: []string{"source"}}, {path: []string{"target"}}}},
	{section: termAccounts, fields: []edgeField{{path: []string{"node"}}}},
	{section: termContent, fields: []edgeField{{path: []string{"target"}}}},
	{section: termAgents, fields: []edgeField{{path: []string{"affiliations"}}, {path: []string{"starting_accounts"}}}},
	{section: termObjectives, fields: []edgeField{{path: []string{"assigned_participant"}}, {path: []string{"owner"}}, {path: []string{"actions"}}, {path: []string{"targets"}}, {path: []string{"depends_on"}}, {path: []string{"success", termAssertions}}}},
	{section: termInjects, fields: []edgeField{{path: []string{"from_entity"}}, {path: []string{"to_entities"}}}},
}

type edgeSource struct{ section, name string }

// displayGraph projects the selected edges of each entry.
func displayGraph(view scenarioView) map[edgeSource][]string {
	graph := map[edgeSource][]string{}
	for _, edges := range displayEdges {
		names, entries := view.entries(edges.section)
		for _, name := range names {
			entry, _ := entries[name].(map[string]any)
			targets := []string{}
			for _, field := range edges.fields {
				targets = append(targets, edgeTargets(entry, field)...)
			}
			if len(targets) > 0 || edges.keepEmpty {
				graph[edgeSource{edges.section, name}] = targets
			}
		}
	}
	return graph
}

func edgeTargets(entry map[string]any, field edgeField) []string {
	var value any = entry
	for _, token := range field.path {
		mapping, _ := value.(map[string]any)
		value = mapping[token]
	}
	switch typed := value.(type) {
	case map[string]any:
		if !field.keys {
			return nil
		}
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		return keys
	case []any:
		return textList(typed)
	case string:
		if typed == "" {
			return nil
		}
		return []string{typed}
	default:
		return nil
	}
}

// CheckReferences shows selected edges of one element or of the scenario.
func (s *Service) CheckReferences(ctx context.Context, content, name string) (string, error) {
	view, refusal, err := s.inspect(ctx, content)
	if refusal != "" || err != nil {
		return refusal, err
	}
	graph := displayGraph(view)
	if name = strings.TrimSpace(name); name != "" {
		return elementReferences(graph, name), nil
	}
	if len(graph) == 0 {
		return "No cross-references found in this scenario.", nil
	}
	sources := make([]edgeSource, 0, len(graph))
	for key := range graph {
		sources = append(sources, key)
	}
	slices.SortFunc(sources, func(a, b edgeSource) int {
		return strings.Compare(a.section+"\x00"+a.name, b.section+"\x00"+b.name)
	})
	lines := []string{"Cross-reference graph:"}
	for _, key := range sources {
		if targets := graph[key]; len(targets) > 0 {
			sorted := slices.Clone(targets)
			slices.Sort(sorted)
			lines = append(lines, "  "+key.section+"."+key.name+" -> "+strings.Join(sorted, ", "))
		}
	}
	return strings.Join(lines, "\n"), nil
}

func elementReferences(graph map[edgeSource][]string, name string) string {
	var outgoing, incoming []string
	for key, targets := range graph {
		qualified := key.section + "." + key.name
		for _, target := range targets {
			if key.name == name || qualified == name {
				outgoing = append(outgoing, target)
			}
			if target == name || strings.HasSuffix(target, "."+name) {
				incoming = append(incoming, qualified)
			}
		}
	}
	lines := []string{"References for '" + name + "':"}
	lines = append(lines, directionLines("Outgoing", "->", outgoing)...)
	return strings.Join(append(lines, directionLines("Incoming", "<-", incoming)...), "\n")
}

func directionLines(label, arrow string, references []string) []string {
	if len(references) == 0 {
		return []string{"\n  No " + strings.ToLower(label) + " references found."}
	}
	unique := slices.Clone(references)
	slices.Sort(unique)
	unique = slices.Compact(unique)
	lines := []string{fmt.Sprintf("\n  %s (%d):", label, len(references))}
	for _, reference := range unique {
		lines = append(lines, "    "+arrow+" "+reference)
	}
	return lines
}

// Diagram renders the switch and node topology.
func (s *Service) Diagram(ctx context.Context, content string) (string, error) {
	view, refusal, err := s.inspect(ctx, content)
	if refusal != "" || err != nil {
		return refusal, err
	}
	lines := []string{"Topology: " + pyText(view.fields[termName]), strings.Repeat("=", 40)}
	names, nodes := view.entries(termNodes)
	infrastructure, _ := view.fields[termInfrastructure].(map[string]any)
	switches, connected, unlinked := switchLinks(names, nodes, infrastructure)
	for _, name := range switches {
		lines = append(lines, switchLines(nodes, infrastructure, name, connected[name])...)
	}
	if len(unlinked) > 0 {
		lines = append(lines, "\n[unlinked compute nodes]")
		for _, name := range unlinked {
			lines = append(lines, "  └── "+name)
		}
	}
	return strings.Join(append(lines, dependencyLines(view)...), "\n"), nil
}

// switchLinks returns the switches in authored order, the compute nodes that
// link to each switch, and the compute nodes without links.
func switchLinks(names []string, nodes, infrastructure map[string]any) ([]string, map[string][]string, []string) {
	var switches, unlinked []string
	connected := map[string][]string{}
	for _, name := range names {
		if nodeType(nodes[name]) == "switch" {
			switches = append(switches, name)
			connected[name] = nil
		}
	}
	for _, name := range names {
		if nodeType(nodes[name]) != "compute" {
			continue
		}
		entry, _ := infrastructure[name].(map[string]any)
		links := textList(entry["links"])
		if len(links) == 0 {
			unlinked = append(unlinked, name)
		}
		for _, link := range links {
			if _, isSwitch := connected[link]; isSwitch {
				connected[link] = append(connected[link], name)
			}
		}
	}
	return switches, connected, unlinked
}

func switchLines(nodes, infrastructure map[string]any, name string, connected []string) []string {
	header := "\n[" + name + "]"
	entry, _ := infrastructure[name].(map[string]any)
	properties, _ := entry["properties"].(map[string]any)
	if cidr := pyText(properties["cidr"]); properties["cidr"] != nil && cidr != "" {
		header += " (" + cidr + ")"
	}
	node, _ := nodes[name].(map[string]any)
	if description, _ := node["description"].(string); description != "" {
		header += " - " + description
	}
	lines := []string{header}
	if len(connected) == 0 {
		return append(lines, "  (no compute nodes connected)")
	}
	for i, vm := range connected {
		connector := "├── "
		if i == len(connected)-1 {
			connector = "└── "
		}
		lines = append(lines, "  "+connector+vm+services(nodes[vm]))
	}
	return lines
}

func services(value any) string {
	node, _ := value.(map[string]any)
	var names []string
	for _, raw := range listValues(node["services"]) {
		service, _ := raw.(map[string]any)
		if name, _ := service[termName].(string); name != "" {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	return "  [" + strings.Join(names, ", ") + "]"
}

func dependencyLines(view scenarioView) []string {
	names, infrastructure := view.entries(termInfrastructure)
	var lines []string
	for _, name := range names {
		entry, _ := infrastructure[name].(map[string]any)
		dependencies := textList(entry["dependencies"])
		if len(dependencies) == 0 {
			continue
		}
		if len(lines) == 0 {
			lines = append(lines, "\n--- Dependencies ---")
		}
		for _, dependency := range dependencies {
			lines = append(lines, "  "+name+" --> "+dependency)
		}
	}
	return lines
}
