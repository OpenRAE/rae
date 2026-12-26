package governance

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const (
	semanticFixtureNote = "docs/explain/reference/shared-semantic-integrity.md"
	semanticFixtureADR  = "docs/decisions/adrs/adr-016-semantic-layer-scope-and-coverage-model.md"
	semanticFixtureSpec = "specs/formal/objectives/README.md"
	semanticFixtureTest = "implementations/go/widget/check/objectives_test.go"
	semanticFixtureCore = "implementations/go/widget/core/core.go"
	semanticFixtureMod  = "implementations/go/go.mod"
	semanticFixtureLink = "../../explain/reference/shared-semantic-integrity.md"
	semanticFixtureHead = `# Shared Semantic Integrity

Introductory prose.

## Coverage Model

The lifecycle phases describe the evidence.
Another paragraph before the table.

| Construct family | Owning requirement(s) | Phases covered | Realizing artifacts | Status |
| --- | --- | --- | --- | --- |
`
	semanticFixtureArtifacts = "`" + semanticFixtureSpec + "`, `" + semanticFixtureTest + "`"
	semanticFixtureActive    = "| Objective windows | SEM-202 | validation, compilation, planning | " + semanticFixtureArtifacts + " | active |"
	semanticFixturePlanned   = "| Assessment semantics | SEM-206, DSL-110 | — | — | planned |"
	semanticFixtureWhere     = "row 'Objective windows' (line 12): "
	semanticFixtureSpecNeed  = " requires at least one existing non-test realizing artifact (spec/helper/code)"
	semanticFixtureTestNeed  = " requires at least one existing Go test below implementations/"
	semanticFixtureParse     = "coverage-model-parse"
)

func semanticFixtureTable(rows ...string) string {
	return semanticFixtureHead + strings.Join(rows, "\n") + "\n\n## Non-Goals\nNothing else.\n"
}

func semanticFixtureRepo(t *testing.T, body string) string {
	t.Helper()
	root := t.TempDir()
	testWrite(t, root, semanticFixtureNote, []byte(body))
	testWrite(t, root, semanticFixtureADR, []byte("See `"+semanticFixtureNote+"`.\n"))
	testWrite(t, root, semanticFixtureSpec, []byte("# Objective windows\n"))
	testWrite(t, root, semanticFixtureTest, []byte("package check\n\nimport \"testing\"\n\nfunc TestObjective(t *testing.T) { t.Error(\"\") }\n"))
	testWrite(t, root, semanticFixtureMod, []byte("module example.test/product\n"))
	return root
}

func semanticFixtureFinding(rule, path, message string) Finding {
	return Finding{RuleID: rule, Path: &path, Message: message}
}

func semanticFixtureRow(rule, message string) Finding {
	return semanticFixtureFinding(rule, semanticFixtureNote, semanticFixtureWhere+message)
}

func checkSemanticFixture(t *testing.T, root string, want ...Finding) {
	t.Helper()
	checkSemanticRequest(t, ResearchRequest{Tool: "semantic-coverage", Root: root}, want...)
}

func checkSemanticRequest(t *testing.T, request ResearchRequest, want ...Finding) {
	t.Helper()
	got, err := CheckResearch(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Findings) != 0 || len(want) != 0 {
		if diff := cmp.Diff(want, got.Findings); diff != "" {
			t.Errorf("findings (-want +got):\n%s", diff)
		}
	}
	var exit int
	if len(want) != 0 {
		exit = 1
	}
	if got.ExitCode != exit || got.Text != "" {
		t.Errorf("check output = code %d, text %q, want code %d and empty text", got.ExitCode, got.Text, exit)
	}
}

func TestSemanticCoverageNoteReference(t *testing.T) {
	good := semanticFixtureTable(semanticFixtureActive, semanticFixturePlanned)
	t.Run("well-formed", func(t *testing.T) {
		checkSemanticFixture(t, semanticFixtureRepo(t, good))
	})
	for _, tc := range []struct {
		name, before, after string
		want                []Finding
	}{
		{"section-missing", "## Coverage Model", "## Other", []Finding{
			semanticFixtureFinding(semanticFixtureParse, semanticFixtureNote, "coverage note is missing the '## Coverage Model' section"),
		}},
		{"status-unknown", "| active |", "| DONE |", []Finding{
			semanticFixtureRow("coverage-status", "unknown status 'done' (expected one of active, partial, planned)"),
		}},
		{"phase-unknown", "validation, compilation, planning", "validation, deployment", []Finding{
			semanticFixtureRow("coverage-phase", "unknown lifecycle phase 'deployment' (expected one of authoring, validation, instantiation, compilation, planning, execution, observation)"),
		}},
		{"owner-bad-uid", "SEM-202", "sem-202", []Finding{
			semanticFixtureRow("coverage-owner", "invalid requirement UID 'sem-202'"),
		}},
		{"artifact-missing", semanticFixtureSpec, "specs/formal/objectives/nope.md", []Finding{
			semanticFixtureRow("coverage-artifact-missing", "artifact path does not exist: specs/formal/objectives/nope.md"),
			semanticFixtureRow("coverage-incomplete", "status 'active'"+semanticFixtureSpecNeed),
		}},
		{"artifact-unsupported", semanticFixtureSpec, "package.toml", []Finding{
			semanticFixtureRow("coverage-artifact-unsupported", "artifact 'package.toml' looks like a path but is not under a supported root (specs/, implementations/, contracts/, docs/, tools/, examples/, Dockerfile, Makefile)"),
			semanticFixtureRow("coverage-incomplete", "status 'active'"+semanticFixtureSpecNeed),
		}},
		{"artifact-escapes-root", semanticFixtureSpec, "specs/../../escape.md", []Finding{
			semanticFixtureRow("coverage-artifact-escape", "artifact path escapes the repo root: specs/../../escape.md"),
			semanticFixtureRow("coverage-incomplete", "status 'active'"+semanticFixtureSpecNeed),
		}},
		{"active-no-artifacts", semanticFixtureArtifacts, "—", []Finding{
			semanticFixtureRow("coverage-incomplete", "status 'active'"+semanticFixtureSpecNeed),
			semanticFixtureRow("coverage-untested", "status 'active'"+semanticFixtureTestNeed),
		}},
		{"active-only-prose-artifact", semanticFixtureArtifacts, "objective window semantics live in the validator", []Finding{
			semanticFixtureRow("coverage-incomplete", "status 'active'"+semanticFixtureSpecNeed),
			semanticFixtureRow("coverage-untested", "status 'active'"+semanticFixtureTestNeed),
		}},
		{"active-no-test-artifact", semanticFixtureArtifacts, "`" + semanticFixtureSpec + "`", []Finding{
			semanticFixtureRow("coverage-untested", "status 'active'"+semanticFixtureTestNeed),
		}},
		{"active-only-test-artifact", semanticFixtureArtifacts, "`" + semanticFixtureTest + "`", []Finding{
			semanticFixtureRow("coverage-incomplete", "status 'active'"+semanticFixtureSpecNeed),
		}},
		{"planned-has-artifacts", semanticFixturePlanned, "| Assessment semantics | SEM-206 | validation | `" + semanticFixtureSpec + "` | planned |", []Finding{
			semanticFixtureFinding("coverage-planned", semanticFixtureNote, "row 'Assessment semantics' (line 13): status 'planned' must not list lifecycle phases"),
			semanticFixtureFinding("coverage-planned", semanticFixtureNote, "row 'Assessment semantics' (line 13): status 'planned' must not list realizing artifacts"),
		}},
		{"planned-has-phases", semanticFixturePlanned, "| Assessment semantics | SEM-206 | validation | — | planned |", []Finding{
			semanticFixtureFinding("coverage-planned", semanticFixtureNote, "row 'Assessment semantics' (line 13): status 'planned' must not list lifecycle phases"),
		}},
		{"partial-requires-evidence", semanticFixtureActive, "| Objective windows | SEM-202 | none | TBD | partial |", []Finding{
			semanticFixtureRow("coverage-incomplete", "status 'partial' requires at least one lifecycle phase"),
			semanticFixtureRow("coverage-incomplete", "status 'partial'"+semanticFixtureSpecNeed),
		}},
		{"partial-needs-no-test", semanticFixtureActive, "| Objective windows | SEM-202 | VALIDATION | " + semanticFixtureSpec + " | PARTIAL |", nil},
		{"family-and-owners-empty", "Objective windows | SEM-202", " | —", []Finding{
			semanticFixtureFinding("coverage-family", semanticFixtureNote, "line 12: construct family cell is empty"),
			semanticFixtureFinding("coverage-owner", semanticFixtureNote, "row '' (line 12): no owning requirement UID"),
		}},
		{"row-column-count", semanticFixturePlanned, "| Assessment semantics | SEM-206, DSL-110 | — | planned |", []Finding{
			semanticFixtureFinding(semanticFixtureParse, semanticFixtureNote, "Coverage Model row at line 13 has 4 cells, expected 5: | Assessment semantics | SEM-206, DSL-110 | — | planned |"),
		}},
		{"separator", "| --- | --- | --- | --- | --- |", "| --- | no | --- | --- | --- |", []Finding{
			semanticFixtureFinding(semanticFixtureParse, semanticFixtureNote, "Coverage Model table separator row is malformed: ['---', 'no', '---', '---', '---']"),
		}},
		{"header", " | Status |", " |", []Finding{
			semanticFixtureFinding(semanticFixtureParse, semanticFixtureNote, "Coverage Model table header must have 5 columns, found 4: ['Construct family', 'Owning requirement(s)', 'Phases covered', 'Realizing artifacts']"),
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := semanticFixtureRepo(t, strings.Replace(good, tc.before, tc.after, 1))
			checkSemanticFixture(t, root, tc.want...)
		})
	}
	t.Run("no-table", func(t *testing.T) {
		root := semanticFixtureRepo(t, "## Coverage Model\n\nNo table.\n\n## Next\n")
		checkSemanticFixture(t, root, semanticFixtureFinding(semanticFixtureParse, semanticFixtureNote,
			"coverage note's Coverage Model section has no table (need header, separator, >=1 row)"))
	})
}

func TestSemanticCoverageADRReference(t *testing.T) {
	unlinked := semanticFixtureFinding("coverage-adr-unlinked", semanticFixtureADR,
		semanticFixtureADR+" no longer references the coverage note by path ("+semanticFixtureNote+" or "+semanticFixtureLink+")")
	for _, tc := range []struct {
		name, adr string
		want      []Finding
	}{
		{"adr-absent", "", []Finding{semanticFixtureFinding("coverage-adr-missing", semanticFixtureADR,
			"ADR-016 not found at "+semanticFixtureADR+"; the coverage note must be governed by an ADR")}},
		{"adr-no-reference", "# ADR-016: Something\n\n## Status\naccepted\n", []Finding{unlinked}},
		{"adr-basename-only", "See shared-semantic-integrity.md.\n", []Finding{unlinked}},
		{"adr-relative-link", "See `" + semanticFixtureLink + "`.\n", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			testWrite(t, root, semanticFixtureNote, []byte(semanticFixtureTable(semanticFixturePlanned)))
			if tc.adr != "" {
				testWrite(t, root, semanticFixtureADR, []byte(tc.adr))
			}
			checkSemanticFixture(t, root, tc.want...)
		})
	}
	t.Run("missing-note-short-circuits-adr", func(t *testing.T) {
		checkSemanticFixture(t, t.TempDir(), semanticFixtureFinding("coverage-note-missing", semanticFixtureNote,
			"coverage note not found: "+semanticFixtureNote))
	})
}
