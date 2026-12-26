package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const completenessCLITool = "scientific-scenario-completeness"
const completenessCLIInvalidWitness = "contracts/fixtures/experiment-core/experiment-authoring-input-v1/valid/reference.json"

func TestScientificCompletenessCLIReference(t *testing.T) {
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
			checkCompletenessCLI(t, test.root, observer, digest, test.finding, test.wantCode)
		})
	}
}

func checkCompletenessCLI(t *testing.T, root, observer, digest, finding string, wantCode int) {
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
