package governance

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func toolingRepository(t *testing.T, tc toolingCase) string {
	t.Helper()
	fixture := newToolingFixture(t)
	if tc.mutate != nil {
		tc.mutate(t, fixture)
	}
	if !tc.noGit {
		return fixture.write(t)
	}
	root := t.TempDir()
	for name, data := range fixture.files {
		testWrite(t, root, name, data)
	}
	return root
}

func goToolingFindings(t *testing.T, root string) []Finding {
	t.Helper()
	report, err := Check(t.Context(), Request{Tool: toolingPolicyCheck, Root: root})
	if err != nil {
		t.Fatal(err)
	}
	return report.Findings
}

// TestToolingPolicyCases drives each rule through a repository state. The
// same states run against the Python reference in the hosted parity job. Each
// case owns its temporary repository, so the cases run in parallel.
func TestToolingPolicyCases(t *testing.T) {
	t.Parallel()
	for _, tc := range toolingCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			findings := goToolingFindings(t, toolingRepository(t, tc))
			rules := []string{}
			for _, item := range findings {
				rules = append(rules, item.RuleID)
			}
			if len(tc.rules) == 0 && len(findings) != 0 {
				t.Fatalf("findings = %v, want none", findings)
			}
			for _, rule := range tc.rules {
				if !slices.Contains(rules, rule) {
					t.Errorf("rules = %v, want %s", rules, rule)
				}
			}
		})
	}
}

// TestToolingPolicyLiveParity compares the Go check with the retained Python
// check on each state. The Python-closure rules and the license evaluation stay
// with the Python gate and are removed before the comparison.
func TestToolingPolicyLiveParity(t *testing.T) {
	interpreter := os.Getenv("GOVERNANCE_REFERENCE_TOOLING_PYTHON")
	if interpreter == "" {
		t.Skip("hosted comparison requires the explicit frozen reference interpreter")
	}
	script, err := filepath.Abs(filepath.Join(checkoutRoot, "tools/check_tooling_artifact_policy.py"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range toolingCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := toolingRepository(t, tc)
			want := pythonToolingFindings(t, interpreter, script, root)
			got := goToolingFindings(t, root)
			if got == nil {
				got = []Finding{}
			}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("findings differ from the reference (-want +got):\n%s", diff)
			}
		})
	}
}

func pythonToolingFindings(t *testing.T, interpreter, script, root string) []Finding {
	t.Helper()
	command := exec.CommandContext(t.Context(), interpreter, script, "--repo-root", root, "--json") // #nosec G204 G702 -- Explicit CI-owned frozen interpreter and fixed checkout script; the root is this test's temporary fixture.
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	err := command.Run()
	if err == nil {
		return []Finding{}
	}
	if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 1 {
		t.Fatalf("reference check failed: %v %s", err, stderr.String())
	}
	var findings []Finding
	if err := json.Unmarshal(stdout.Bytes(), &findings); err != nil {
		t.Fatalf("reference output: %v %s %s", err, stdout.String(), stderr.String())
	}
	kept := []Finding{}
	for _, item := range findings {
		if !strings.HasPrefix(item.RuleID, "tooling-python-") && !strings.HasPrefix(item.RuleID, "license-") {
			kept = append(kept, item)
		}
	}
	return kept
}
