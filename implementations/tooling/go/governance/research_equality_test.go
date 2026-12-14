package governance

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestResearchEvidenceEqualityPreservesIntegerPrecision(t *testing.T) {
	for _, row := range []struct {
		left, right string
		equal       bool
	}{
		{"9007199254740992", "9007199254740993", false},
		{"9007199254740993", "9007199254740992", false},
		{"9007199254740993", "9007199254740993", true},
		{"9007199254740992", "9007199254740992.0", true},
		{"9007199254740993", "9007199254740993.0", false},
		{"9007199254740993.0", "9007199254740993", false},
		{"1", "1.0", true},
		{"-0", "0.0", true},
		{"true", "1", true},
		{"[9007199254740992]", "[9007199254740993]", false},
		{`{"value":9007199254740992}`, `{"value":9007199254740993}`, false},
	} {
		t.Run(row.left+"_"+row.right, func(t *testing.T) {
			checkResearchEqualityPython(t, row.left, row.right, row.equal)
			left := researchEqualityValue(t, []byte(row.left))
			right := researchEqualityValue(t, []byte(row.right))
			if got := dslSame(left, right); got != row.equal {
				t.Fatalf("equality = %v; want %v", got, row.equal)
			}
		})
	}
}

func researchEqualityValue(t *testing.T, raw []byte) any {
	t.Helper()
	value, err := decodeJSON(raw, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func checkResearchEqualityPython(t *testing.T, left, right string, expected bool) {
	t.Helper()
	interpreter := os.Getenv("GOVERNANCE_REFERENCE_PYTHON")
	if interpreter == "" {
		return
	}
	if !filepath.IsAbs(interpreter) {
		t.Fatal("reference interpreter must be absolute")
	}
	const script = "import json,sys; print(json.loads(sys.argv[1]) == json.loads(sys.argv[2]))"
	command := exec.CommandContext(t.Context(), interpreter, "-B", "-c", script, left, right) // #nosec G204 G702 -- Explicit frozen interpreter, fixed comparison, and literal JSON test inputs.
	out, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("reference equality failed: %v: %s", err, out)
	}
	if got := strings.TrimSpace(string(out)) == "True"; got != expected {
		t.Fatalf("Python equality = %v; want %v", got, expected)
	}
}

func TestDSLStoredAggregateRejectsOneUnitDriftAboveFloatRange(t *testing.T) {
	tally := dslMeasureTally{aggregation: "count", outcomes: map[string]int{}}
	observation := newMapping()
	observation.set("observation_id", "large-observation")
	observation.set("outcome", "observed")
	observation.set("value", json.Number("9007199254740992"))
	tally.record("large-count", observation, false)
	want := tally.result("large-count")
	raw, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	stored := object(researchEqualityValue(t, raw))
	study := &dslStudy{}
	site := dslFindingSite{study: study, path: languageEvaluationTestAnalysis}
	site.compareAnalysisRows([]any{stored}, map[string]map[string]any{"large-count": want}, "measure")
	if len(study.findings) != 0 {
		t.Fatalf("matching aggregate refused: %v", study.findings)
	}
	stored.set("numerator", json.Number("9007199254740993"))
	stored.set("value", json.Number("9007199254740993"))
	site.compareAnalysisRows([]any{stored}, map[string]map[string]any{"large-count": want}, "measure")
	if len(study.findings) != 1 || study.findings[0].RuleID != "dsl-evaluation-analysis-measure-drift" {
		t.Fatalf("one-unit aggregate drift escaped validation: %v", study.findings)
	}
}

func TestDSLCountAggregationPreservesLargeIntegerInputs(t *testing.T) {
	for _, row := range []struct {
		values []string
		want   string
	}{
		{[]string{"9007199254740993"}, "9007199254740993"},
		{[]string{"9007199254740992", "1"}, "9007199254740993"},
		{[]string{"9007199254740993", "-9007199254740992"}, "1"},
		{[]string{"1" + strings.Repeat("0", 400), "1"}, "1" + strings.Repeat("0", 399) + "1"},
	} {
		t.Run(row.want, func(t *testing.T) {
			tally := dslMeasureTally{aggregation: "count", outcomes: map[string]int{}}
			for _, value := range row.values {
				observation := newMapping()
				observation.set("observation_id", "large-observation")
				observation.set("value", json.Number(value))
				tally.record("large-count", observation, false)
			}
			if tally.err != nil {
				t.Fatal(tally.err)
			}
			result := tally.result("large-count")
			if !dslMatches(json.Number(row.want), result["value"]) || !dslMatches(json.Number(row.want), result["numerator"]) {
				t.Fatalf("aggregate = %v; want %s", result, row.want)
			}
		})
	}
}
