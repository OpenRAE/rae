package conformance

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/google/go-cmp/cmp"
)

// Source: test_issue_222_conformance_cli.py::test_processor_cli_uses_same_result_and_exit_status_in_both_formats.
func TestTextReportStatesTheProcessorResult(t *testing.T) {
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	report, _ := processorReport(t, ReferenceProcessor(testVersion), nil, nil)
	text, err := checker.EncodeText(report)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(text, "\n")
	if lines[0] != "processor conformance: passed" || !strings.HasPrefix(lines[1], "requested: ") || lines[2] != "native conformance: false" {
		t.Fatalf("header = %q", lines[:3])
	}
	if !strings.Contains(text, "producer version: ") || !strings.Contains(text, "\npassed: ") {
		t.Fatalf("text = %s", text)
	}
}

// Source: test_issue_222_conformance_cli.py::test_backend_text_and_json_agree_on_missing_corpus.
func TestTextReportListsEachDiagnosticOfAFailedSuite(t *testing.T) {
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	report, err := checker.CheckFixtures(Fixtures{Profile: "orchestration-evaluation", Fixtures: fstest.MapFS{}})
	if err != nil {
		t.Fatal(err)
	}
	text, err := checker.EncodeText(report)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(text, "backend conformance: failed\n") || !strings.Contains(text, "achieved: none") {
		t.Fatalf("text = %.300s", text)
	}
	for _, finding := range report.Diagnostics {
		if !strings.Contains(text, finding.Code+": ") {
			t.Errorf("text does not list %s", finding.Code)
		}
	}
	for _, item := range report.Cases {
		for _, finding := range item.Diagnostics {
			if !strings.Contains(text, "  "+finding.Code+": ") {
				t.Errorf("text does not list case diagnostic %s", finding.Code)
			}
		}
	}
}

// TestTextCaseLinesShowOptionalFacts covers each optional case line.
func TestTextCaseLinesShowOptionalFacts(t *testing.T) {
	record := map[string]any{
		"outcome": "passed", "contract_name": "c", "name": "n", "execution_basis": "fixture-only",
		"diagnostics":   []any{map[string]any{"code": "x.code", "message": "line\nbreak"}},
		"evidence_refs": []any{"e1"}, "cleanup_verified": true, "residual_state": []any{"r1", "r2"}, "validation_strength": "semantic",
	}
	want := []string{
		"passed: c/n (fixture-only)",
		`  x.code: line\nbreak`,
		"  evidence: ['e1']",
		"  cleanup verified: true",
		"  residual state: r1",
		"  residual state: r2",
		"  validation strength: semantic",
	}
	if diff := cmp.Diff(want, textCase(record)); diff != "" {
		t.Fatal(diff)
	}
	bare := map[string]any{"outcome": "failed", "contract_name": "c", "name": "n", "execution_basis": "b", "cleanup_verified": nil, "validation_strength": ""}
	if diff := cmp.Diff([]string{"failed: c/n (b)"}, textCase(bare)); diff != "" {
		t.Fatal(diff)
	}
}

// TestSafeTextEscapesTerminalControls keeps untrusted text inert.
func TestSafeTextEscapesTerminalControls(t *testing.T) {
	for value, want := range map[any]string{
		"a\x1b[31m" + string(rune(0xe9)) + "\"": "a\\u001b[31m\\u00" + "e9\\\"",
		"plain":                                 "plain",
		true:                                    "True",
	} {
		if got := safeText(value); got != want {
			t.Errorf("safeText(%q) = %q, want %q", value, got, want)
		}
	}
	header := textHeader(map[string]any{"subject_kind": "backend", "passed": false, "native_conformance": true}, map[string]any{"achieved_profile": "p"})
	if header[0] != "backend conformance: failed" || header[1] != "requested: None; achieved: p" || header[2] != "native conformance: true" {
		t.Fatalf("header = %q", header[:3])
	}
}
