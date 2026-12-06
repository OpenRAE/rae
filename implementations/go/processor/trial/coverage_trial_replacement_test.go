package trial

import (
	"context"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestTrialReplacementCancellationAndDefaultLimits(t *testing.T) {
	request, expected := coverageReplacementRequest(t)
	request.Compilation.Limits = Limits{}
	request.Compilation.MixedCompositionLimits = MixedCompositionLimits{}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	cancelled, err := CompileReplacement(ctx, request)
	if !errors.Is(err, context.Canceled) || cancelled.Plan != nil || cancelled.ParentRun != nil {
		t.Fatalf("cancelled compilation allocated replacement: %v, %v", cancelled.Diagnostics, err)
	}

	result, err := CompileReplacement(t.Context(), request)
	got, gotErr := canonical(replacementReference(result))
	want, wantErr := canonical(expected)
	if err != nil || gotErr != nil || wantErr != nil || !sameJSON(got, want) {
		t.Fatalf("default limits changed the admitted replacement: %v, %v", result.Diagnostics, err)
	}
}

func TestTrialReplacementRefusesAnOutcomeOutsideTheAuthoredPolicy(t *testing.T) {
	request, _ := coverageReplacementRequest(t)
	mutateReplacementRunBoundary(t, &request.ParentRun, "run_status", "completed")
	result, err := CompileReplacement(t.Context(), request)
	if err != nil || result.Plan != nil || len(result.Diagnostics) != 1 ||
		result.Diagnostics[0].Code != "trial-compiler.replacement-not-authorized" {
		t.Fatalf("replacement escaped its authored dispositions: %v, %v", result.Diagnostics, err)
	}
}

func coverageReplacementRequest(t *testing.T) (ReplacementRequest, replacementWire) {
	t.Helper()
	var ref struct {
		Request referenceRequest            `json:"request"`
		Root    binding.AdmittedTrialPlanV1 `json:"root"`
		Entry   string                      `json:"root_entry_id"`
		Cases   []replacementReferenceCase  `json:"cases"`
	}
	raw, err := readCompressedReference("testdata/replacement-reference.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	if err = decode(raw, &ref); err != nil {
		t.Fatal(err)
	}
	first := ref.Cases[0]
	return ReplacementRequest{Compilation: compilerRequest(t, ref.Request), OriginalPlan: ref.Root, RootEntryID: ref.Entry,
		ParentRun: first.Parent, CleanupReceipts: first.Receipts}, first.Expected
}
