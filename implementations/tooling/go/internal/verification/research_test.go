package verification

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeResearchStageExecutesWithBoundObserver(t *testing.T) {
	root, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	observer := filepath.Join(t.TempDir(), "researchobserve")
	build := exec.CommandContext(t.Context(), "go", "build", "-trimpath", "-o", observer, "./cmd/researchobserve") // #nosec G204 G702 -- Build the fixed existing observer from the source under test.
	build.Dir, build.Env = filepath.Join(root, productDir), commandEnvironment()
	if output, buildErr := build.CombinedOutput(); buildErr != nil {
		t.Fatalf("observer build: %v %s", buildErr, output)
	}
	data, err := os.ReadFile(observer) // #nosec G304 G703 -- The test owns this freshly built executable.
	if err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	opts, err := parseOptions(laneContracts, []string{"-observer-path", observer, "-observer-sha256", digest, "-solver-path", "/admitted/solver", "-solver-sha256", strings.Repeat("a", 64)}, os.Stderr)
	if err != nil {
		t.Fatal(err)
	}
	r := runner{dir: root, research: opts.research}
	stage := r.researchSteps("scientific-scenario-completeness")[0].run(t.Context())
	if stage.Status != statusPassed || stage.ExitCode != 0 {
		t.Fatalf("bound research stage failed: %+v", stage)
	}
	r.research.ObserverSHA256 = strings.Repeat("0", 64)
	if got := r.researchSteps("scientific-scenario-completeness")[0].run(t.Context()); got.Status != statusError {
		t.Fatal("tampered observer identity was accepted")
	}
}

func TestOwnershipLanesAcceptCommonResearchInputs(t *testing.T) {
	for _, lane := range []string{laneVerify, laneVerifyTests, laneFuzz, laneOSV, laneDocs, laneIntegration} {
		if _, err := parseOptions(lane, []string{"-observer-path", "/admitted/observer", "-observer-sha256", strings.Repeat("a", 64), "-solver-path", "/admitted/solver", "-solver-sha256", strings.Repeat("b", 64)}, os.Stderr); err != nil {
			t.Fatalf("ownership lane %s rejected the common profile inputs: %v", lane, err)
		}
	}
}
