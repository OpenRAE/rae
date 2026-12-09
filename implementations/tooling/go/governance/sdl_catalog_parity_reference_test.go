package governance

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const (
	catalogParityTestTool  = "sdl-catalog-parity"
	catalogTestSections    = "specs/sdl/sections.md"
	catalogTestReferences  = "specs/sdl/references.md"
	catalogTestRuntime     = "specs/sdl/runtime-inventory.md"
	catalogTestDiagnostics = "specs/sdl/diagnostics.md"
	catalogTestPhases      = "specs/formal/sdl-phases/README.md"
	catalogTestSchema      = "contracts/schemas/sdl/sdl-authoring-input-v1.json"
)

func catalogParityTestAuthorities() []string {
	return []string{
		catalogTestSections,
		catalogTestReferences,
		catalogTestRuntime,
		"specs/sdl/document-model.md",
		"specs/sdl/variables-and-instantiation.md",
		catalogTestDiagnostics,
		catalogTestPhases,
		catalogTestSchema,
	}
}

func TestSDLCatalogParityMissingAuthorities(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	var want []Finding
	for _, path := range catalogParityTestAuthorities() {
		want = append(want, Finding{
			RuleID:  "sdl-catalog-missing",
			Path:    &path,
			Message: "required catalog authority is missing: " + path,
		})
	}
	catalogParityCheckReport(t, ResearchRequest{Tool: catalogParityTestTool, Root: root}, want...)
}

func TestSDLCatalogParityRepositoryRegressions(t *testing.T) {
	t.Parallel()
	request := catalogParityNativeRequest(t)
	root := request.Root
	t.Run("accepted", func(t *testing.T) { catalogParityCheckReport(t, request) })
	for _, tc := range catalogParityRegressions() {
		t.Run(tc.name, func(t *testing.T) {
			original := catalogParityRead(t, root, tc.path)
			updated := strings.Replace(original, tc.before, tc.after, 1)
			if updated == original {
				t.Fatal("the fixture does not contain the reference regression input")
			}
			testWrite(t, root, tc.path, []byte(updated))
			t.Cleanup(func() { testWrite(t, root, tc.path, []byte(original)) })
			catalogParityCheckReport(t, request, tc.want...)
		})
	}
}

type catalogRegression struct {
	name, path, before, after string
	want                      []Finding
}

func catalogParityRegressions() []catalogRegression {
	return []catalogRegression{
		{"field-set", catalogTestSections, "| `behavior_specifications` |", "| `behavior_profiles` |", []Finding{
			catalogParityFinding(catalogTestSections, "field-set", "field sets differ: catalog-only=['behavior_profiles'], model-only=['behavior_specifications'], schema-only=[], model-only-vs-schema=[]"),
			catalogParityFinding(catalogTestSections, "map-set", "map fields differ from mapping registry: ['behavior_profiles', 'behavior_specifications']"),
			catalogModuleMapsFinding(),
			catalogParityFinding(catalogTestSections, "reference-coverage", "reference source section 'behavior_specifications' is not marked catalogued"),
			catalogParityFinding(catalogTestReferences, "reference-coverage", "'behavior_profiles' is marked catalogued but has no edge row"),
		}},
		{"mapped-field-shape", catalogTestSections, "| `nodes` | section | map |", "| `nodes` | section | list |", []Finding{
			catalogParityFinding(catalogTestSections, "field-shape", "'nodes' is map, catalog says list"),
			catalogParityFinding(catalogTestSections, "map-set", "map fields differ from mapping registry: ['nodes']"),
			catalogModuleMapsFinding(), catalogSummaryFinding(36, 2),
		}},
		{"scalar-field-shape", catalogTestSections, "| `version` | metadata | scalar |", "| `version` | metadata | map |", []Finding{
			catalogParityFinding(catalogTestSections, "field-shape", "'version' is scalar, catalog says map"),
			catalogParityFinding(catalogTestSections, "map-set", "map fields differ from mapping registry: ['version']"), catalogSummaryFinding(38, 1),
		}},
		{"nullable-scalar-shape", catalogTestSections, "| `semantic_revision` | metadata | scalar |", "| `semantic_revision` | metadata | mapping |", []Finding{
			catalogParityFinding(catalogTestSections, "field-shape", "'semantic_revision' is scalar, catalog says mapping"),
		}},
		{"field-default", catalogTestSections, "optional; default `*`", "required", []Finding{
			catalogParityFinding(catalogTestSections, "field-default", "'version' is optional; default `*`, catalog says required"),
		}},
		{"summary", catalogTestSections, "sections=42", "sections=40", []Finding{catalogSummaryFinding(37, 1)}},
		{"lifecycle", catalogTestSections, "| `realization` | composition | mapping | normalized |", "| `realization` | composition | mapping | normalized, expanded |", []Finding{
			catalogParityFinding(catalogTestSections, "lifecycle", "'realization' lifecycle is ('normalized',), catalog says ('normalized', 'expanded')"),
		}},
		{"phase-membership", catalogTestPhases, "| `realization` | optional | forbidden | forbidden |", "| `realization` | optional | optional | forbidden |", []Finding{
			catalogParityFinding(catalogTestPhases, "phase-membership", "'realization' phase membership is ('optional', 'forbidden', 'forbidden', 'forbidden'), catalog says ('optional', 'optional', 'forbidden', 'forbidden')"),
		}},
		{"phase-transfer", catalogTestPhases, "`expansion_provenance.realization_designations` and later `instantiation_provenance.realization_designations`", "`expansion_provenance.realization_designations`", []Finding{
			catalogParityFinding(catalogTestPhases, "phase-transfer", "realization transfer omits portable designation paths: ['instantiation_provenance.realization_designations']"),
		}},
		{"field-identity", catalogTestSections, "| `map_key` | catalogued |", "| `node_id` | catalogued |", []Finding{
			catalogParityFinding(catalogTestSections, "field-identity", "'nodes' identity is 'map_key', catalog says 'node_id'"),
		}},
		{"completion-domain", catalogTestReferences, "| `behavior_specifications.*.authority_scope_refs[]` | `eligible:authority_scope` |", "| `behavior_specifications.*.authority_scope_refs[]` | `targetable` |", []Finding{
			catalogReferenceRowsFinding("'behavior_specifications.*.authority_scope_refs[]'"),
			catalogParityFinding(catalogTestReferences, "reference-domain", "('behavior_specifications', 'authority_scope_refs') expects domain 'eligible:authority_scope', catalog says ['derived:source-state-scope', 'targetable']"),
			catalogBehaviorEdgeFinding("behavior_specifications.*.authority_scope_refs[]"),
		}},
		{"non-completion-domain", catalogTestReferences, "| `action_contracts.*.interactions.*.related_actions[]` | `action_contracts` |", "| `action_contracts.*.interactions.*.related_actions[]` | `any` |", []Finding{
			catalogReferenceRowsFinding("'action_contracts.*.interactions.*.related_actions[]'"),
		}},
		{"edge-phase", catalogTestReferences, "| `features` | semantic validation |", "| `features` | |", []Finding{catalogReferenceRowsFinding("'nodes.*.features[]'")}},
		{"edge-failure", catalogTestReferences, "| fatal dangling or ambiguous | [reference rules](#5-cross-section-reference-edge-catalog) |", "| | [reference rules](#5-cross-section-reference-edge-catalog) |", []Finding{
			catalogReferenceRowsFinding("'nodes.*.features[]'"),
		}},
		{"missing-behavior-edge", catalogTestReferences, "| `behavior_specifications.*.participant_refs[]` |", "| `behavior_profiles.*.participant_refs[]` |", []Finding{
			catalogReferenceRowsFinding("'behavior_profiles.*.participant_refs[]', 'behavior_specifications.*.participant_refs[]'"),
			catalogReferencePathFinding("behavior_profiles.*.participant_refs[]"), catalogBehaviorEdgeFinding("behavior_specifications.*.participant_refs[]"),
			catalogParityFinding(catalogTestSections, "reference-coverage", "reference source section 'behavior_profiles' is not marked catalogued"),
		}},
		{"invalid-edge-path", catalogTestReferences, "| `features.*.dependencies[]` |", "| `features.*.dependency_refs[]` |", []Finding{
			catalogReferenceRowsFinding("'features.*.dependencies[]', 'features.*.dependency_refs[]'"),
			catalogParityFinding(catalogTestReferences, "reference-domain", "('features', 'dependencies') expects domain 'features', catalog says None"),
			catalogReferencePathFinding("features.*.dependency_refs[]"),
		}},
		{"nonnormative-reference-owner", catalogTestReferences, "[reference rules](#5-cross-section-reference-edge-catalog)", "[implementation](../../implementations/python/packages/raes/scenario.py)", []Finding{
			catalogParityFinding(catalogTestReferences, "reference-owner", "'nodes.*.features[]' has no normative prose/ADR owner"),
			catalogParityFinding(catalogTestReferences, "link-target", "internal Markdown target at line 303 does not exist: ../../implementations/python/packages/raes/scenario.py"),
		}},
		{"missing-link", catalogTestSections, "[README](README.md)", "[README](missing-authority.md)", []Finding{
			catalogParityFinding(catalogTestSections, "link-target", "internal Markdown target at line 8 does not exist: missing-authority.md"),
		}},
		{"normative-diagnostics", catalogTestDiagnostics, "An **error** is fatal:", "An **error** (`SDLParseError`) is fatal:", []Finding{
			catalogParityFinding(catalogTestDiagnostics, "normative-layer", "implementation-specific diagnostic term at line 42 is not marked non-normative"),
		}},
		{"runtime-child-identity", catalogTestRuntime, "zones:zone_id/rrsets:rrset_id", "zones:zone_id/records:record_id", []Finding{
			catalogParityFinding(catalogTestRuntime, "runtime-family", "runtime-family catalog differs for: ['dns-services']"),
		}},
	}
}

func catalogParityFinding(path, rule, message string) Finding {
	return Finding{RuleID: "sdl-catalog-" + rule, Path: &path, Message: message}
}

func catalogSummaryFinding(maps, lists int) Finding {
	message := fmt.Sprintf("checked summary is absent or stale; expected {'top': 49, 'meta': 7, 'sections': 42, 'maps': %d, 'lists': %d}", maps, lists)
	return catalogParityFinding(catalogTestSections, "summary", message)
}

func catalogModuleMapsFinding() Finding {
	return catalogParityFinding(catalogTestSections, "module-map-set", "module export maps are not a subset of catalogued maps")
}

func catalogReferenceRowsFinding(sources string) Finding {
	return catalogParityFinding(catalogTestReferences, "reference-row", "reference-edge contract differs for: ["+sources+"]")
}

func catalogBehaviorEdgeFinding(source string) Finding {
	return catalogParityFinding(catalogTestReferences, "behavior-edge", source+" must match its behavior reference contract")
}

func catalogReferencePathFinding(source string) Finding {
	return catalogParityFinding(catalogTestReferences, "reference-path", "'"+source+"' does not traverse the typed SDL model")
}

func catalogParityCheckReport(t *testing.T, request ResearchRequest, want ...Finding) {
	t.Helper()
	got, err := CheckResearch(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	var expectedCode int
	if len(want) != 0 {
		expectedCode = 1
	}
	if got.ExitCode != expectedCode {
		t.Errorf("catalog parity exit code %d, want %d", got.ExitCode, expectedCode)
	}
	if !slices.EqualFunc(want, got.Findings, func(a, b Finding) bool { return cmp.Equal(a, b) }) {
		t.Errorf("catalog findings (-reference +Go):\n%s", cmp.Diff(want, got.Findings))
	}
}
