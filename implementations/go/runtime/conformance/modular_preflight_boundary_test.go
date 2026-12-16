package conformance

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
)

func TestModularBoundarySelectionAndCaseBudgetsFailClosed(t *testing.T) {
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	valid := ModularCase{Name: "bounded", Obligation: "duplicate", Steps: []ModularStep{{Reopen: true}}}
	for _, variant := range []string{"unknown-effect", "duplicate", "empty", "name", "obligation", "steps-empty", "steps-many", "step-many", "negative-count", "case-duplicate", "cases-many"} {
		t.Run(variant, func(t *testing.T) {
			selection := ModularSelection{Obligations: []string{"duplicate"}}
			cases := []ModularCase{valid}
			cases = boundaryInvalidModularInput(variant, valid, &selection, cases)
			report, callErr := runner.CheckModular(t.Context(), Target{}, boundaryModularHarness(cases), selection)
			if callErr != nil {
				t.Fatal(callErr)
			}
			if report.Passed || len(report.Diagnostics) != 1 {
				t.Fatal("malformed harness inputs acquired runtime coverage")
			}
		})
	}
}

func TestModularBoundaryRefusesExternalOwnershipAndDisabledFinalSink(t *testing.T) {
	for _, variant := range []string{"store", "disabled-final-sink", "invalid-installation", "invalid-directory"} {
		t.Run(variant, func(t *testing.T) {
			target, probe := boundaryModularCase(t)
			root := t.TempDir()
			switch variant {
			case "store":
				probe.Runtime.Store = store.NewMemory()
			case "disabled-final-sink":
				probe.Runtime.EnforceFinalSinkFlowControl = new(false)
			case "invalid-installation":
				probe.Installation = &control.ControlInstallation{}
			case "invalid-directory":
				root = filepath.Join(root, "file")
				if err := os.WriteFile(root, []byte("not a directory"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			cleaned := 0
			probe.Cleanup = func(context.Context) ([]string, error) { cleaned++; return nil, nil }
			runner, err := New("12.0.0")
			if err != nil {
				t.Fatal(err)
			}
			measured, err := runner.executeModular(t.Context(), target, probe, root)
			if err == nil || cleaned != 1 || len(measured.counts.snapshot()) != 0 {
				t.Fatal("invalid ownership reached a native effect or skipped cleanup")
			}
		})
	}
}

func boundaryInvalidModularInput(variant string, valid ModularCase, selection *ModularSelection, cases []ModularCase) []ModularCase {
	switch variant {
	case "unknown-effect":
		selection.EffectKinds = []string{"unknown"}
	case "duplicate":
		selection.Obligations = []string{"duplicate", "duplicate"}
	case "empty":
		selection.Obligations = []string{}
	case "name":
		cases[0].Name = "INVALID name"
	case "obligation":
		cases[0].Obligation = "unselected"
	case "steps-empty":
		cases[0].Steps = nil
	case "steps-many":
		cases[0].Steps = make([]ModularStep, 257)
	case "step-many":
		cases[0].Steps = []ModularStep{{Reopen: true, Dispatch: "other"}}
	case "negative-count":
		cases[0].ExpectedCalls = map[string]int{"effect": -1}
	case "case-duplicate":
		cases = append(cases, valid)
	case "cases-many":
		cases = make([]ModularCase, 257)
		for i := range cases {
			cases[i] = valid
			cases[i].Name = "case-" + strconv.Itoa(i)
		}
	}
	return cases
}
