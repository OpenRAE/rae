package validation

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func compileRaw(t *testing.T, raw map[string]any) *jsonschema.Schema {
	t.Helper()
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("urn:test", raw); err != nil {
		t.Fatal(err)
	}
	schema, err := compiler.Compile("urn:test")
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func object(properties map[string]any, required ...string) map[string]any {
	names := make([]any, 0, len(required))
	for _, name := range required {
		names = append(names, name)
	}
	return map[string]any{"type": "object", "properties": properties, "required": names, "additionalProperties": false}
}

func locations(t *testing.T, raw map[string]any, value any) []string {
	t.Helper()
	failure := compileRaw(t, raw).Validate(value)
	if failure == nil {
		t.Fatalf("Validate(%v) error = nil, want a failure", value)
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	pointers, _, _ := failureLocations(failure, raw, value, encoded, false)
	return pointers
}

func TestFailureLocationsSelectTheTaggedMember(t *testing.T) {
	raw := map[string]any{
		"$defs": map[string]any{
			"Exact": object(map[string]any{"posture": map[string]any{"const": "exact"}, "count": map[string]any{"type": "integer"}}, "posture", "count"),
			"Open":  object(map[string]any{"posture": map[string]any{"const": "open"}}, "posture"),
		},
		"type": "object",
		"properties": map[string]any{"parallelism": map[string]any{"anyOf": []any{
			map[string]any{
				"discriminator": map[string]any{"propertyName": "posture", "mapping": map[string]any{"exact": "#/$defs/Exact", "open": "#/$defs/Open"}},
				"oneOf":         []any{map[string]any{"$ref": "#/$defs/Open"}, map[string]any{"$ref": "#/$defs/Exact"}},
			},
			map[string]any{"type": "null"},
		}}},
	}
	value := map[string]any{"parallelism": map[string]any{"posture": "exact", "count": "two"}}
	if got, want := locations(t, raw, value), []string{"/parallelism/exact/count"}; !slices.Equal(got, want) {
		t.Errorf("failureLocations() = %q, want %q", got, want)
	}
	value = map[string]any{"parallelism": map[string]any{"posture": "unknown"}}
	if got, want := locations(t, raw, value), []string{"/parallelism"}; !slices.Equal(got, want) {
		t.Errorf("failureLocations(unknown tag) = %q, want %q", got, want)
	}
}

func TestFailureLocationsIgnoreOnlyTheOptionalNullMember(t *testing.T) {
	raw := map[string]any{"type": "object", "properties": map[string]any{
		"port": map[string]any{"anyOf": []any{map[string]any{"type": "integer"}, map[string]any{"type": "null"}}},
	}}
	if got, want := locations(t, raw, map[string]any{"port": "x"}), []string{"/port"}; !slices.Equal(got, want) {
		t.Errorf("failureLocations() = %q, want %q", got, want)
	}
}

func TestFailureLocationsPlaceConditionalRulesAtTheirModel(t *testing.T) {
	raw := map[string]any{
		"type": "object",
		"properties": map[string]any{"reset": map[string]any{
			"type": "object",
			"allOf": []any{map[string]any{
				"if":   map[string]any{"properties": map[string]any{"mode": map[string]any{"const": "memory"}}},
				"else": map[string]any{"properties": map[string]any{"authority": map[string]any{"type": "null"}}},
			}},
		}},
	}
	value := map[string]any{"reset": map[string]any{"mode": "none", "authority": "x"}}
	if got, want := locations(t, raw, value), []string{"/reset"}; !slices.Equal(got, want) {
		t.Errorf("failureLocations() = %q, want %q", got, want)
	}
}

func TestMemberTargetForTheSelectedMixedControlForm(t *testing.T) {
	members := []any{map[string]any{"$ref": "#/$defs/MixedControlParticipantOperation"}, map[string]any{"$ref": "#/$defs/MixedControlPolicy"}}
	tests := []struct {
		value      any
		target     string
		tag        string
		selectable bool
	}{
		{map[string]any{}, "#/$defs/MixedControlParticipantOperation", "fixed-coordinate-v1", true},
		{map[string]any{"semantics": "mixed-control-policy-occurrence/rev1"}, "#/$defs/MixedControlPolicy", "mixed-control-policy-occurrence/rev1", true},
		{map[string]any{"semantics": "other"}, "", "other", true},
	}
	for _, tt := range tests {
		target, tag, ok := memberTarget(map[string]any{}, members, tt.value)
		if target != tt.target || tag != tt.tag || ok != tt.selectable {
			t.Errorf("memberTarget(%v) = %q, %q, %v; want %q, %q, %v", tt.value, target, tag, ok, tt.target, tt.tag, tt.selectable)
		}
	}
	if _, _, ok := memberTarget(nil, nil, map[string]any{}); ok {
		t.Error("memberTarget(no members) selects a member, want none")
	}
	if _, _, ok := memberTarget(nil, []any{map[string]any{"$ref": "#/$defs/Other"}}, map[string]any{}); ok {
		t.Error("memberTarget(untagged union) selects a member, want none")
	}
}

func TestAtMemberKeepsTheCause(t *testing.T) {
	cause := errors.New("cause")
	err := AtMember(cause, "outputs", "0", "path")
	if !errors.Is(err, cause) || err.Error() != "cause" {
		t.Errorf("AtMember() = %v, want an error that wraps the cause", err)
	}
	if AtMember(nil, "x") != nil {
		t.Error("AtMember(nil) != nil")
	}
	if got := InstancePointers(located(cause, "/a~1b")); !slices.Equal(got, []string{"/a~1b"}) {
		t.Errorf("InstancePointers() = %q", got)
	}
	if InstancePointers(cause) != nil {
		t.Error("InstancePointers(unlocated) != nil")
	}
}

func TestUnionMembersIndexesDiscriminatorMappings(t *testing.T) {
	raw := map[string]any{"$defs": map[string]any{"U": map[string]any{
		"discriminator": map[string]any{"propertyName": "kind", "mapping": map[string]any{"a": "#/$defs/A"}},
	}}}
	if got := unionMembers(raw); got["#/$defs/A"] != "kind" || len(got) != 1 {
		t.Errorf("unionMembers() = %v", got)
	}
}

func TestFailureLocationsNameMissingAndUndeclaredFields(t *testing.T) {
	raw := map[string]any{"type": "object", "properties": map[string]any{"policy": object(map[string]any{
		"b": map[string]any{"type": "string"}, "a": map[string]any{"type": "string"},
	}, "b", "a")}}
	value := map[string]any{"policy": map[string]any{"z": 1, "y": 2}}
	if got, want := locations(t, raw, value), []string{"/policy/b", "/policy/a", "/policy/y", "/policy/z"}; !slices.Equal(got, want) {
		t.Errorf("failureLocations() = %q, want %q", got, want)
	}
}

func TestFailureLocationsKeepModelRulesBehindFieldFailures(t *testing.T) {
	model := object(map[string]any{"mode": map[string]any{"type": "string"}, "steps": map[string]any{"type": "array"}}, "mode")
	model["allOf"] = []any{map[string]any{
		"if":   map[string]any{"properties": map[string]any{"mode": map[string]any{"const": "scripted"}}},
		"then": map[string]any{"required": []any{"steps"}},
	}}
	raw := map[string]any{"type": "object", "properties": map[string]any{"policy": model}}
	if got, want := locations(t, raw, map[string]any{"policy": map[string]any{"mode": "scripted"}}), []string{"/policy"}; !slices.Equal(got, want) {
		t.Errorf("failureLocations(model rule) = %q, want %q", got, want)
	}
	if got, want := locations(t, raw, map[string]any{"policy": map[string]any{"mode": "scripted", "extra": 1}}), []string{"/policy/extra"}; !slices.Equal(got, want) {
		t.Errorf("failureLocations(field and model rule) = %q, want %q", got, want)
	}
}

func TestFailureLocationsPlaceForbiddenMembersAtTheirModel(t *testing.T) {
	raw := map[string]any{"type": "object", "properties": map[string]any{"condition": map[string]any{
		"type": "object", "properties": map[string]any{"terminal_reason": false},
	}}}
	if got, want := locations(t, raw, map[string]any{"condition": map[string]any{"terminal_reason": "x"}}), []string{"/condition"}; !slices.Equal(got, want) {
		t.Errorf("failureLocations() = %q, want %q", got, want)
	}
}

func TestMemberOrderReadsDataOrder(t *testing.T) {
	data := []byte(`{"a": [{"z": 1, "b": {"x": 1}, "c": 2}]}`)
	if got, want := memberOrder(data, []string{"a", "0"}), []string{"z", "b", "c"}; !slices.Equal(got, want) {
		t.Errorf("memberOrder() = %q, want %q", got, want)
	}
	if memberOrder(data, []string{"missing"}) != nil || memberOrder(data, []string{"a", "1"}) != nil {
		t.Error("memberOrder(absent location) != nil")
	}
}

func TestPlaceholderRuleNeedsAPlaceholder(t *testing.T) {
	for value, want := range map[string]string{"${name}": "", "x": "/id"} {
		raw := map[string]any{"type": "object", "properties": map[string]any{"id": map[string]any{"not": map[string]any{"pattern": regexp.QuoteMeta(value)}}}}
		instance := map[string]any{"id": value}
		encoded, err := json.Marshal(instance)
		if err != nil {
			t.Fatal(err)
		}
		pointers, _, _ := failureLocations(compileRaw(t, raw).Validate(instance), raw, instance, encoded, true)
		if !slices.Equal(pointers, []string{want}) {
			t.Errorf("failureLocations(%q) = %q, want [%q]", value, pointers, want)
		}
	}
}
