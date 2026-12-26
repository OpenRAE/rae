package governance

import (
	"slices"
	"testing"
)

// The live policy gives each phase its own delivery paths. It refuses the
// paths of another requirement or component.
func TestRequirementPhasesOwnOnlyTheirPaths(t *testing.T) {
	r, err := openRepository(checkoutRoot)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.root.Close() })
	policy, err := loadRequirementPolicy(r)
	if err != nil {
		t.Fatal(err)
	}
	const (
		episodeFixture = "contracts/fixtures/sdl/participant-episode-policy-v1/valid/analyst-shift-episode.yaml"
		controlGuide   = "docs/public/participant-control.md"
		backendStubs   = "implementations/go/backend/stub/backend_terms.go"
		identityRecord = "docs/requirements/GOV-941/requirement.md"
		otherStudy     = "docs/research/unrelated-study/results.md"
	)
	for _, tc := range []struct {
		uid, phase     string
		owned, foreign []string
	}{
		{
			uid: "SEM-218", phase: "software-requirement-semantics",
			owned: []string{
				"docs/requirements/DSL-132/requirement.md", "docs/requirements/DSL-137/requirement.md",
				"docs/decisions/adrs/adr-048-datastore-service-runtime-inventory.md", "docs/explain/sdl/issue-1207-clause-mapping.md",
				"specs/sdl/runtime-inventory.md", "contracts/schema-publication/entries/sdl-authoring-input-v1.json",
			},
			foreign: []string{identityRecord, otherStudy, backendStubs},
		},
		{
			uid: "SEM-225", phase: "materialization-provenance",
			owned: []string{
				"contracts/schemas/sdl/materialized-scenario-v1.json", "contracts/schema-publication/entries/materialized-scenario-v1.json",
				"docs/decisions/adrs/adr-066-observability-evidence-plane-separation.md", "docs/decisions/issue-1242-scenario-scope-preflight.md",
				"specs/sdl/augmentation-scope.md", "contracts/schemas/plans/backend-augmentation-scope-v1.json",
				"contracts/fixtures/plans/backend-augmentation-scope-v1/valid/reference.json",
			},
			foreign: []string{backendStubs, "contracts/schemas/concept-authority/unrelated-contract.json", identityRecord, otherStudy},
		},
		{
			uid: "DSL-120", phase: "participant-episode-policy-language",
			owned: []string{
				episodeFixture, controlGuide, "specs/concept-authority/semantic-profiles.md", "specs/formal/assurance-fulfillment.yaml",
				"docs/governance/requirement-scopes/307.json", "contracts/schemas/sdl/materialized-scenario-v1.json",
			},
			foreign: []string{
				"docs/requirements/DSL-116/requirement.md", "docs/governance/requirement-scopes/298.json",
				"docs/decisions/issue-298-tool-authoring.md", "docs/requirements/DSL-435/requirement.md", "implementations/go/cmd/raes-mcp/main.go",
			},
		},
		{uid: "DSL-121", phase: "sdl-language", foreign: []string{episodeFixture, controlGuide}},
		{
			uid: "GOV-903", phase: "semantic-migration",
			owned: []string{"implementations/go/sdl/versioned_source.go", "contracts/provenance/sdl-lineage-ledger-v2.json"},
			foreign: []string{
				"implementations/go/cmd/raes-mcp/main.go", "docs/requirements/GOV-917/requirement.md", "docs/requirements/GOV-918/requirement.md",
				"docs/requirements/GOV-922/requirement.md", "docs/requirements/RUN-311/requirement.md",
			},
		},
		{uid: "SEM-234", phase: "mixed-participant-composition", foreign: []string{"implementations/go/cmd/raes-mcp/main.go"}},
		{
			uid: "SEM-235", phase: "modular-control-semantics",
			owned:   []string{"docs/decisions/issue-1070-sem-235-architecture-preflight.md", "specs/formal/participant-semantics/ifc-profile-variability.md"},
			foreign: []string{backendStubs, "implementations/go/cmd/raes-mcp/main.go"},
		},
		{uid: "API-424", phase: "modular-control-contracts", owned: []string{"docs/migration/control-applicability-and-evaluation.md"}},
		{uid: "SEM-232", phase: "semantics-expansion", foreign: []string{backendStubs, "implementations/formal/other_proof/unchecked.thy"}},
	} {
		t.Run(tc.uid, func(t *testing.T) {
			phase, err := matchRequirementPhase(t.Context(), policy, tc.uid)
			if err != nil || phase == nil || phase.id != tc.phase {
				t.Fatalf("phase = %+v, %v, want %s", phase, err, tc.phase)
			}
			if refused := refusedPaths(policy, phase, tc.uid, slices.Concat(tc.owned, tc.foreign)); !slices.Equal(refused, tc.foreign) {
				t.Errorf("refused paths = %v, want %v", refused, tc.foreign)
			}
		})
	}
}

func refusedPaths(policy *requirementPolicy, phase *requirementPhase, uid string, changed []string) []string {
	refused := []string{}
	for _, item := range requirementOwnership(policy, phase, uid, changed) {
		refused = append(refused, *item.Path)
	}
	return refused
}
