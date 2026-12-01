package control

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeParticipantEffectReadbackDeduplicatesByEffectKey(t *testing.T) {
	owner, _ := emptyOwner(t)
	var evaluation controlEvaluation
	readMaterializationFixture(t, "../../../../contracts/fixtures/participant-runtime/participant-control-evaluation-v1/valid/exhausted-replay.json", &evaluation)
	var key string
	requests, err := retainedEffectRequests(evaluation)
	if err != nil || len(requests) != 1 {
		t.Fatalf("retained effect requests = %d, %v", len(requests), err)
	}
	key, err = commitmentOf(requests["effect-1"].Key)
	if err != nil {
		t.Fatal(err)
	}
	completed := map[string]EffectRealization{}
	var ordered []string
	for range 2 {
		if err := owner.collectControlOutcomes(evaluation, completed, &ordered); err != nil {
			t.Fatal(err)
		}
	}
	result := completed[key]
	if !slices.Equal(ordered, []string{key}) || result.EffectID != "effect-1" ||
		result.Disposition != "applied" || result.ReceiptRef != "receipt-1" || result.Binding == nil {
		t.Fatalf("retained effect did not replay its original receipt: %+v", result)
	}
	checkRetainedEffectConflicts(t, owner, evaluation, completed)
}

func checkRetainedEffectConflicts(t *testing.T, owner *runtimeOwner, evaluation controlEvaluation, completed map[string]EffectRealization) {
	t.Helper()
	for _, row := range []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"unlinked effect", func(body map[string]any) { body["effect_id"] = "effect-unlinked" }},
		{"duplicate with another receipt", func(body map[string]any) {
			receipt, _ := body["receipt"].(map[string]any)
			receipt["ref"] = "another-receipt"
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			body, err := transportObject(evaluation.Realizations[0])
			if err != nil {
				t.Fatal(err)
			}
			row.mutate(body)
			raw, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			different := evaluation
			different.Realizations = []json.RawMessage{raw}
			var order []string
			if err := owner.collectControlOutcomes(different, completed, &order); !errors.Is(err, provider.ErrConflict) || len(order) != 0 {
				t.Fatalf("unverified effect outcome was retained: %v", err)
			}
		})
	}
}
