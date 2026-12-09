package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestSemanticCoverageCLILiveReference(t *testing.T) {
	interpreter := os.Getenv("GOVERNANCE_REFERENCE_PYTHON")
	if interpreter == "" {
		t.Skip("comparison requires the explicit frozen reference interpreter")
	}
	if !filepath.IsAbs(interpreter) {
		t.Fatal("reference interpreter must be an absolute frozen environment path")
	}
	script, err := filepath.Abs("../../../../../tools/check_semantic_coverage.py")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		note string
		args []string
	}{
		{"accepted", semanticCLIText, []string{"--json"}},
		{"rejected-text", "", nil},
		{"rejected-json", strings.Replace(semanticCLIText, "ABC-001 | —", "bad-uid | deployment", 1), []string{"--json"}},
		{"report", semanticCLIText, []string{"--report", "--json", "--note-path", semanticCLINote}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if tc.note != "" {
				semanticCLISeed(t, root, semanticCLINote, tc.note)
				semanticCLISeed(t, root, semanticCLIADR, semanticCLINote+"\n")
			}
			wantCode, wantOut, wantErr := semanticRunPython(t, interpreter, script, root, tc.args)
			code, stdout, stderr := semanticCLI(t, root, tc.args...)
			if code != wantCode || stderr != wantErr {
				t.Errorf("Go exit %d and stderr %q, Python exit %d and stderr %q", code, stderr, wantCode, wantErr)
			}
			if tc.name == "rejected-json" {
				semanticCompareJSON(t, stdout, wantOut)
			} else if stdout != wantOut {
				t.Errorf("Go stdout %q, Python stdout %q", stdout, wantOut)
			}
		})
	}
}

func semanticRunPython(t *testing.T, interpreter, script, root string, options []string) (int, string, string) {
	t.Helper()
	args := append([]string{"-B", script, "--repo-root", root}, options...)
	cmd := exec.CommandContext(t.Context(), interpreter, args...) // #nosec G204 G702 -- Explicit frozen interpreter, fixed checked-in reference script, temp input repository.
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
	return code, stdout.String(), stderr.String()
}

func semanticCompareJSON(t *testing.T, stdout, reference string) {
	t.Helper()
	var got, want []map[string]string
	if err := json.Unmarshal([]byte(reference), &want); err != nil {
		t.Fatalf("Python stdout %q: %v", reference, err)
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("Go stdout %q: %v", stdout, err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("findings (-Python +Go):\n%s", diff)
	}
}
