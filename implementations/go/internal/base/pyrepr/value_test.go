package pyrepr

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

type valueVector struct {
	JSON   string          `json:"json"`
	Str    string          `json:"str"`
	Repr   string          `json:"repr"`
	Truthy bool            `json:"truthy"`
	Int    *string         `json:"int"`
	Items  json.RawMessage `json:"items"`
}

func decodeValue(t *testing.T, text string) any {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader([]byte(text)))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

// The reference recorded each conversion; see testdata/reference_values.py.
func TestConversionsMatchRecordedVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/value-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []valueVector
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	for _, v := range vectors {
		t.Run(v.JSON, func(t *testing.T) { v.check(t) })
	}
}

func (v valueVector) check(t *testing.T) {
	t.Helper()
	value := decodeValue(t, v.JSON)
	if got := Str(value); got != v.Str {
		t.Errorf("Str() = %q, want %q", got, v.Str)
	}
	if got := Repr(value); got != v.Repr {
		t.Errorf("Repr() = %q, want %q", got, v.Repr)
	}
	if got := Truthy(value); got != v.Truthy {
		t.Errorf("Truthy() = %v, want %v", got, v.Truthy)
	}
	number, ok := Int(value)
	if got := intText(number, ok); deref(got) != deref(v.Int) {
		t.Errorf("Int() = %v, want %v", deref(got), deref(v.Int))
	}
	items, iterable := Items(value)
	if !iterable {
		items = nil
	}
	got, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	if want := compact(t, v.Items); string(got) != want {
		t.Errorf("Items() = %s, want %s", got, want)
	}
}

// compact returns the Go encoding of recorded JSON.
func compact(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	encoded, err := json.Marshal(decodeValue(t, string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

func intText(value interface{ String() string }, ok bool) *string {
	if !ok {
		return nil
	}
	text := value.String()
	return &text
}

func deref(value *string) string {
	if value == nil {
		return "<nil>"
	}
	return *value
}
