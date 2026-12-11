package admission

import (
	"encoding/json"
	"maps"
	"testing"
)

func TestControlContinuationBudgetUsesCurrentClaimsAndLimits(t *testing.T) {
	const id = "participant-control-evaluation-v2"
	record := fixtureObject(t, "fixtures/participant-runtime/"+id+"/valid/later-phase-denial.json")
	current := object(at(record, "request", "context"))
	effect := array(at(record, "effect_plan", "effects"))[0]
	digest, err := controlDigest(effect)
	if err != nil {
		t.Fatal(err)
	}
	maximum := at(record, "request", "selection", "bounds", "max_effects")
	prior := map[string]any{"effect_id": at(effect, "effect_id"), "key": at(effect, "key"), "content_digest": digest}
	for _, test := range []struct {
		name      string
		consumed  any
		claims    []any
		root      string
		permitted bool
	}{
		{"fresh allowance", json.Number("0"), nil, "root-1", true},
		{"exhausted allowance", maximum, nil, "root-1", false},
		{"exact replay", maximum, []any{prior}, "root-1", true},
		{"changed retained content", maximum, []any{changedContinuationClaim(prior)}, "root-1", false},
		{"foreign causal root", json.Number("0"), nil, "another-root", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			next := maps.Clone(current)
			next["effects_consumed"], next["prior_effect_claims"], next["trigger_root"] = test.consumed, test.claims, test.root
			if err := controlContinuationBudget(record, next); (err == nil) != test.permitted {
				t.Fatalf("allowed budget=%t, want %t: %v", err == nil, test.permitted, err)
			}
		})
	}
}

func changedContinuationClaim(original map[string]any) map[string]any {
	changed := maps.Clone(original)
	changed["content_digest"] = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	return changed
}
