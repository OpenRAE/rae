package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const catalogFactsOperation = "catalog-facts"
const runtimeReferenceFactsOperation = "runtime-reference-facts"

type catalogTestField struct {
	Name       string `json:"name"`
	Required   bool   `json:"required"`
	HasDefault bool   `json:"has_default"`
	Default    any    `json:"default"`
	Identity   string `json:"identity"`
	Kind       string `json:"kind"`
}

func TestSDLCatalogObserverFieldAndPhaseFacts(t *testing.T) {
	t.Parallel()
	var facts struct {
		Fields          []catalogTestField           `json:"fields"`
		MappingSections []string                     `json:"mapping_sections"`
		ModuleSections  []string                     `json:"module_sections"`
		PhaseFields     map[string]map[string]string `json:"phase_fields"`
	}
	catalogTestObservation(t, catalogFactsOperation, &facts)
	if len(facts.Fields) != 49 || len(facts.MappingSections) != 37 || len(facts.ModuleSections) != 37 {
		t.Errorf("unexpected SDL model size: %d fields, %d map sections, %d module map sections", len(facts.Fields), len(facts.MappingSections), len(facts.ModuleSections))
	}
	catalogTestCheckFields(t, facts.Fields)
	for _, sections := range [][]string{facts.MappingSections, facts.ModuleSections} {
		if !slices.Contains(sections, "nodes") || !slices.Contains(sections, "behavior_specifications") || slices.Contains(sections, "imports") {
			t.Errorf("incorrect map sections: %v", sections)
		}
	}
	for _, expected := range []struct{ phase, field, status string }{
		{"normalized", "name", "required"}, {"normalized", "realization", "optional"}, {"expanded", "name", "required"},
		{"expanded", "realization", "forbidden"}, {"expanded", "expansion_provenance", "optional"},
		{"instantiated", "variables", "forbidden"}, {"instantiated", "instantiation_provenance", "required"},
		{"materialized", "realization", "forbidden"}, {"materialized", "materialization_provenance", "required"},
	} {
		status, ok := facts.PhaseFields[expected.phase][expected.field]
		if !ok || status != expected.status {
			t.Errorf("%s.%s phase status %q, want %q", expected.phase, expected.field, status, expected.status)
		}
	}
}

func catalogTestCheckFields(t *testing.T, fields []catalogTestField) {
	t.Helper()
	byName := make(map[string]catalogTestField, len(fields))
	for _, field := range fields {
		if _, present := byName[field.Name]; present {
			t.Errorf("duplicate field %q", field.Name)
		}
		byName[field.Name] = field
	}
	for _, expected := range []catalogTestField{
		{Name: "name", Required: true, Identity: "scenario_name", Kind: "metadata"},
		{Name: "version", HasDefault: true, Default: "*", Identity: "none", Kind: "metadata"},
		{Name: "description", HasDefault: true, Default: "", Identity: "none", Kind: "metadata"},
		{Name: "semantic_revision", HasDefault: true, Identity: "none", Kind: "metadata"},
		{Name: "module", HasDefault: true, Identity: "module.id", Kind: "composition"},
		{Name: "imports", HasDefault: true, Default: []any{}, Identity: "namespace", Kind: "composition"},
		{Name: "nodes", HasDefault: true, Default: map[string]any{}, Identity: "map_key", Kind: "section"},
		{Name: "forwarding_agents", HasDefault: true, Default: []any{}, Identity: "forwarding_agent_id", Kind: "section"},
	} {
		if diff := cmp.Diff(expected, byName[expected.Name]); diff != "" {
			t.Errorf("%s field facts (-reference +observer):\n%s", expected.Name, diff)
		}
	}
}

type catalogTestEdge struct {
	Source  string `json:"source"`
	Target  string `json:"target"`
	Phase   string `json:"phase"`
	Owner   string `json:"owner"`
	Failure string `json:"failure"`
}

func TestSDLCatalogObserverRuntimeReferenceFacts(t *testing.T) {
	t.Parallel()
	var facts struct {
		RuntimeFamilies   []lineageFamilyFixture `json:"runtime_families"`
		ReferenceEdges    []catalogTestEdge      `json:"reference_edges"`
		CompletionDomains map[string][]string    `json:"completion_domains"`
	}
	catalogTestObservation(t, runtimeReferenceFactsOperation, &facts)
	data := claimObserverFixture(t, "implementations/go/internal/contract/sdlrules/testdata/runtime-inventory.json")
	var reference struct {
		Collections []lineageFamilyFixture `json:"Collections"`
	}
	if err := json.Unmarshal(data, &reference); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(lineageFamilyArrays(reference.Collections), facts.RuntimeFamilies); diff != "" {
		t.Errorf("runtime families (-reference +observer):\n%s", diff)
	}
	catalogTestCheckEdges(t, facts.ReferenceEdges)
	for source, targets := range facts.CompletionDomains {
		if strings.HasPrefix(source, "nodes.") && strings.Contains(source, "features") && slices.Contains(targets, "features") {
			return
		}
	}
	t.Error("no features completion domain for node feature references")
}

func catalogTestCheckEdges(t *testing.T, edges []catalogTestEdge) {
	t.Helper()
	if len(edges) != 249 {
		t.Errorf("got %d reference edges, want 249", len(edges))
	}
	bySource := make(map[string]catalogTestEdge, len(edges))
	for _, edge := range edges {
		if _, present := bySource[edge.Source]; present {
			t.Errorf("duplicate reference edge %q", edge.Source)
		}
		bySource[edge.Source] = edge
	}
	for _, expected := range []catalogTestEdge{
		{"nodes.*.guest_wall_clock.clock_ref", "clocks", "semantic validation", "../formal/time-model/README.md#guest-wall-clock-binding", "fatal dangling or unavailable at boot"},
		{"nodes.*.guest_wall_clock.mapping_ref", "time_domain_mappings", "semantic validation", "../formal/time-model/README.md#guest-wall-clock-binding", "fatal dangling, incompatible endpoints, or conflicting mappings for one clock"},
		{"nodes.*.features[]", "features", "semantic validation", "#5-cross-section-reference-edge-catalog", "fatal dangling or ambiguous"},
		{"action_contracts.*.interactions.*.related_actions[]", "action_contracts", "semantic validation", "participant-semantics/README.md", "fatal dangling or ambiguous"},
		{"behavior_specifications.*.participant_inject_deliveries.*.occurrence.event_ref", "events", "semantic validation", "participant-semantics/README.md", "fatal dangling or not containing the bound inject"},
		{"outcome_interpretation_rules.*.source_bindings.*.ref", "action_contracts,objectives,workflows", "semantic validation", "participant-semantics/README.md", "fatal dangling for sdl-bound layers"},
	} {
		got := bySource[expected.Source]
		if strings.Contains(got.Owner, expected.Owner) {
			got.Owner = expected.Owner
		}
		if diff := cmp.Diff(expected, got); diff != "" {
			t.Errorf("%s reference edge (-reference +observer):\n%s", expected.Source, diff)
		}
	}
	for _, path := range []string{"outcome_interpretation_rules.*.source_ref", "outcome_interpretation_rules.*.target_ref", "action_contracts.*.interactions.*.related_action_ref"} {
		if _, present := bySource[path]; present {
			t.Errorf("stale model path %q still appears in the reference edges", path)
		}
	}
}

func catalogTestObservation(t *testing.T, operation string, result any) {
	t.Helper()
	response := runCompletenessObservation(t, operation, map[string]any{})
	if response.Result == nil {
		t.Fatalf("expected %s result, got %+v", operation, response)
	}
	data, err := json.Marshal(response.Result)
	if err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(result); err != nil {
		t.Fatal(err)
	}
}

func TestSDLCatalogObserverRejectsFactOverrides(t *testing.T) {
	t.Parallel()
	for _, operation := range []string{catalogFactsOperation, runtimeReferenceFactsOperation} {
		t.Run(operation, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			request := fmt.Sprintf(`{"version":1,"operation":%q,"input":{"fields":[]}}`, operation)
			code := run(t.Context(), strings.NewReader(request), &stdout, &stderr)
			if code != 2 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "empty input") {
				t.Errorf("fact override: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
			}
		})
	}
}
