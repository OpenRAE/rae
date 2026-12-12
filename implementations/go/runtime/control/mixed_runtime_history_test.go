package control

import (
	"encoding/json"
	"maps"
	"testing"
)

// initialCompositionDocument mirrors _initial_composition_snapshot in
// test_issue_1016_mixed_runtime_coordination.py.
func initialCompositionDocument() (map[string]any, map[string]any) {
	event := map[string]any{
		keyEventID: "composition:run-one:initial", "event_kind": "phase-activated", keyRunID: "run-one",
		keyPlanID: "plan-one", keyPlanEntryID: "entry-one", keyProfileID: "profile-one",
		keyProfileDigest: "sha256:" + string(make64('a')), keyPhaseID: "phase-one", keyPhaseRevision: json.Number("0"),
		keyActiveComponentIDs: []any{"sim", "emu"}, keyActiveAllocationIDs: []any{"participant", "action"},
		keyActiveEdgeIDs: []any{"sim-to-emu"}, keyDisposition: "committed", keyOrderRef: "order:initial",
		keyEvidenceRefs: []any{"evidence:admission"}, "predecessor_event_id": nil, keyAllocationID: nil,
		keyComponentID: nil, keyEdgeID: nil, keyControlEventRef: nil, keyCrossingEventRef: nil,
		keyPolicyDecisionRef: nil, keyMappingRef: nil, "mapping_loss_refs": []any{}, "provenance_refs": []any{},
	}
	return event, map[string]any{
		"mixed_composition_states":  map[string]any{"run-one": foldedState(event)},
		"mixed_composition_history": map[string]any{"run-one": []any{event}},
	}
}

func make64(char byte) []byte {
	out := make([]byte, 64)
	for i := range out {
		out[i] = char
	}
	return out
}

func foldedState(event map[string]any) map[string]any {
	state := map[string]any{"history_head": event[keyEventID]}
	for _, key := range mixedStateFoldKeys() {
		state[key] = event[key]
	}
	return state
}

func withEvent(initial map[string]any, changes map[string]any) map[string]any {
	next := maps.Clone(initial)
	next[keyEventID], next["predecessor_event_id"] = "composition:run-one:next", initial[keyEventID]
	maps.Copy(next, changes)
	return next
}

func chainDocument(events ...map[string]any) map[string]any {
	rows := make([]any, 0, len(events))
	for _, event := range events {
		rows = append(rows, event)
	}
	return map[string]any{
		"mixed_composition_states":  map[string]any{"run-one": foldedState(events[len(events)-1])},
		"mixed_composition_history": map[string]any{"run-one": rows},
	}
}

func TestMixedHistoryAcceptsTheInitialPhaseAndAnExactDecision(t *testing.T) {
	initial, document := initialCompositionDocument()
	if !mixedHistoryValid(document) {
		t.Fatal("the initial composition history is invalid")
	}
	decision := withEvent(initial, map[string]any{
		"event_kind": "decision", keyDisposition: "permitted", keyAllocationID: "action", keyComponentID: "emu",
		keyControlEventRef: "control:one", keyCrossingEventRef: "crossing:one", keyPolicyDecisionRef: "decision:one",
	})
	if !mixedHistoryValid(chainDocument(initial, decision)) {
		t.Fatal("an exact decision fact is invalid")
	}
}

// TestActionCoordinationFactRequiresExactDispatchIdentity ports
// test_action_coordination_fact_requires_exact_dispatch_identity and the other
// MixedCompositionRuntimeEventModel and history-chain rules.
func TestActionCoordinationFactRequiresExactDispatchIdentity(t *testing.T) {
	initial, _ := initialCompositionDocument()
	action := map[string]any{keyAllocationID: "action", keyComponentID: "emu", keyControlEventRef: "control:one", keyCrossingEventRef: "crossing:one", keyPolicyDecisionRef: "decision:one"}
	lifecycle := map[string]any{keyAllocationID: "participant", keyComponentID: "sim", keyControlEventRef: "control:one"}
	merged := func(parts ...map[string]any) map[string]any {
		out := map[string]any{}
		for _, part := range parts {
			maps.Copy(out, part)
		}
		return out
	}
	cases := map[string]map[string]any{
		"decision without identity":           {"event_kind": "decision", keyDisposition: "permitted"},
		"result without policy":               merged(action, map[string]any{"event_kind": "result", keyPolicyDecisionRef: nil}),
		"lifecycle without control":           merged(lifecycle, map[string]any{"event_kind": "lifecycle-attempt", keyControlEventRef: nil}),
		"lifecycle claiming a crossing":       merged(lifecycle, map[string]any{"event_kind": "lifecycle-result", keyCrossingEventRef: "crossing:one"}),
		"partial action failure":              {"event_kind": "failure", keyCrossingEventRef: "crossing:one"},
		"partial lifecycle failure":           {"event_kind": "failure", keyComponentID: "sim"},
		"mapping without edge":                merged(action, map[string]any{"event_kind": "result", keyMappingRef: "mapping:one"}),
		"edge without mapping":                merged(action, map[string]any{"event_kind": "result", keyEdgeID: "sim-to-emu"}),
		"weakening without loss":              merged(action, map[string]any{"event_kind": "weakening", keyEdgeID: "sim-to-emu", keyMappingRef: "mapping:one"}),
		"no predecessor":                      merged(action, map[string]any{"event_kind": "decision", "predecessor_event_id": nil}),
		"wrong predecessor":                   merged(action, map[string]any{"event_kind": "decision", "predecessor_event_id": "composition:other"}),
		"changed profile":                     merged(action, map[string]any{"event_kind": "decision", keyProfileID: "profile-two"}),
		"membership change without a phase":   merged(action, map[string]any{"event_kind": "decision", keyActiveEdgeIDs: []any{}}),
		"phase transition skipping revisions": {"event_kind": "phase-transition", keyPhaseRevision: json.Number("2")},
		"duplicate membership":                merged(action, map[string]any{"event_kind": "decision", keyActiveComponentIDs: []any{"sim", "sim"}}),
		"duplicate event identity":            merged(action, map[string]any{"event_kind": "decision", keyEventID: initial[keyEventID]}),
		"foreign run":                         merged(action, map[string]any{"event_kind": "decision", keyRunID: "run-two"}),
	}
	for name, changes := range cases {
		if mixedHistoryValid(chainDocument(initial, withEvent(initial, changes))) {
			t.Errorf("%s: the history is valid", name)
		}
	}
	if !mixedHistoryValid(chainDocument(initial, withEvent(initial, map[string]any{"event_kind": "phase-transition", keyPhaseRevision: json.Number("1"), keyActiveEdgeIDs: []any{}}))) {
		t.Error("a single phase transition is invalid")
	}
}

func TestMixedHistoryRequiresAFoldedStateForEachRun(t *testing.T) {
	initial, document := initialCompositionDocument()
	states := requireType[map[string]any](t, document["mixed_composition_states"])
	cases := map[string]func(){
		"stale head": func() { requireType[map[string]any](t, states["run-one"])["history_head"] = "composition:other" },
		"state without history": func() {
			states["run-two"] = foldedState(initial)
		},
		"changed fold": func() { requireType[map[string]any](t, states["run-one"])[keyPhaseID] = "phase-two" },
		"empty history": func() {
			document["mixed_composition_history"] = map[string]any{"run-one": []any{}}
		},
		"later activation": func() {
			second := withEvent(initial, nil)
			second["event_kind"] = "phase-activated"
			document["mixed_composition_history"] = map[string]any{"run-one": []any{initial, second}}
			states["run-one"] = foldedState(second)
		},
	}
	for name, change := range cases {
		initial, document = initialCompositionDocument()
		states = requireType[map[string]any](t, document["mixed_composition_states"])
		change()
		if mixedHistoryValid(document) {
			t.Errorf("%s: the history is valid", name)
		}
	}
	oversized := make([]any, maxMixedHistoryEvents+1)
	_, document = initialCompositionDocument()
	document["mixed_composition_history"] = map[string]any{"run-one": oversized}
	if mixedHistoryValid(document) {
		t.Error("an oversized history is valid")
	}
}
