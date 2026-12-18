package governance

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestMergePolicyPortRejectsMissingProducersAndWeakenedGates(t *testing.T) {
	for _, mutation := range []string{"none", "always", "wrapped always", "missing declaration", "strict off", "missing merge event", "filtered merge event", "skipped job", "false condition", "non-event condition", "merge inequality", "false merge branch", "missing job", "foreign workflow", "app on queue", "duplicate context", "unknown key", "nonboolean queue"} {
		t.Run(mutation, func(t *testing.T) { checkMergePolicyPortCase(t, mutation) })
	}
}

func checkMergePolicyPortCase(t *testing.T, mutation string) {
	t.Helper()
	root := t.TempDir()
	check := map[string]any{"context": "verify", "workflow": ".github/workflows/ci.yml", "job": "verify"}
	rules := map[string]any{"merge_queue": true, "strict_status_checks": false, "required_checks": []any{check}}
	workflow := "on:\n  merge_group:\n    types: [checks_requested]\njobs:\n  verify:\n    runs-on: ubuntu-24.04\n"
	want := ""
	switch mutation {
	case "always":
		workflow += "    if: always()\n"
	case "wrapped always":
		workflow += "    if: ${{ always() }}\n"
	case "missing declaration":
		want = "merge-policy-shape"
	case "strict off":
		rules["merge_queue"] = false
		want = "merge-policy-strict"
	case "missing merge event":
		workflow = "on: [pull_request]\njobs: {verify: {runs-on: ubuntu-24.04}}\n"
		want = "merge-policy-merge-group"
	case "filtered merge event":
		workflow = "on: {merge_group: {branches: [dev]}}\njobs: {verify: {runs-on: ubuntu-24.04}}\n"
		want = "merge-policy-merge-group"
	case "skipped job":
		workflow += "    if: github.event_name == 'pull_request'\n"
		want = "merge-policy-merge-group"
	case "false condition", "non-event condition", "merge inequality", "false merge branch":
		conditions := map[string]string{"false condition": "false", "non-event condition": "vars.DISABLE_CHECK", "merge inequality": "github.event_name != 'merge_group'", "false merge branch": "github.event_name == 'merge_group' && false"}
		workflow += "    if: " + conditions[mutation] + "\n"
		want = "merge-policy-merge-group"
	case "missing job":
		check["job"] = "absent"
		want = "merge-policy-producer"
	case "foreign workflow":
		check["workflow"] = "tools/ci.yml"
		want = "merge-policy-producer"
	case "app on queue":
		delete(check, "workflow")
		delete(check, "job")
		check["app"] = "Example"
		want = "merge-policy-merge-group"
	case "duplicate context":
		rules["required_checks"] = []any{check, check}
		want = "merge-policy-shape"
	case "unknown key":
		check["optional"] = true
		want = "merge-policy-shape"
	case "nonboolean queue":
		rules["merge_queue"] = "yes"
		want = "merge-policy-shape"
	}
	if mutation != "missing declaration" {
		data, err := json.Marshal(map[string]any{"schema_version": 1, "branches": map[string]any{"dev": rules}})
		if err != nil {
			t.Fatal(err)
		}
		testWrite(t, root, "implementations/tooling/branch-merge-policy.json", data)
	}
	testWrite(t, root, ".github/workflows/ci.yml", []byte(workflow))
	report, err := Check(t.Context(), Request{Tool: "merge-queue-policy", Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if want == "" {
		if report.ExitCode != 0 || len(report.Findings) != 0 {
			t.Fatalf("valid producer failed: %+v", report)
		}
	} else if report.ExitCode != 1 || !slices.ContainsFunc(report.Findings, func(f Finding) bool { return f.RuleID == want }) {
		t.Fatalf("missing failure %q: %+v", want, report)
	}
	compareMergePolicyReference(t, root, report.Findings)
}

func TestMergePolicyPortRetainsBoundedJSONFailures(t *testing.T) {
	quoted := "'" + mergePolicyPath + "'"
	for _, tc := range []struct{ name, source, message string }{
		{"missing", "", "missing or unsafe repository artifact " + quoted},
		{"duplicate", `{"schema_version":1,"schema_version":1,"branches":{"main":{"merge_queue":false,"strict_status_checks":true,"required_checks":[{"context":"verify","app":"Example"}]}}}`, "duplicate JSON key 'schema_version'"},
		{"non-object", "[]", quoted + " must contain a JSON object"},
		{"invalid UTF-8", "\xff", quoted + " is not valid UTF-8"},
		{"invalid syntax", "{", quoted + " is not valid JSON (Expecting property name enclosed in double quotes at line 1 column 2)"},
		{"oversized", "{}" + strings.Repeat(" ", 65535), quoted + " exceeds the 65536-byte limit"},
		{"integer limit", `{"v":` + strings.Repeat("1", 4301) + `}`, quoted + " contains an integer beyond the digit limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if tc.source != "" {
				testWrite(t, root, mergePolicyPath, []byte(tc.source))
			}
			got, err := Check(t.Context(), Request{Tool: "merge-queue-policy", Root: root})
			if err != nil || got.ExitCode != 1 || len(got.Findings) != 1 || got.Findings[0].Message != tc.message {
				t.Fatalf("bounded loader mismatch: %+v %v, want %s", got, err, tc.message)
			}
			compareMergePolicyReference(t, root, got.Findings)
		})
	}
}

func compareMergePolicyReference(t *testing.T, root string, got []Finding) {
	t.Helper()
	interpreter := os.Getenv("GOVERNANCE_REFERENCE_TOOLING_PYTHON")
	if interpreter == "" {
		return
	}
	if !filepath.IsAbs(interpreter) {
		t.Fatal("reference interpreter must be an absolute frozen environment path")
	}
	source, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	const script = `import json, sys
from pathlib import Path
sys.path[:0] = [sys.argv[1], str(Path(sys.argv[1]) / "implementations/python/packages")]
from tools.check_merge_queue_policy import evaluate_merge_queue_policy
print(json.dumps([{"rule_id": f.rule_id, "message": f.message, "path": f.path} for f in evaluate_merge_queue_policy(Path(sys.argv[2]))]))
`
	cmd := exec.CommandContext(t.Context(), interpreter, "-c", script, source, root) // #nosec G204 G702 -- The explicitly frozen reference interpreter runs fixed local comparison code; fixture paths are arguments.
	data, err := cmd.Output()
	if err != nil {
		t.Fatal("reference merge-policy check failed", err)
	}
	var want []Finding
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatal("merge-policy findings differ from the reference:\n" + diff)
	}
}
