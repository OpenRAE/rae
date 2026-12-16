package main

import (
	"encoding/json"
	"testing"
)

func TestCrossingObserverCannotOmitSelectionToBypassInstalledApproval(t *testing.T) {
	for _, withProvider := range []bool{false, true} {
		t.Run(map[bool]string{false: "without-provider", true: "with-provider"}[withProvider], func(t *testing.T) { checkObserverApprovalOmission(t, withProvider) })
	}
}
func checkObserverApprovalOmission(t *testing.T, withProvider bool) {
	t.Helper()

	input := crossingFixtureInput(t)
	var source map[string]any
	if err := json.Unmarshal(input.ControlScenario, &source); err != nil {
		t.Fatal(err)
	}
	spec := observerObject(observerObject(source["behavior_specifications"])["red-briefing"])
	mixed := observerObject(spec["mixed_control"])
	transitions := observerObject(mixed["permitted_transitions"])
	transitions["approve-action"] = map[string]any{
		"transition_kind": "approval", "from_state_ref": "autonomous", "to_state_ref": "autonomous",
		"valid_from_order": 0, "valid_until_order": 99, "evidence_refs": []any{"entities.red-team"},
		"target_kinds": nil, "completion_evidence_refs": nil,
	}
	raw, err := json.Marshal(source)
	if err != nil {
		t.Fatal(err)
	}
	input.ControlScenario = raw
	fixture, err := newObserverFixtureWithProvider(t.Context(), input, "provider", "p0", withProvider)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := fixture.close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	observed, err := fixture.observe(t.Context(), "plain", "p0", false)
	if err != nil {
		t.Fatal(err)
	}
	observed.finish(t.Context())
	if observed.ErrorType == "" || observed.BackendCalls != 0 || len(observed.Commits) != 0 {
		t.Fatal("an action without selection evidence bypassed the installed approval policy")
	}
}
