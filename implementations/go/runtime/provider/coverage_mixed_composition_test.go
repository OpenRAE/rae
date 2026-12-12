package provider

import (
	"encoding/json"
	"strings"
	"testing"
)

func mixedCompositionDocument(t *testing.T, edit func(map[string]any)) json.RawMessage {
	t.Helper()
	state := map[string]any{
		"run_id": "run-1", "plan_id": "plan-1", "plan_entry_id": "entry-1", "profile_id": "profile-1",
		"profile_digest": linkDigest, "phase_id": "phase-1", "phase_revision": 0,
		"active_component_ids": []any{"component-1"}, "active_allocation_ids": []any{"allocation-1"},
		"active_edge_ids": []any{}, "history_head": "composition:1",
	}
	if edit != nil {
		edit(state)
	}
	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestMixedCompositionCutsAreBoundedText(t *testing.T) {
	if !validMixedComposition(mixedCompositionDocument(t, nil)) {
		t.Fatal("a valid composition cut was refused")
	}
	long := strings.Repeat("x", 257)
	for name, edit := range map[string]func(map[string]any){
		"unknown member":      func(state map[string]any) { state["extra"] = 1 },
		"no revision":         func(state map[string]any) { delete(state, "phase_revision") },
		"negative revision":   func(state map[string]any) { state["phase_revision"] = -1 },
		"bad profile digest":  func(state map[string]any) { state["profile_digest"] = "profile" },
		"no components":       func(state map[string]any) { state["active_component_ids"] = []any{} },
		"no allocations":      func(state map[string]any) { state["active_allocation_ids"] = []any{} },
		"empty run":           func(state map[string]any) { state["run_id"] = "" },
		"long history head":   func(state map[string]any) { state["history_head"] = long },
		"empty component":     func(state map[string]any) { state["active_component_ids"] = []any{""} },
		"long edge":           func(state map[string]any) { state["active_edge_ids"] = []any{long} },
		"too many components": func(state map[string]any) { state["active_component_ids"] = make([]any, 65) },
	} {
		if validMixedComposition(mixedCompositionDocument(t, edit)) {
			t.Fatalf("%s was accepted", name)
		}
	}
	if validMixedComposition(json.RawMessage(`{"run_id":"` + strings.Repeat("x", 1<<20) + `"}`)) {
		t.Fatal("an oversized composition cut was accepted")
	}
}
