package stub_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestEvaluatorMatchesPythonReference(t *testing.T) {
	raw, err := os.ReadFile("testdata/evaluation-reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []evaluationReference
	if json.Unmarshal(raw, &cases) != nil || len(cases) != 6 {
		t.Fatal("reference")
	}
	for _, test := range cases {
		t.Run(test.Name, func(t *testing.T) { checkEvaluationReference(t, test) })
	}
}

type evaluationReference struct {
	Name    string                   `json:"name"`
	Plan    binding.EvaluationPlanV1 `json:"plan"`
	Results map[string]any           `json:"results"`
	History map[string]any           `json:"history"`
	Changed []string                 `json:"changed"`
}

func checkEvaluationReference(t *testing.T, test evaluationReference) {
	t.Helper()
	producer, err := stub.NewEvaluatorWithConfiguration(stub.Configuration{Clock: func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }})
	if err != nil {
		t.Fatal(err)
	}
	result, err := producer.Start(context.Background(), test.Plan, binding.RuntimeSnapshotV1{})
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if json.Unmarshal(marshalTest(t, result.Snapshot), &decoded) != nil {
		t.Fatal("snapshot")
	}
	if diff := cmp.Diff(test.Results, decoded["evaluation_results"]); diff != "" {
		t.Fatal(diff)
	}
	if diff := cmp.Diff(test.History, decoded["evaluation_history"]); diff != "" {
		t.Fatal(diff)
	}
	if diff := cmp.Diff(test.Changed, result.ChangedAddresses); diff != "" {
		t.Fatal(diff)
	}
}

func TestEvaluatorReadbackPreservesExactNumbersAndDetachedState(t *testing.T) {
	const address = "evaluation.objective.test"
	producer, err := stub.NewEvaluator()
	if err != nil {
		t.Fatal(err)
	}
	var plan binding.EvaluationPlanV1
	const source = `{"operations":[{"action":"create","address":"evaluation.objective.test","resource_type":"objective","payload":{"result_contract":{"supports_score":true,"fixed_max_score":9007199254740993}}}],"diagnostics":[],"startup_order":[]}`
	if err = json.Unmarshal([]byte(source), &plan); err != nil {
		t.Fatal(err)
	}
	result, err := producer.Start(t.Context(), plan, binding.RuntimeSnapshotV1{})
	if err != nil || !result.Success {
		t.Fatalf("evaluation failed: %v", err)
	}
	values, err := producer.Results(t.Context())
	want := json.Number("9007199254740993")
	if err != nil || values[address]["score"] != want || values[address]["max_score"] != want {
		t.Fatalf("evaluation readback rounded the score: %v, %v", values, err)
	}
	values[address]["score"] = 0
	delete(values, address)
	replayed, err := producer.Results(t.Context())
	if err != nil || replayed[address]["score"] != want {
		t.Fatalf("result mutation reached retained state: %v, %v", replayed, err)
	}
}

func TestEvaluatorCancellationDuringEvaluationLeavesNoResults(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	producer, err := stub.NewEvaluatorWithConfiguration(stub.Configuration{Clock: func() time.Time {
		cancel()
		return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	}})
	if err != nil {
		t.Fatal(err)
	}
	var plan binding.EvaluationPlanV1
	const source = `{"operations":[{"action":"create","address":"evaluation.objective.test","resource_type":"objective","payload":{}}],"diagnostics":[],"startup_order":[]}`
	if err = json.Unmarshal([]byte(source), &plan); err != nil {
		t.Fatal(err)
	}
	result, err := producer.Start(ctx, plan, binding.RuntimeSnapshotV1{})
	if !errors.Is(err, context.Canceled) || result.Success {
		t.Fatalf("cancelled evaluation published a result: %v", err)
	}
	values, err := producer.Results(t.Context())
	if err != nil || len(values) != 0 {
		t.Fatalf("cancelled evaluation retained state: %v, %v", values, err)
	}
}
