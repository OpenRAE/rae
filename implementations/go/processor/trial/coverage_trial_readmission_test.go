package trial

import (
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestTrialReadmissionRefusesAValidPlanFromDifferentAuthoredInputs(t *testing.T) {
	fixtures := referenceCompilations(t)
	var foreign binding.AdmittedTrialPlanV1
	if err := decode(fixtures[1].Plan, &foreign); err != nil {
		t.Fatal(err)
	}
	if _, err := PlanBatchSchedule(foreign); err != nil {
		t.Fatalf("comparison plan must already be independently valid: %v", err)
	}
	request := compilerRequest(t, fixtures[0].Request)
	got, err := Readmit(t.Context(), foreign, request)
	requireTrialConsumerRefusal(t, !got.PlanId.IsZero(), err, fault.InvalidInput)
}

func TestTrialCompileRefusesCanonicallySealedPlanAboveOutputBudget(t *testing.T) {
	request := compilerRequest(t, referenceCompilations(t)[0].Request)
	request.Limits.MaxPlanBytes = 1
	result, err := CompileContext(t.Context(), request)
	if err != nil || result.Plan != nil || len(result.Diagnostics) != 1 ||
		result.Diagnostics[0].Code != "trial-compiler.plan-byte-limit-exceeded" {
		t.Fatalf("plan output exceeded its byte budget: %v, %v", result.Diagnostics, err)
	}
}
