package realization

import (
	"encoding/json"
	"testing"
)

func TestNumberReadsEachJSONNumberForm(t *testing.T) {
	for _, value := range []any{json.Number("1.5"), 3, int64(4), 2.25} {
		if _, ok := number(value); !ok {
			t.Fatalf("%v (%T) is not a number", value, value)
		}
	}
	for _, value := range []any{"1", json.Number("x"), nil} {
		if _, ok := number(value); ok {
			t.Fatalf("%v (%T) is a number", value, value)
		}
	}
}
