package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const captureReferencePython = `
import sys
from pathlib import Path
from tools import check_specification_coverage as coverage
from tools import check_formal_semantic_validation as formal
family, root = sys.argv[1:3]
sys.argv = [sys.argv[0]] + sys.argv[3:]
if family == "specification-coverage":
    coverage.REPO_ROOT = Path(root)
    raise SystemExit(coverage.main())
sys.argv += ["--repo-root", root]
raise SystemExit(formal.main())
`

func TestResearchCaptureCLIFrozenReference(t *testing.T) {
	interpreter := os.Getenv("GOVERNANCE_REFERENCE_PYTHON")
	if interpreter == "" {
		t.Skip("explicit frozen reference interpreter required")
	}
	if !filepath.IsAbs(interpreter) {
		t.Fatal("reference interpreter must be absolute")
	}
	repo, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	observer, pin := buildCompletenessCLIObserver(t, repo)
	for _, family := range []string{specificationCoverageTool, "formal-semantic-validation"} {
		t.Run(family, func(t *testing.T) {
			options := []string{"--observer-path", observer, "--observer-sha256", pin}
			if family == "formal-semantic-validation" {
				solver := os.Getenv("RAES_TEST_Z3")
				if solver == "" {
					t.Skip("explicit admitted solver required")
				}
				options = append(options, "--solver-path", solver, "--solver-sha256", "e583c4186a45e72411fa2cb2048401eed03f0f8e5f24694676a8f6271a50b765")
			}
			compareCaptureReference(t, interpreter, repo, repo, family, options, 0)
			compareCaptureReference(t, interpreter, repo, t.TempDir(), family, options, 1)
		})
	}
}
func compareCaptureReference(t *testing.T, interpreter, repo, root, family string, options []string, expected int) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), interpreter, "-B", "-c", captureReferencePython, family, root) // #nosec G204 G702 -- Explicit frozen interpreter, fixed reference modules, and local input root.
	cmd.Dir = repo
	var wantOut, wantErr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &wantOut, &wantErr
	wantCode := 0
	if err := cmd.Run(); err != nil {
		var exited *exec.ExitError
		if !errors.As(err, &exited) {
			t.Fatal(err)
		}
		wantCode = exited.ExitCode()
	}
	var gotOut, gotErr bytes.Buffer
	args := append([]string{"--tool", family, "--repo-root", root}, options...)
	gotCode := run(args, &gotOut, &gotErr)
	if wantCode != expected || gotCode != wantCode || gotOut.String() != wantOut.String() || gotErr.String() != wantErr.String() {
		t.Fatalf("Go exit %d, stdout %q, stderr %q; reference exit %d, stdout %q, stderr %q; expected %d", gotCode, gotOut.String(), gotErr.String(), wantCode, wantOut.String(), wantErr.String(), expected)
	}
}
