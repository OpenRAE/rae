package governance

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/tooling/go/internal/researchcapture"
)

func TestFormalValidationEntryRejectsMissingInventory(t *testing.T) {
	t.Parallel()
	got, err := CheckResearch(t.Context(), ResearchRequest{Tool: "formal-semantic-validation", Root: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	want := []Finding{finding("formal-validation-bundle-load", "missing or unsafe repository artifact '"+formalValidationIndex+"'", formalValidationIndex)}
	if got.ExitCode != 1 || !cmp.Equal(got.Findings, want) {
		t.Fatalf("exit %d, findings %v; want %v", got.ExitCode, got.Findings, want)
	}
}

func TestFormalValidationEntryReplaysSelectedCapture(t *testing.T) {
	solver := os.Getenv("RAES_TEST_Z3")
	if solver == "" {
		t.Skip("explicit admitted solver required")
	}
	request := catalogParityNativeRequest(t)
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	request.Tool, request.Root = "formal-semantic-validation", root
	request.SolverPath, request.SolverSHA256 = solver, "e583c4186a45e72411fa2cb2048401eed03f0f8e5f24694676a8f6271a50b765"
	report, err := CheckResearch(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	if report.ExitCode != 0 || len(report.Findings) != 0 || report.Text != "Formal semantic-validation evidence bundle passed integrity and replay checks." {
		t.Fatalf("exit %d, text %q, findings %v", report.ExitCode, report.Text, report.Findings)
	}
	inventory, err := researchcapture.Inspect(t.Context(), root, request.Tool)
	if err != nil {
		t.Fatal(err)
	}
	request.Mode, request.ManifestPath = "capture-replay", inventory.Selected
	capture, err := CheckResearch(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	var replay struct {
		Findings []Finding `json:"findings"`
		Cases    map[string]struct {
			Measures struct {
				Evidence struct {
					SolverConfiguration struct {
						Profile string `json:"profile"`
					} `json:"solver_configuration"`
				} `json:"evidence"`
				ReferenceScope string `json:"reference_scope"`
			} `json:"measures"`
		} `json:"cases"`
	}
	if err = json.Unmarshal([]byte(capture.Text), &replay); err != nil {
		t.Fatal(err)
	}
	if len(replay.Findings) != 0 || len(replay.Cases) != 21 {
		t.Fatalf("native replay returned %d cases and %v", len(replay.Cases), replay.Findings)
	}
	if replay.Cases["finite-domain-satisfiable-v2"].Measures.Evidence.SolverConfiguration.Profile != "raes-z3-finite-domain/v2" {
		t.Fatal("native capture echoed the archived Python solver identity")
	}
	if !strings.Contains(replay.Cases["ordering-before-causality"].Measures.ReferenceScope, "test-local") {
		t.Fatal("finite ordering oracle scope was promoted")
	}
}
