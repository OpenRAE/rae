package main

import (
	"encoding/json"
	"testing"
)

func TestSourceFieldsNeedAKindForTheirOperation(t *testing.T) {
	kind := func(value string) map[string]json.RawMessage {
		return map[string]json.RawMessage{"kind": json.RawMessage(`"` + value + `"`)}
	}
	for _, test := range []struct {
		operation string
		fields    map[string]json.RawMessage
		count     int
	}{
		{expExampleOp, nil, 2},
		{portableSDLOp, kind("parse"), 3},
		{portableSDLOp, map[string]json.RawMessage{"kind": json.RawMessage(`"compile"`), "case_id": json.RawMessage(`"case-1"`)}, 4},
		{"observe-sdl-example", kind("fragment"), 3},
	} {
		request := observationInput{operation: test.operation}
		if count, err := parseSourceFields(&request, test.fields); err != nil || count != test.count {
			t.Fatalf("%s %v = %d, %v, want %d", test.operation, test.fields, count, err, test.count)
		}
	}
	for _, test := range []struct {
		operation string
		fields    map[string]json.RawMessage
	}{
		{portableSDLOp, kind("scenario")},
		{portableSDLOp, map[string]json.RawMessage{"kind": json.RawMessage(`"parse"`), "case_id": json.RawMessage(`1`)}},
		{"observe-sdl-example", kind("parse")},
	} {
		request := observationInput{operation: test.operation}
		if _, err := parseSourceFields(&request, test.fields); err == nil {
			t.Fatalf("%s %v was admitted", test.operation, test.fields)
		}
	}
}
