package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const completenessCLITool = "scientific-scenario-completeness"
const completenessCLIInvalidWitness = "contracts/fixtures/experiment-core/experiment-authoring-input-v1/valid/reference.json"

const completenessCLIPython = `import sys
from pathlib import Path
from tools import check_scientific_scenario_completeness as reference
reference.REPO_ROOT = Path(sys.argv.pop(1))
raise SystemExit(reference.main())
`

func TestScientificCompletenessCLIReference(t *testing.T) {
	interpreter := os.Getenv("GOVERNANCE_REFERENCE_PYTHON")
	if interpreter != "" && !filepath.IsAbs(interpreter) {
		t.Fatal("reference interpreter must be an absolute frozen environment path")
	}
	repoRoot, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	observer, digest := buildCompletenessCLIObserver(t, repoRoot)
	t.Setenv("PATH", t.TempDir())
	for _, test := range []struct {
		name, root, finding string
		wantCode            int
	}{
		{name: "accepted-checkout", root: repoRoot},
		{name: "missing-evidence", root: t.TempDir(), finding: "[scientific-completeness-evidence-missing]", wantCode: 1},
		{name: "malformed-witness", root: t.TempDir(), finding: "[scientific-completeness-witness-invalid] " + completenessCLIInvalidWitness, wantCode: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			if test.name == "malformed-witness" {
				semanticCLISeed(t, test.root, completenessCLIInvalidWitness, "{\n")
			}
			stdout, stderr := checkCompletenessCLI(t, test.root, observer, digest, test.finding, test.wantCode)
			if interpreter != "" {
				compareCompletenessCLIReference(t, interpreter, repoRoot, test.root, test.wantCode, stdout, stderr)
			}
		})
	}
}

func checkCompletenessCLI(t *testing.T, root, observer, digest, finding string, wantCode int) (string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	args := []string{"--tool", completenessCLITool, "--repo-root", root, "--observer-path", observer, "--observer-sha256", digest}
	code := run(args, &stdout, &stderr)
	if code != wantCode || stderr.Len() != 0 {
		t.Fatalf("Go exit %d and stderr %q, want exit %d and empty stderr", code, stderr.String(), wantCode)
	}
	if wantCode == 0 && stdout.Len() != 0 || !strings.Contains(stdout.String(), finding) {
		t.Errorf("Go stdout %q, want finding %q", stdout.String(), finding)
	}
	return stdout.String(), stderr.String()
}

func buildCompletenessCLIObserver(t *testing.T, repoRoot string) (string, string) {
	t.Helper()
	observer := filepath.Join(t.TempDir(), "researchobserve")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", observer, "./cmd/researchobserve") // #nosec G204 G702 -- Fixed product command and private output path.
	build.Dir, build.Env = filepath.Join(repoRoot, "implementations/go"), append(os.Environ(), "GOWORK=off")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build the Go observer: %v\n%s", err, output)
	}
	content, err := os.ReadFile(observer) // #nosec G304 -- This test built the observer in its private directory.
	if err != nil {
		t.Fatal(err)
	}
	return observer, fmt.Sprintf("%x", sha256.Sum256(content))
}

func compareCompletenessCLIReference(t *testing.T, interpreter, repoRoot, root string, goCode int, goOut, goErr string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), interpreter, "-B", "-c", completenessCLIPython, root) // #nosec G204 G702 -- Frozen interpreter, fixed reference module and bounded test tree.
	cmd.Dir = repoRoot
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	var code int
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatal(err)
		}
		code = exit.ExitCode()
	}
	if code != goCode || stderr.String() != goErr {
		t.Errorf("Python exit %d and stderr %q, Go exit %d and stderr %q", code, stderr.String(), goCode, goErr)
	}
	if stdout.String() != goOut {
		t.Errorf("Python stdout %q differs from Go stdout %q", stdout.String(), goOut)
	}
}
