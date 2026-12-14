package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestReferencePathOperationKeepsClosedBoundedInputs(t *testing.T) {
	for _, raw := range []string{`{}`, `{"paths":null}`, `{"paths":[null]}`, `{"paths":[1]}`, `{"paths":["a","a"]}`, `{"paths":[],"extra":true}`, `{"paths":[` + strings.Repeat(`"a",`, 512) + `"b"]}`} {
		fields, err := observationObject([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = parseReferencePaths(fields); err == nil {
			t.Fatalf("invalid path request accepted: %s", raw)
		}
	}
	request := `{"version":1,"operation":"observe-reference-paths","input":{"paths":["nodes.*.features[]","nodes.*.missing"]}}`
	parsed, err := readObservation(strings.NewReader(request))
	if err != nil {
		t.Fatal(err)
	}
	result, err := observe(t.Context(), parsed)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(result.Result)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Paths map[string]bool `json:"paths"`
	}
	if err = json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Paths) != 2 || !got.Paths["nodes.*.features[]"] || got.Paths["nodes.*.missing"] {
		t.Fatalf("model membership = %s", raw)
	}
}

func TestReferencePathObservationPreservesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := observe(ctx, observationInput{operation: referencePathsOp}); err == nil {
		t.Fatal("cancelled empty path observation succeeded")
	}
}
