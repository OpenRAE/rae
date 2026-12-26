package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const languageEvaluationCLITool = "dsl-language-evaluation"
const languageEvaluationCLIManifest = "docs/research/dsl-language-evaluation/bundle-manifest.json"
const languageEvaluationCLIInvalid = "dsl-evaluation-bundle-invalid"

func TestDSLLanguageEvaluationCLIReference(t *testing.T) {
	repoRoot, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	missingRoot, duplicateRoot := t.TempDir(), t.TempDir()
	semanticCLISeed(t, duplicateRoot, languageEvaluationCLIManifest, `{"revision":1,"revision":2}`)
	semanticCLISeed(t, missingRoot, "tools/policy/exceptions.yaml", "exceptions:\n  - rule_id: "+languageEvaluationCLIInvalid+"\n")
	t.Setenv("PATH", t.TempDir())
	for _, tc := range []struct{ name, root, message string }{
		{"accepted", repoRoot, ""},
		{"missing-manifest", missingRoot, "missing or unsafe repository artifact '" + languageEvaluationCLIManifest + "'"},
		{"duplicate-key", duplicateRoot, "duplicate JSON key 'revision'"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, option := range []string{"", "--json"} {
				checkLanguageEvaluationCLI(t, tc.root, option, tc.message)
			}
		})
	}
}

func languageEvaluationCLIArgs(args []string, option string) []string {
	if option != "" {
		args = append(args, option)
	}
	return args
}

func compareLanguageEvaluationCLIJSON(t *testing.T, data []byte, want []map[string]any) {
	t.Helper()
	var findings []map[string]any
	if err := json.Unmarshal(data, &findings); err != nil {
		t.Errorf("decode JSON findings from %q: %v", data, err)
		return
	}
	if diff := cmp.Diff(want, findings); diff != "" {
		t.Errorf("findings (-want +got):\n%s", diff)
	}
}

func checkLanguageEvaluationCLI(t *testing.T, root, option, message string) {
	t.Helper()
	wantCode, wantText := 0, ""
	wantFindings := []map[string]any{}
	if message != "" {
		wantCode = 1
		wantText = "[" + languageEvaluationCLIInvalid + "] " + languageEvaluationCLIManifest + ": " + message + "\n"
		wantFindings = append(wantFindings, map[string]any{
			"rule_id": languageEvaluationCLIInvalid, "path": languageEvaluationCLIManifest, "message": message,
		})
	}
	var stdout, stderr bytes.Buffer
	args := languageEvaluationCLIArgs([]string{"--tool", languageEvaluationCLITool, "--repo-root", root}, option)
	code := run(args, &stdout, &stderr)
	if code != wantCode || stderr.Len() != 0 {
		t.Errorf("Go %q exit %d and stderr %q, want exit %d and empty stderr", option, code, stderr.String(), wantCode)
	}
	if option == "--json" {
		compareLanguageEvaluationCLIJSON(t, stdout.Bytes(), wantFindings)
	} else if stdout.String() != wantText {
		t.Errorf("Go stdout %q, want %q", stdout.String(), wantText)
	}
}
