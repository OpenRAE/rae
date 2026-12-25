package value

import (
	"encoding/json"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestDecodeExactKeepsNumberText(t *testing.T) {
	t.Parallel()
	var got struct {
		Value any `json:"value"`
	}
	if err := DecodeExact([]byte(`{"value":[1.0,12345678901234567890,"it's"]}`), &got); err != nil {
		t.Fatal(err)
	}
	if difference := cmp.Diff([]any{json.Number("1.0"), json.Number("12345678901234567890"), "it's"}, got.Value); difference != "" {
		t.Fatal(difference)
	}
	var empty any = "kept"
	if err := DecodeExact([]byte("null"), &empty); err != nil || empty != nil {
		t.Fatalf("null = %v, %v", empty, err)
	}
}

func TestDecodeExactRefusesInvalidText(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"", "{", "1 2", `{"value":1}x`} {
		var got any
		if err := DecodeExact([]byte(text), &got); err == nil {
			t.Errorf("%q decoded to %v", text, got)
		}
	}
	var typed struct {
		Value string `json:"value"`
	}
	if err := DecodeExact([]byte(`{"value":1}`), &typed); err == nil {
		t.Error("a number became text")
	}
}
