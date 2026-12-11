package governance

import (
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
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
}
