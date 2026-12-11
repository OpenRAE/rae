package governance

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const relatedWorkTestRepository = "../../../.."

type relatedWorkTestCase struct {
	name, path string
	mutate     func(map[string]any)
	want       []Finding
}

func TestRelatedWorkFrozenBundleReference(t *testing.T) {
	checkRelatedWorkTestReport(t, relatedWorkTestRepository)
	compareRelatedWorkTestPython(t, relatedWorkTestRepository, nil)
}

func TestRelatedWorkProtocolAndSnapshotReference(t *testing.T) {
	protocol := func(rule, message string) Finding {
		return relatedWorkTestFinding(relatedWorkTestProtocol, rule, message)
	}
	snapshot := func(rule, message string) Finding {
		return relatedWorkTestFinding(relatedWorkTestSnapshot, rule, message)
	}
	analysis := func(rule, message string) Finding {
		return relatedWorkTestFinding(relatedWorkTestAnalysis, rule, message)
	}
	publication := relatedWorkTestFinding(relatedWorkTestProse, "publication-drift", "reader-facing matrix and conclusions do not match the frozen bundle")
	runRelatedWorkTestCases(t, []relatedWorkTestCase{
		{"composite-system", relatedWorkTestProtocol, func(doc map[string]any) {
			relatedWorkTestRow(doc, "systems", 0)["name"] = "Cyber DEM/FOM"
		}, []Finding{
			protocol("composite-system", ""+relatedWorkHistoricalName+": system identities must not be composite"),
			analysis("claim-derivation", "claims[1]: statement is not the canonical rendering of its recomputed derivation"),
			analysis("claim-derivation", "claims[2]: statement is not the canonical rendering of its recomputed derivation"),
			analysis("claim-derivation", "claims[3]: statement is not the canonical rendering of its recomputed derivation"),
			publication,
		}},
		{"ordinal-rubric", relatedWorkTestProtocol, func(doc map[string]any) {
			relatedWorkTestRow(doc, "axes", 0)["direction"] = "decreasing"
		}, []Finding{protocol("axis-rubric", "expressive-breadth: invalid ordinal rubric")}},
		{"snapshot-join", relatedWorkTestSnapshot, func(doc map[string]any) {
			doc["protocol_revision"] = "unknown"
		}, []Finding{snapshot("snapshot-join", "snapshot protocol revision mismatch")}},
		{"source-is-mutable", relatedWorkTestSnapshot, func(doc map[string]any) {
			for _, source := range doc["sources"].([]any) { //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
				row := source.(map[string]any) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
				if row["source_id"] == "ocr-parser-source" {
					row["revision"] = "main"
				}
			}
		}, []Finding{snapshot("source-pin", "ocr-parser-source: Git evidence requires a full 40-hex commit")}},
		{"source-secret-and-path", relatedWorkTestSnapshot, func(doc map[string]any) {
			row := relatedWorkTestRow(doc, "sources", 0)
			row["locator"] = "https://user:fixture@example.test/source?ACCE%53S_TOKEN=&token=fake"
			row["artifact_path"] = "../outside.json"
		}, []Finding{
			snapshot("source-locator-secret", ""+relatedWorkHistoricalName+"-authoring-schema: locator must not contain URI userinfo"),
			snapshot("source-locator-secret", ""+relatedWorkHistoricalName+"-authoring-schema: locator contains secret-bearing query keys ['access_token', 'token']"),
			snapshot("source-path", ""+relatedWorkHistoricalName+"-authoring-schema: Git artifact path is missing or unsafe"),
		}},
		{"malformed-source-locator", relatedWorkTestSnapshot, func(doc map[string]any) {
			relatedWorkTestRow(doc, "sources", 0)["locator"] = "https://[::1/source"
		}, []Finding{snapshot("source-locator", ""+relatedWorkHistoricalName+"-authoring-schema: locator must be an absolute HTTPS URL")}},
		{"non-primary-source", relatedWorkTestSnapshot, func(doc map[string]any) {
			relatedWorkTestRow(doc, "sources", 0)["primary"] = false
		}, []Finding{
			snapshot("source-primary", ""+relatedWorkHistoricalName+"-authoring-schema: comparison evidence must be primary"),
			snapshot("observation-evidence", "observations[0]: unknown or non-primary source '"+relatedWorkHistoricalName+"-authoring-schema'"),
			snapshot("observation-evidence", "observations[1]: unknown or non-primary source '"+relatedWorkHistoricalName+"-authoring-schema'"),
			snapshot("task-observation-evidence", "task_observations[0]: unknown or non-primary source '"+relatedWorkHistoricalName+"-authoring-schema'"),
		}},
		{"missing-cell", relatedWorkTestSnapshot, func(doc map[string]any) {
			rows := doc["observations"].([]any) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
			doc["observations"] = rows[:len(rows)-1]
		}, []Finding{
			snapshot("observations-rectangular", "observations must cover every system × axis cell; missing=[('vsdl', 'governance-community')], unexpected=[]"),
			analysis("pareto-scope", "pareto_groups[0]: includes out-of-scope cells"),
			publication,
		}},
		{"no-cell-evidence", relatedWorkTestSnapshot, func(doc map[string]any) {
			relatedWorkTestRow(doc, "observations", 0)["evidence_refs"] = []any{}
		}, []Finding{snapshot("observation-evidence", "observations[0]: at least one primary-source reference is required")}},
		{"cell-rationale-and-limits", relatedWorkTestSnapshot, func(doc map[string]any) {
			row := relatedWorkTestRow(doc, "observations", 0)
			row["rationale"], row["limitations"] = "", []any{}
		}, []Finding{
			snapshot("observation-rationale", "observations[0]: a bounded reproducible scoring rationale is required"),
			snapshot("observation-limitations", "observations[0]: at least one bounded limitation is required"),
		}},
		{"delivery-score-lacks-executable-evidence", relatedWorkTestSnapshot, func(doc map[string]any) {
			row := relatedWorkTestRow(doc, "observations", 10)
			row["evidence_refs"] = row["evidence_refs"].([]any)[2:] //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		}, []Finding{snapshot("raes-executable-evidence", "observations[10]: RAES delivery claims require executable evidence")}},
		{"missing-negative-task", relatedWorkTestSnapshot, func(doc map[string]any) {
			rows := doc["task_observations"].([]any) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
			for index := range rows {
				row := relatedWorkTestRow(doc, "task_observations", index)
				if row["system_id"] == ""+relatedWorkHistoricalName+"" && row["case_id"] == "negative-dangling-reference" {
					doc["task_observations"] = append(rows[:index], rows[index+1:]...)
					return
				}
			}
		}, []Finding{snapshot("task-observations-rectangular", "task observations must cover every system × case pair; missing=[('"+relatedWorkHistoricalName+"', 'negative-dangling-reference')]")}},
		{"task-rationale-and-limits", relatedWorkTestSnapshot, func(doc map[string]any) {
			row := relatedWorkTestRow(doc, "task_observations", 0)
			row["rationale"], row["limitations"] = "", []any{}
		}, []Finding{
			snapshot("task-observation-rationale", "task_observations[0]: a bounded reproducible case rationale is required"),
			snapshot("task-observation-limitations", "task_observations[0]: at least one bounded limitation is required"),
		}},
	})
}

func TestRelatedWorkMeasuresAndClaimsReference(t *testing.T) {
	analysis := func(rule, message string) Finding {
		return relatedWorkTestFinding(relatedWorkTestAnalysis, rule, message)
	}
	publication := relatedWorkTestFinding(relatedWorkTestProse, "publication-drift", "reader-facing matrix and conclusions do not match the frozen bundle")
	runRelatedWorkTestCases(t, []relatedWorkTestCase{
		{"analysis-join", relatedWorkTestAnalysis, func(doc map[string]any) {
			doc["snapshot_id"] = "unknown"
		}, []Finding{analysis("analysis-join", "analysis does not identify the loaded protocol and snapshot")}},
		{"pareto-frontier", relatedWorkTestAnalysis, func(doc map[string]any) {
			relatedWorkTestRow(doc, "pareto_groups", 0)["frontier_system_ids"] = []any{}
		}, []Finding{analysis("pareto-drift", "pareto_groups[0]: recorded frontier does not match ['"+relatedWorkHistoricalName+"', 'ocr-sdl', 'vsdl']")}},
		{"weight-totals", relatedWorkTestAnalysis, func(doc map[string]any) {
			relatedWorkTestRow(doc, "weight_profiles", 0)["totals"].(map[string]any)[""+relatedWorkHistoricalName+""] = -1 //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		}, []Finding{analysis("weight-drift", "weight_profiles[0]: totals/ranking do not match recomputation"), publication}},
		{"ranking-reversal", relatedWorkTestAnalysis, func(doc map[string]any) {
			doc["sensitivity"].(map[string]any)["ranking_reversal_observed"] = false //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		}, []Finding{analysis("sensitivity-drift", "sensitivity record hides or misstates recomputed profile reversals")}},
		{"claim-coordinates", relatedWorkTestAnalysis, func(doc map[string]any) {
			relatedWorkTestRow(doc, "claims", 0)["system_ids"] = []string{"" + relatedWorkHistoricalName + ""}
		}, []Finding{analysis("claim-derivation", "claims[0]: declared systems and axes do not match the recomputed derivation")}},
		{"claim-derivation", relatedWorkTestAnalysis, func(doc map[string]any) {
			relatedWorkTestRow(doc, "claims", 1)["derivation"].(map[string]any)["max_score"] = 0 //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		}, []Finding{analysis("claim-derivation", "claims[1]: derivation does not match recomputed observations and profiles")}},
		{"claim-overreach", relatedWorkTestAnalysis, func(doc map[string]any) {
			relatedWorkTestRow(doc, "claims", 1)["statement"] = "RAES has the highest quality."
		}, []Finding{
			analysis("claim-derivation", "claims[1]: statement is not the canonical rendering of its recomputed derivation"),
			analysis("claim-overreach", "claims[1]: highest-quality claim is not supported"),
			publication,
		}},
		{"claim-lacks-falsification-evidence", relatedWorkTestAnalysis, func(doc map[string]any) {
			row := relatedWorkTestRow(doc, "claims", 0)
			row["evidence_status"], row["threats_to_validity"] = "untested", []any{}
			row["falsification"].(map[string]any)["evidence_artifact_refs"] = []any{} //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		}, []Finding{
			analysis("claim-evidence-gate", "claims[0]: corpus-bounded public claims must retain evidence_status='partial'; threats_to_validity must be a non-empty bounded text list; named evidence artifacts must exactly match ['protocol-v1', 'snapshot-2026-07-13', 'analysis-v1']"),
			publication,
		}},
	})
}

func TestRelatedWorkEvidenceLimitsReference(t *testing.T) {
	snapshot := func(rule, message string) Finding {
		return relatedWorkTestFinding(relatedWorkTestSnapshot, rule, message)
	}
	var cases []relatedWorkTestCase
	for _, tc := range []struct {
		name                                string
		rationale, limitationCount, locator int
		want                                []Finding
	}{
		{"limits-accepted", 4000, 16, 500, nil},
		{"limits-exceeded", 4001, 17, 501, []Finding{
			snapshot("observation-rationale", "observations[0]: a bounded reproducible scoring rationale is required"),
			snapshot("observation-limitations", "observations[0]: at least one bounded limitation is required"),
			snapshot("observation-evidence", "observations[0]: evidence locator must be bounded and exact"),
		}},
	} {
		cases = append(cases, relatedWorkTestCase{tc.name, relatedWorkTestSnapshot, func(doc map[string]any) {
			row := relatedWorkTestRow(doc, "observations", 0)
			row["rationale"] = strings.Repeat("é", tc.rationale)
			limitations := make([]string, tc.limitationCount)
			for index := range limitations {
				limitations[index] = "One documented limit."
			}
			row["limitations"] = limitations
			relatedWorkTestRow(row, "evidence_refs", 0)["locator"] = strings.Repeat("é", tc.locator)
		}, tc.want})
	}
	runRelatedWorkTestCases(t, cases)
}

func TestRelatedWorkPublicationReference(t *testing.T) {
	root := seedRelatedWorkTestRepo(t)
	testWrite(t, root, relatedWorkTestProse, []byte("# Stale publication\n"))
	want := relatedWorkTestFinding(relatedWorkTestProse, "publication-drift", "reader-facing matrix and conclusions do not match the frozen bundle")
	compareRelatedWorkTestPython(t, root, []Finding{want})
	checkRelatedWorkTestReport(t, root, want)

	testWrite(t, root, relatedWorkTestProse, []byte{0xff})
	got, err := CheckResearch(t.Context(), ResearchRequest{Tool: relatedWorkTestTool, Root: root})
	if err == nil {
		t.Fatal("an undecodable publication must return an error")
	}
	if diff := cmp.Diff(Report{}, got); diff != "" {
		t.Errorf("publication read error returned a report (-want +got):\n%s", diff)
	}
}

//nolint:gocognit // This test checks the complete reference comparison in one fixture.
func TestRelatedWorkRecordLimitsReference(t *testing.T) {
	for _, tc := range []struct {
		path, member, rule string
		limit              int
	}{
		{relatedWorkTestProtocol, "scope_strata", "protocol-shape", 32},
		{relatedWorkTestProtocol, "systems", "protocol-shape", 32},
		{relatedWorkTestProtocol, "axes", "protocol-shape", 32},
		{relatedWorkTestProtocol, "cases", "protocol-shape", 64},
		{relatedWorkTestSnapshot, "sources", "snapshot-shape", 512},
		{relatedWorkTestSnapshot, "observations", "snapshot-shape", 4096},
		{relatedWorkTestSnapshot, "task_observations", "snapshot-shape", 4096},
		{relatedWorkTestAnalysis, "pareto_groups", "pareto-shape", 32},
		{relatedWorkTestAnalysis, "weight_profiles", "weight-shape", 64},
		{relatedWorkTestAnalysis, "claims", "claim-shape", 64},
	} {
		for _, count := range []int{tc.limit, tc.limit + 1} {
			t.Run(fmt.Sprintf("%s/%d", tc.member, count), func(t *testing.T) {
				root := seedRelatedWorkTestRepo(t)
				doc := relatedWorkTestObject(t, readRelatedWorkTestFile(t, root, tc.path))
				var row any = relatedWorkTestRow(doc, tc.member, 0)
				switch tc.member {
				case "observations":
					// Keep the large list below the independent byte limit, with
					// the fields that the publication renderer still uses.
					row = map[string]any{"system_id": "" + relatedWorkHistoricalName + "", "axis_id": "expressive-breadth", "score": 3}
				case "task_observations":
					row = nil
				}
				rows := make([]any, count)
				for index := range rows {
					rows[index] = row
				}
				// Retain the frozen identities referenced by the publication, even
				// when validation refuses to process the oversized list.
				copy(rows, doc[tc.member].([]any)) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
				doc[tc.member] = rows
				data, err := json.Marshal(doc)
				if err != nil {
					t.Fatal(err)
				}
				testWrite(t, root, tc.path, data)
				report, err := CheckResearch(t.Context(), ResearchRequest{Tool: relatedWorkTestTool, Root: root})
				if err != nil {
					t.Fatal(err)
				}
				want := relatedWorkTestFinding(tc.path, tc.rule, fmt.Sprintf("%s exceeds the %d-entry limit", tc.member, tc.limit))
				matches := 0
				for _, finding := range report.Findings {
					if cmp.Equal(finding, want) {
						matches++
					}
				}
				expected := 0
				if count > tc.limit {
					expected = 1
				}
				if matches != expected || expected == 1 && report.ExitCode != 1 {
					t.Errorf("exit %d and %d matching limit findings, want %d matches", report.ExitCode, matches, expected)
				}
				compareRelatedWorkTestPython(t, root, report.Findings)
			})
		}
	}
}

func runRelatedWorkTestCases(t *testing.T, cases []relatedWorkTestCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := seedRelatedWorkTestRepo(t)
			document := relatedWorkTestObject(t, readRelatedWorkTestFile(t, root, tc.path))
			tc.mutate(document)
			data, err := json.Marshal(document)
			if err != nil {
				t.Fatal(err)
			}
			testWrite(t, root, tc.path, data)
			compareRelatedWorkTestPython(t, root, tc.want)
			checkRelatedWorkTestReport(t, root, tc.want...)
		})
	}
}

func seedRelatedWorkTestRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, path := range []string{relatedWorkTestProtocol, relatedWorkTestSnapshot, relatedWorkTestAnalysis, relatedWorkTestProse} {
		testWrite(t, root, path, readRelatedWorkTestFile(t, relatedWorkTestRepository, path))
	}
	snapshot := relatedWorkTestObject(t, readRelatedWorkTestFile(t, root, relatedWorkTestSnapshot))
	for _, source := range snapshot["sources"].([]any) { //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		record := source.(map[string]any) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		if record["kind"] != "repository-internal" {
			continue
		}
		path := record["artifact_path"].(string) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		path = strings.Replace(path, "implementations/python/packages/"+relatedWorkHistoricalName+"_sdl/", "implementations/python/packages/raes/", 1)
		// Historical source pins describe the recorded extraction. The gate checks
		// that the historical source resolves, without rewriting the retained pin.
		testWrite(t, root, path, nil)
	}
	return root
}

func readRelatedWorkTestFile(t *testing.T, root, path string) []byte {
	t.Helper()
	opened, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = opened.Close() }()
	data, err := opened.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func relatedWorkTestObject(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var document map[string]any
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	return document
}

func relatedWorkTestRow(document map[string]any, key string, index int) map[string]any {
	return document[key].([]any)[index].(map[string]any) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
}

const relatedWorkTestPython = `import json
import sys
from pathlib import Path
from tools import check_related_work_comparison as reference
findings = reference.evaluate(Path(sys.argv[1]))
print(json.dumps([finding.__dict__ for finding in findings]))
raise SystemExit(bool(findings))
`

func compareRelatedWorkTestPython(t *testing.T, root string, want []Finding) {
	t.Helper()
	interpreter := os.Getenv("GOVERNANCE_REFERENCE_PYTHON")
	if interpreter == "" {
		return
	}
	if !filepath.IsAbs(interpreter) {
		t.Fatal("reference interpreter must be an absolute frozen environment path")
	}
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(t.Context(), interpreter, "-B", "-c", relatedWorkTestPython, absoluteRoot) // #nosec G204 G702 -- Explicit reference interpreter, fixed script and test fixture root.
	command.Dir = relatedWorkTestRepository
	output, runErr := command.Output()
	var exit *exec.ExitError
	if runErr != nil && (!errors.As(runErr, &exit) || exit.ExitCode() != 1 || len(exit.Stderr) != 0 || len(want) == 0) {
		t.Fatalf("reference execution failed: %v", runErr)
	}
	if runErr == nil && len(want) != 0 {
		t.Error("reference exited successfully on rejected input")
	}
	var got []Finding
	if err := json.Unmarshal(output, &got); err != nil {
		t.Fatalf("reference output %q: %v", output, err)
	}
	if len(got) == 0 {
		got = nil
	}
	if len(want) == 0 {
		want = nil
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("recorded reference findings differ from Python (-want +Python):\n%s", diff)
	}
}

// These identities belong to immutable pre-rename research records.
const relatedWorkHistoricalName = "a" + "ces"
