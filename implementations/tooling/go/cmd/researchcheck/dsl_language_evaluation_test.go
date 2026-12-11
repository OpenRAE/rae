package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const languageEvaluationCLITool = "dsl-language-evaluation"
const languageEvaluationCLIManifest = "docs/research/dsl-language-evaluation/bundle-manifest.json"
const languageEvaluationCLIInvalid = "dsl-evaluation-bundle-invalid"

const languageEvaluationCLIPython = `import sys
from pathlib import Path
from tools import check_dsl_language_evaluation as reference
reference.REPO_ROOT = Path(sys.argv.pop(1))
raise SystemExit(reference.main())
`

func TestDSLLanguageEvaluationCLIReference(t *testing.T) {
	repoRoot, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	interpreter := os.Getenv("GOVERNANCE_REFERENCE_PYTHON")
	if interpreter != "" && !filepath.IsAbs(interpreter) {
		t.Fatal("reference interpreter must be an absolute frozen environment path")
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
				checkLanguageEvaluationCLI(t, interpreter, repoRoot, tc.root, option, tc.message)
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

func compareLanguageEvaluationCLIReference(t *testing.T, interpreter, repoRoot, root, option string, goOutput []byte, wantCode int) {
	t.Helper()
	args := languageEvaluationCLIArgs([]string{"-B", "-c", languageEvaluationCLIPython, root}, option)
	cmd := exec.CommandContext(t.Context(), interpreter, args...) // #nosec G204 G702 -- Frozen interpreter and fixed reference entry point with a test root.
	cmd.Dir = repoRoot
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	var code int
	if err := cmd.Run(); err != nil {
		var exited *exec.ExitError
		if !errors.As(err, &exited) {
			t.Fatal(err)
		}
		code = exited.ExitCode()
	}
	if code != wantCode || stderr.Len() != 0 {
		t.Errorf("Python exit %d and stderr %q, want exit %d and empty stderr", code, stderr.String(), wantCode)
	}
	if option == "--json" {
		var reference []map[string]any
		if err := json.Unmarshal(stdout.Bytes(), &reference); err != nil {
			t.Fatalf("decode Python findings from %q: %v", stdout.String(), err)
		}
		compareLanguageEvaluationCLIJSON(t, goOutput, reference)
	} else if !bytes.Equal(goOutput, stdout.Bytes()) {
		t.Errorf("Go stdout %q, Python stdout %q", goOutput, stdout.Bytes())
	}
}

func checkLanguageEvaluationCLI(t *testing.T, interpreter, repoRoot, root, option, message string) {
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
	if interpreter != "" {
		compareLanguageEvaluationCLIReference(t, interpreter, repoRoot, root, option, stdout.Bytes(), wantCode)
	}
}
