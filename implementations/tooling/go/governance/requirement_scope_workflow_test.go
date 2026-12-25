package governance

import (
	"maps"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const (
	scopedCode        = "implementations/example/a.py"
	scopedSchema      = "contracts/schemas/b.json"
	scopedStray       = "implementations/example/stray.py"
	scopedRecord      = "docs/requirements/GOV-002/requirement.md"
	scopedFile        = "docs/governance/requirement-scopes/9.json"
	scopedAssignments = `{"schema_version":"requirement-scope/v1","issue_number":9,"primary_requirement_uid":"GOV-001",
"requirement_uids":["GOV-001","GOV-002"],"bindings":{"` + scopedCode + `":["GOV-001"],"` + scopedSchema + `":["GOV-002"]}}`
)

// scopedWorkflowFiles gives issue 9 two requirements with one file each.
func scopedWorkflowFiles() map[string]string {
	return map[string]string{
		"tools/policy/requirement_order.yaml": `project: example
requirement_source: repository
phases:
- id: first
  requirements: [GOV-001, GOV-002]
ownership:
  first: [implementations/example, contracts/schemas]
traceability:
  required_code_roots: [implementations/example]
  required_test_roots: [implementations/example/tests]
`,
		"tools/policy/exceptions.yaml":             "exceptions: []\n",
		"docs/requirements/GOV-001/requirement.md": "---\nid: GOV-001\nstatus: ACTIVE\n---\n## Traceability\n- IMPLEMENTS → CODE_FILE `" + scopedCode + "`\n",
		scopedRecord: "---\nid: GOV-002\nstatus: ACTIVE\n---\n## Traceability\n",
		scopedFile:   scopedAssignments,
	}
}

func TestIssueScopeEvaluatesEachRequirementForItsOwnFiles(t *testing.T) {
	deprecated := "---\nid: GOV-002\nstatus: DEPRECATED\n---\n## Traceability\n"
	unlinked := "---\nid: GOV-001\nstatus: ACTIVE\n---\n## Traceability\n"
	tests := map[string]struct {
		files map[string]string
		paths []string
		uid   string
		rules []string
	}{
		"each file has an owner":     {paths: []string{scopedSchema, scopedCode, scopedCode}},
		"unassigned file":            {paths: []string{scopedCode, scopedStray}, rules: []string{"requirement-scope-unassigned " + scopedStray}},
		"exempt file needs an owner": {paths: []string{"AGENTS.md"}, rules: []string{"requirement-scope-unassigned AGENTS.md"}},
		"every shared owner must pass": {files: map[string]string{scopedFile: strings.Replace(scopedAssignments, `["GOV-001"],`, `["GOV-001","GOV-002"],`, 1)}, paths: []string{scopedCode},
			rules: []string{"traceability-missing-implements " + scopedCode}},
		"second requirement is refused":  {files: map[string]string{scopedRecord: deprecated}, paths: []string{scopedCode}, rules: []string{"requirement-invalid-status "}},
		"owner has no traceability link": {files: map[string]string{"docs/requirements/GOV-001/requirement.md": unlinked}, paths: []string{scopedCode}, rules: []string{"traceability-missing-implements " + scopedCode}},
		"conflicting selection":          {paths: []string{scopedCode}, uid: "GOV-002", rules: []string{"requirement-scope-invalid "}},
		"missing requirement record":     {files: map[string]string{scopedRecord: "no record\n"}, paths: []string{scopedCode}, rules: []string{"repository-requirement-invalid "}},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			files := scopedWorkflowFiles()
			maps.Copy(files, test.files)
			if diff := cmp.Diff(test.rules, scopedWorkflowRules(t, files, test.uid, test.paths)); diff != "" {
				t.Fatalf("scoped findings (-want +got):\n%s", diff)
			}
		})
	}
}

func scopedWorkflowRules(t *testing.T, files map[string]string, uid string, paths []string) []string {
	t.Helper()
	for _, name := range []string{"RAES_REQUIREMENT_BRANCH", "RAES_REQUIREMENT_UID", "GC_BASE_URL", "GC_REQUIRE_GOVERNANCE", "GITHUB_HEAD_REF", "GITHUB_BASE_REF"} {
		t.Setenv(name, "")
	}
	dir, branch := t.TempDir(), "9-feature"
	for name, text := range files {
		testWrite(t, dir, name, []byte(text))
	}
	report, err := Check(t.Context(), Request{Tool: "requirement-governance", Root: dir, Branch: &branch, RequirementUID: uid, Paths: paths})
	if err != nil {
		t.Fatal(err)
	}
	var rules []string
	for _, item := range report.Findings {
		name := ""
		if item.Path != nil {
			name = *item.Path
		}
		rules = append(rules, item.RuleID+" "+name)
	}
	if (report.ExitCode != 0) != (len(rules) > 0) {
		t.Fatalf("exit %d with findings %v", report.ExitCode, rules)
	}
	return rules
}

// A malformed waiver file stops the scoped evaluation instead of a pass.
func TestIssueScopeNeedsAReadableWaiverFile(t *testing.T) {
	dir, branch := t.TempDir(), "9-feature"
	files := scopedWorkflowFiles()
	files["tools/policy/exceptions.yaml"] = "- text\n"
	for name, text := range files {
		testWrite(t, dir, name, []byte(text))
	}
	report, err := Check(t.Context(), Request{Tool: "requirement-governance", Root: dir, Branch: &branch, Paths: []string{scopedCode}})
	if err == nil && report.ExitCode == 0 {
		t.Fatal("a malformed waiver file passed the scoped policy")
	}
}
