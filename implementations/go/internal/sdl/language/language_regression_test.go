package language

import (
	"encoding/json"
	"strings"
	"testing"
)

// An alias cycle in an untrusted buffer once made the reference search expand
// without bound and exhaust memory. The structural check now refuses it first.
func TestRegressionReferencesRefuseAliasCycles(t *testing.T) {
	source := []byte("name: alias-cycle\nnodes: &nodes\n  switch:\n    type: switch\n    roles: *nodes\n")
	_, err := newService(t).References(t.Context(), Request{Source: source}, "switch")
	if reasons := refusalReasons(t, err); !strings.Contains(reasons, "sdl.alias_cycle") {
		t.Errorf("References(alias cycle) findings = %s, want sdl.alias_cycle", reasons)
	}
}

// An edit kept an empty sequence and an integral float as the reference
// safe-dump writes them, not as null and an integer.
func TestRegressionEditKeepsEmptySequencesAndFloats(t *testing.T) {
	source := []byte("name: edit\nnodes:\n  sw:\n    type: compute\n    resources: {ram: 1 gib, cpu: 1}\n    services: []\nscripts:\n  s:\n    start_time: 0\n    end_time: 10\n    speed: 1.0\n    events: {}\n")
	got, err := newService(t).ApplyEdit(t.Context(), Request{Source: source}, Edit{Operation: "set", Pointer: "/description", Value: json.RawMessage(`"x"`)})
	if err != nil {
		t.Fatal(err)
	}
	content := string(got.Content)
	if !strings.Contains(content, "services: []") || !strings.Contains(content, "speed: 1.0") {
		t.Errorf("ApplyEdit() content = %q, want services: [] and speed: 1.0", content)
	}
}
