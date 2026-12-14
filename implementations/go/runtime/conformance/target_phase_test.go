package conformance

import (
	"context"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

type failedPhaseOrchestrator struct {
	backend.Orchestrator

	calls int
}

func (p *failedPhaseOrchestrator) Start(_ context.Context, _ binding.OrchestrationPlanV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	p.calls++
	return unsuccessfulPhase(snapshot), nil
}

type failedPhaseEvaluator struct {
	backend.Evaluator

	calls int
}

func (p *failedPhaseEvaluator) Start(_ context.Context, _ binding.EvaluationPlanV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	p.calls++
	return unsuccessfulPhase(snapshot), nil
}
func unsuccessfulPhase(snapshot binding.RuntimeSnapshotV1) runtimecontract.ApplyResult {
	return runtimecontract.ApplyResult{Snapshot: snapshot, Success: false, Diagnostics: []diagnostic.Diagnostic{{Code: "runtime.fixture-phase-failed", Domain: "runtime", Address: "/phase", Message: "The fixture phase did not succeed.", Severity: "error"}}}
}
func TestTargetPhaseFailureCannotPassAfterSuccessfulSubmission(t *testing.T) {
	for _, phase := range []string{"orchestration", "evaluation"} {
		t.Run(phase, func(t *testing.T) {
			target, options := targetFixture(t, stub.Options{WithOrchestrator: true, WithEvaluator: true})
			orchestrator := &failedPhaseOrchestrator{Orchestrator: target.Components.Orchestrator}
			evaluator := &failedPhaseEvaluator{Evaluator: target.Components.Evaluator}
			if phase == "orchestration" {
				target.Components.Orchestrator = orchestrator
			} else {
				target.Components.Evaluator = evaluator
			}
			runner, err := New("12.0.0")
			if err != nil {
				t.Fatal(err)
			}
			cases, _, err := runner.targetCases(t.Context(), target, profileOrchestrationEvaluation, options)
			if err != nil {
				t.Fatal(err)
			}
			if orchestrator.calls+evaluator.calls != 1 {
				t.Fatal("unsuccessful native phase was not invoked")
			}
			checkTargetPhaseOutcome(t, phase, cases)
		})
	}
}

func checkTargetPhaseOutcome(t *testing.T, phase string, cases []portable.Case) {
	t.Helper()
	provision := slices.IndexFunc(cases, func(c portable.Case) bool { return c.Name == "target-provisioning" })
	if provision < 0 || !cases[provision].Passed {
		t.Fatal("provisioning precondition did not succeed")
	}
	failed := slices.IndexFunc(cases, func(c portable.Case) bool { return c.Name == "target-"+phase })
	if failed < 0 || cases[failed].Passed {
		t.Fatal("failed native phase was hidden by successful submission")
	}
}
