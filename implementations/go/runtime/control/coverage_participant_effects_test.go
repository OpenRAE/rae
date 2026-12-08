package control

import (
	"encoding/json"
	"testing"
)

func TestParticipantEffectReadbackRequiresRecognizedRequestsAndOutcomes(t *testing.T) {
	owner, _ := emptyOwner(t)
	var current, legacy controlEvaluation
	const fixtures = "../../../../contracts/fixtures/participant-runtime/participant-control-evaluation-"
	readMaterializationFixture(t, fixtures+"v2/valid/later-phase-denial.json", &current)
	readMaterializationFixture(t, fixtures+"v1/valid/exhausted-replay.json", &legacy)
	if requests, err := retainedEffectRequests(current); err != nil || len(requests) != 1 || len(current.Effects.Requests) != 1 {
		t.Fatalf("the declared second-version request was not retained: %v", err)
	}

	for _, row := range []struct {
		name      string
		requests  []json.RawMessage
		outcome   json.RawMessage
		wantError bool
	}{
		{"unreadable request", []json.RawMessage{json.RawMessage(`1`)}, legacy.Realizations[0], true},
		{"unreadable outcome", nil, json.RawMessage(`1`), true},
		{"incomplete terminal outcome", nil, json.RawMessage(`{"effect_id":"effect-1","disposition":"applied"}`), true},
		{"nonterminal outcome", nil, json.RawMessage(`{"effect_id":"effect-1","disposition":"pending"}`), false},
	} {
		t.Run(row.name, func(t *testing.T) {
			evaluation := legacy
			evaluation.Effects.Requests = row.requests
			evaluation.Realizations = []json.RawMessage{row.outcome}
			completed := make(map[string]EffectRealization)
			var order []string
			err := owner.collectControlOutcomes(evaluation, completed, &order)
			if (err != nil) != row.wantError || len(completed) != 0 || len(order) != 0 {
				t.Fatalf("unverified effect outcome reached the readback: %v", err)
			}
		})
	}
}
