package provider_test

import (
	"encoding/json"
	"testing"
)

// requireType returns input as T and fails the test for another type.
//
//nolint:ireturn // Each use returns its requested concrete test value.
func requireType[T any](tb testing.TB, input any) T {
	tb.Helper()
	result, ok := input.(T)
	if !ok {
		tb.Fatalf("unexpected value type %T", input)
	}
	return result
}

// requireJSON returns the JSON encoding of input and fails the test on an error.
func requireJSON(tb testing.TB, input any) []byte {
	tb.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		tb.Fatal(err)
	}
	return raw
}
