package governance

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/tooling/go/internal/researchcapture"
)

func TestSpecificationCoverageEntryRejectsMissingInventory(t *testing.T) {
	t.Parallel()
	got, err := CheckResearch(t.Context(), ResearchRequest{Tool: "specification-coverage", Root: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	want := []Finding{finding("specification-coverage-bundle-invalid", "missing or unsafe repository artifact '"+specificationCoverageIndex+"'", specificationCoverageIndex)}
	if got.ExitCode != 1 || !cmp.Equal(got.Findings, want) {
		t.Fatalf("exit %d, findings %v; want %v", got.ExitCode, got.Findings, want)
	}
}

func TestSpecificationCoverageEntryReplaysSelectedCapture(t *testing.T) {
	request := catalogParityNativeRequest(t)
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	request.Tool, request.Root = "specification-coverage", root
	got, err := CheckResearch(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	if got.ExitCode != 0 || len(got.Findings) != 0 {
		t.Fatalf("exit %d, findings: %v", got.ExitCode, got.Findings)
	}
	inventory, err := researchcapture.Inspect(t.Context(), root, request.Tool)
	if err != nil {
		t.Fatal(err)
	}
	request.Mode, request.ManifestPath = "capture-replay", inventory.Selected
	replayed, err := CheckResearch(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	var report researchReplayReport
	if err = json.Unmarshal([]byte(replayed.Text), &report); err != nil {
		t.Fatal(err)
	}
	if report.Version != 1 || len(report.Findings) != 0 || len(report.Cases) == 0 {
		t.Fatalf("incomplete replay report: %+v", report)
	}
	for id, result := range report.Cases {
		if result.Validation != researchPassed || result.ClaimScope != "concept-coverage" || result.Verdict == "" {
			t.Errorf("concept %s lost its verdict or claim boundary: %+v", id, result)
		}
	}
}
