package admission

import (
	"maps"
	"testing"
)

const truthResultFixtures = "fixtures/control-plane/proposition-truth-result-v1/valid/"

func TestPropositionTruthResultsKeepTheirIntegrity(t *testing.T) {
	owner := boundTestOwner(t)
	for _, tc := range []struct {
		name, fixture string
		edit          map[string]any
		valid         bool
	}{
		{"decided", "positive-observed", nil, true},
		{"inverted", "negative-observed", nil, true},
		{"unknown", "ambiguous-conflicting", nil, true},
		{"unsupported", "unsupported", nil, true},
		{"negative-not-inverted", "negative-observed", map[string]any{"assertion_outcome": "false"}, false},
		{"positive-inverted", "positive-observed", map[string]any{"assertion_outcome": "false"}, false},
		{"unknown-reported-as-false", "ambiguous-conflicting", map[string]any{"assertion_outcome": "false"}, false},
		{"unknown-without-reason", "ambiguous-conflicting", map[string]any{"indeterminacy_reason": nil}, false},
		{"unsupported-without-capability", "unsupported", map[string]any{"unsupported_capability_refs": []any{}}, false},
		{"decided-without-probe", "positive-observed", map[string]any{"probe_binding": nil}, false},
		{"decided-without-evidence", "positive-observed", map[string]any{"evidence_refs": []any{}}, false},
		{"decided-without-time", "positive-observed", map[string]any{"temporal_context": nil}, false},
		{"loss-outside-bound", "positive-observed", map[string]any{"loss_disclosures": []any{map[string]any{"kind": "lossy", "within_admissible_bound": false}}}, false},
		{"other-proposition", "positive-observed", map[string]any{"proposition_address": "evaluation.proposition.other"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := fixtureObject(t, truthResultFixtures+tc.fixture+".json")
			maps.Copy(result, tc.edit)
			if err := validateTestDocument(t, owner, "proposition-truth-result-v1", result, nil); (err == nil) != tc.valid {
				t.Fatalf("Validate() error = %v, want acceptance %v", err, tc.valid)
			}
		})
	}
}
