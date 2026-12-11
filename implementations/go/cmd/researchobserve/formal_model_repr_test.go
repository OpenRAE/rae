package main

import (
	"encoding/json"
	"testing"
)

func TestFormalRepresentationPreservesPythonContainersAndDefaults(t *testing.T) {
	t.Parallel()
	scalar := formalReprShape{Kind: "scalar"}
	layout := formalReprLayout{Models: map[string][]formalReprField{
		"Item": {{Name: "value", Repr: true, Serialized: true, Shape: scalar, HasDefault: true, Default: "fallback"}, {Name: "hidden", Shape: scalar}},
	}}
	for _, test := range []struct {
		name  string
		shape formalReprShape
		value any
		want  string
	}{
		{"null", scalar, nil, "None"},
		{"true", scalar, true, "True"}, {"false", scalar, false, "False"},
		{"integer", scalar, json.Number("9007199254740993"), "9007199254740993"},
		{"float", scalar, 1.25, "1.25"},
		{"list", formalReprShape{Kind: formalListKind, Item: &scalar}, []any{"x"}, "['x']"},
		{"empty-tuple", formalReprShape{Kind: "tuple", Item: &scalar}, []any{}, "()"},
		{"singleton-tuple", formalReprShape{Kind: "tuple", Item: &scalar}, []any{"x"}, "('x',)"},
		{"mapping", formalReprShape{Kind: "dict", Item: &scalar}, map[string]any{"b": false, "a": true}, "{'a': True, 'b': False}"},
		{"enum", formalReprShape{Kind: "enum", Name: "Choice", Members: map[string]string{"x": "X"}}, "x", "<Choice.X: 'x'>"},
		{"model-default", formalReprShape{Kind: formalModelKind, Name: "Item"}, map[string]any{}, "Item(value='fallback')"},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := layout.value(test.shape, test.value, 0)
			if err != nil || got != test.want {
				t.Fatalf("representation = %q, %v; want %q", got, err, test.want)
			}
		})
	}
	filled, err := layout.fill(formalReprShape{Kind: formalModelKind, Name: "Item"}, map[string]any{"hidden": "private"}, 0)
	if err != nil || len(formalObject(filled)) != 1 || formalObject(filled)["value"] != "fallback" {
		t.Fatalf("serialized defaults or excluded members differ: %v, %v", filled, err)
	}
}

func TestFormalRepresentationRejectsUnknownShapesAndExcessDepth(t *testing.T) {
	t.Parallel()
	scalar := formalReprShape{Kind: "scalar"}
	unknown := formalReprShape{Kind: "unknown"}
	layout := formalReprLayout{Models: map[string][]formalReprField{
		"Required": {{Name: "value", Repr: true, Serialized: true, Shape: scalar}},
		"BadChild": {{Name: "value", Repr: true, Serialized: true, Shape: unknown}},
	}}
	for _, test := range []struct {
		name  string
		shape formalReprShape
		value any
		depth int
	}{
		{"depth", scalar, "x", 129},
		{"unknown-kind", unknown, "x", 0},
		{"unknown-model", formalReprShape{Kind: formalModelKind, Name: "Unknown"}, map[string]any{}, 0},
		{"model-type", formalReprShape{Kind: formalModelKind, Name: "Required"}, "x", 0},
		{"missing-field", formalReprShape{Kind: formalModelKind, Name: "Required"}, map[string]any{}, 0},
		{"model-child", formalReprShape{Kind: formalModelKind, Name: "BadChild"}, map[string]any{"value": "x"}, 0},
		{"scalar-type", scalar, map[string]any{}, 0},
		{"enum-value", formalReprShape{Kind: "enum", Members: map[string]string{"x": "X"}}, "other", 0},
		{"mapping-type", formalReprShape{Kind: "dict", Item: &scalar}, []any{}, 0},
		{"mapping-item", formalReprShape{Kind: "dict"}, map[string]any{}, 0},
		{"mapping-child", formalReprShape{Kind: "dict", Item: &unknown}, map[string]any{"x": "y"}, 0},
		{"sequence-type", formalReprShape{Kind: formalListKind, Item: &scalar}, "x", 0},
		{"sequence-item", formalReprShape{Kind: formalListKind}, []any{}, 0},
		{"sequence-child", formalReprShape{Kind: formalListKind, Item: &unknown}, []any{"x"}, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := layout.value(test.shape, test.value, test.depth); err == nil {
				t.Fatal("unsupported representation was admitted")
			}
			if _, err := layout.fill(test.shape, test.value, test.depth); err == nil && test.shape.Kind != "enum" {
				t.Fatal("unsupported serialized model was admitted")
			}
		})
	}
}
