package verification

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

const referenceDir = "../../governance/testdata"

type referenceCatalog struct {
	Base  map[string]string `json:"Base"`
	Cases []struct {
		Name     string               `json:"Name"`
		Changes  map[string]string    `json:"Changes"`
		Findings []governance.Finding `json:"Findings"`
	} `json:"Cases"`
}

func TestFileLocalPolicyStageReference(t *testing.T) {
	python := os.Getenv("GOVERNANCE_REFERENCE_TOOLING_PYTHON")
	catalog := loadPolicyCatalog(t)
	const name = "pkg/a/check.py"
	for _, tc := range catalog.Cases {
		if tc.Name != "baseline" && tc.Name != "layer-size-import" {
			continue
		}
		t.Run(tc.Name, func(t *testing.T) {
			root := fixture(t)
			for path, contents := range catalog.Base {
				write(t, root, path, contents)
			}
			commit(t, root, "policy data")
			contents := tc.Changes[name]
			if tc.Name == "baseline" {
				contents = catalog.Base[name] + "\n# A selected comment.\n"
			}
			write(t, root, name, contents)
			want := tc.Findings
			if python != "" {
				checkFindings(t, want, pythonPolicy(t, python, root, name))
			}
			checkPolicyFindings(t, root, want)
		})
	}
}

func checkPolicyFindings(t *testing.T, root string, want []governance.Finding) {
	t.Helper()
	status := statusPassed
	if len(want) > 0 {
		status = statusFailed
	}
	got := expectStage(t, invoke(t, root, "-base-rev", "HEAD"), policyRepo, status)
	checkFindings(t, want, got.Findings)
}

func loadPolicyCatalog(t *testing.T) referenceCatalog {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(referenceDir, "repo-reference.hex"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := hex.DecodeString(strings.Join(strings.Fields(string(raw)), ""))
	if err != nil {
		t.Fatal(err)
	}
	var catalog referenceCatalog
	if err := json.Unmarshal(data, &catalog); err != nil {
		t.Fatal(err)
	}
	return catalog
}

func pythonPolicy(t *testing.T, python, root, path string) []governance.Finding {
	t.Helper()
	if !filepath.IsAbs(python) {
		t.Fatal("the reference interpreter path must be absolute")
	}
	args := map[string]any{"Request": map[string]any{
		"Tool": policyRepo, "Root": root, "Paths": []string{path}, "CheckSet": "file-local",
	}}
	input, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), python, filepath.Join(referenceDir, "reference_driver.py")) // #nosec G204 G702 -- The verified tooling environment supplies the absolute interpreter; the driver path is fixed.
	cmd.Stdin = bytes.NewReader(input)
	output, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Findings []governance.Finding `json:"findings"`
		Error    string               `json:"error"`
	}
	if err := json.Unmarshal(output, &result); err != nil || result.Error != "" {
		t.Fatalf("reference policy failed: %v %s", err, result.Error)
	}
	return result.Findings
}

func checkFindings(t *testing.T, want, got []governance.Finding) {
	t.Helper()
	if len(want) == 0 && len(got) == 0 {
		return
	}
	wanted, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	observed, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(observed, wanted) {
		t.Fatalf("findings = %s, want %s", observed, wanted)
	}
}

func TestRequirementFreePolicyUsesNativeContext(t *testing.T) {
	root := fixture(t)
	for path, contents := range loadPolicyCatalog(t).Base {
		write(t, root, path, contents)
	}
	commit(t, root, "policy data")
	t.Setenv("RAES_REQUIREMENT_UID", "")
	t.Setenv("RAES_REQUIREMENT_BRANCH", "")
	t.Setenv("GITHUB_HEAD_REF", "")
	write(t, root, "docs/change.md", "governed file\n")
	expectStage(t, invoke(t, root, "-base-rev", "HEAD"), policyRequirements, statusSkipped)

	t.Setenv("RAES_REQUIREMENT_BRANCH", "9-fixture")
	write(t, root, "docs/governance/requirement-scopes/9.json", "{}\n")
	result := invoke(t, root, "-base-rev", "HEAD")
	expectStage(t, result, policyRepo, statusPassed)
	invalid := expectStage(t, result, policyRequirements, statusFailed)
	if result.ExitCode != 1 {
		t.Errorf("invalid scope returned exit %d", result.ExitCode)
	}
	if len(invalid.Findings) != 1 || invalid.Findings[0].RuleID != "requirement-scope-invalid" {
		t.Errorf("invalid scope verdict = %+v", invalid)
	}
}

func TestCIPolicyUsesResolvedBase(t *testing.T) {
	root := ciFixture(t)
	catalog := loadPolicyCatalog(t)
	for path, contents := range catalog.Base {
		write(t, root, path, contents)
	}
	commit(t, root, "canonical policy data")
	git(t, root, "update-ref", "refs/remotes/origin/go-cutover", "HEAD")
	const name = "pkg/a/check.py"
	for _, tc := range catalog.Cases {
		if tc.Name == "layer-size-import" {
			write(t, root, name, tc.Changes[name])
		}
	}
	commit(t, root, "committed policy defect")
	got := invokeArgs(t, []string{laneVerify, "-repo-root", root})
	expectStage(t, got, "base", statusPassed)
	policy := expectStage(t, got, policyRepo, statusFailed)
	if len(policy.Findings) == 0 {
		t.Fatal("repo-policy did not evaluate the committed diff")
	}
}
