package verification

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

func TestRemainingFullLanesRefuseLocalExecution(t *testing.T) {
	t.Setenv("CI", "")
	for _, lane := range []string{"tests", "integration", "verify-tests-lane", "verify-integration-lane", "verify-static-lane", "verify-shard", "local-installation-qualification", "proof-input-qualification", "participant-opacity-proof", "participant-crossing-machine-check"} {
		t.Run(lane, func(t *testing.T) {
			var stderr bytes.Buffer
			status := Run(t.Context(), []string{lane}, strings.NewReader(""), io.Discard, &stderr)
			if status != 2 || !strings.Contains(stderr.String(), "full lanes require the CI runner") {
				t.Fatalf("full lane was not recognized or refused: %d %s", status, &stderr)
			}
		})
	}
}

func TestPolicyLaneCarriesResearchFindings(t *testing.T) {
	root := fixture(t)
	got := invokeArgs(t, []string{"policy", "-repo-root", root})
	want, err := governance.CheckResearch(t.Context(), governance.ResearchRequest{Tool: "semantic-coverage", Root: root})
	if err != nil {
		t.Fatal(err)
	}
	stage := expectStage(t, got, "semantic-coverage", statusFailed)
	if diff := cmp.Diff(want.Findings, stage.Findings); diff != "" {
		t.Fatal(diff)
	}
}

func TestNativeOSVLaneIncludesEveryModeledModule(t *testing.T) {
	root := fixture(t)
	// An absent installer and lock must fail each expected scan, never omit it.
	got := invokeArgs(t, []string{"osv_scan", "-repo-root", root})
	stage := expectStageAny(t, got, "osv/sample")
	if stage.ExitCode == 0 || got.ExitCode != 1 {
		t.Fatalf("missing modeled module scan passed: %+v", got)
	}
}

func TestNativeDocumentationUsesExistingBuildAndPropagatesFailure(t *testing.T) {
	root := fixture(t)
	write(t, root, "docs/Makefile", "docs-local:\n\t@exit 7\n")
	for _, lane := range []string{"docs-local", "docs-links"} {
		got := invokeArgs(t, []string{lane, "-repo-root", root})
		stage := expectStageAny(t, got, "documentation-build")
		if stage.ExitCode == 0 || got.ExitCode != 1 {
			t.Fatalf("documentation failure passed: %+v", got)
		}
	}
}

func TestLocalFeedbackRunsGenericHygiene(t *testing.T) {
	root := fixture(t)
	write(t, root, "bad.json", "{invalid\n")
	got := invoke(t, root)
	expectStage(t, got, "hygiene", statusFailed)
}

func TestNativeCoverageReductionRejectsMissingGroupEvidence(t *testing.T) {
	root := fixture(t)
	data, err := os.ReadFile("../../../go-coverage-reduce.sh")
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, "implementations/tooling/go-coverage-reduce.sh", string(data))
	got := invokeArgs(t, []string{"verify-coverage-reduce", "-repo-root", root, "-module", "sample", "-evidence-dir", t.TempDir(), "-group-count", "1"})
	expectStage(t, got, "coverage-reduction", statusFailed)
}

func TestNativeStaticGraphIncludesRemainingContractAndHygieneGates(t *testing.T) {
	root := ciFixture(t)
	got := invokeArgs(t, []string{laneVerify, "-repo-root", root, "-base-rev", "HEAD"})
	for _, name := range []string{"hygiene", "sdl-catalog-parity", "sdl-lineage", "scientific-scenario-completeness", "related-work-comparison", "dsl-language-evaluation", "specification-coverage", "formal-semantic-validation", "merge-queue-policy", "conftest-self-verify"} {
		expectStageAny(t, got, name)
	}
}
