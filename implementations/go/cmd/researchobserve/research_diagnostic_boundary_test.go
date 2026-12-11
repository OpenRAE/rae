package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestClaimDiagnosticPreservesPythonPreviewAndBounds(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name  string
		value any
		want  string
	}{
		{"null", nil, "None"}, {"true", true, "True"}, {"false", false, "False"},
		{"number", json.Number("1.25"), "1.25"},
		{"nested", map[string]any{"a": []any{nil, false}}, "{'a': [None, False]}"},
		{"single-quote", "can't", `"can't"`},
		{"both-quotes", `"can't"`, `'"can\'t"'`},
		{"controls", "a\n\r\t\x01\x7f\\", `'a\n\r\t\x01\x7f\\'`},
	} {
		t.Run(test.name, func(t *testing.T) {
			raw, err := json.Marshal(test.value)
			if err != nil {
				t.Fatal(err)
			}
			var preview claimPreview
			decoder := json.NewDecoder(strings.NewReader(string(raw)))
			decoder.UseNumber()
			if err = preview.value(decoder); err != nil || preview.text() != test.want {
				t.Fatalf("preview = %q, %v; want %q", preview.text(), err, test.want)
			}
		})
	}
	var preview claimPreview
	preview.add(strings.Repeat("a", 25) + strings.Repeat("b", 60) + strings.Repeat("c", 24))
	if got, want := preview.text(), strings.Repeat("a", 25)+"..."+strings.Repeat("c", 24); got != want {
		t.Fatalf("bounded preview = %q; want %q", got, want)
	}
	if got := claimDiagnostic([]byte("{"), "refused"); got != "refused" {
		t.Fatalf("malformed preview changed the refusal: %q", got)
	}
}

func TestWitnessDiagnosticPointersKeepPresenceAndRedactionRules(t *testing.T) {
	t.Parallel()
	document := map[string]any{"objects": []any{map[string]any{"a/b": map[string]any{"~x": nil}}}, "scalar": true}
	for _, test := range []struct {
		pointer string
		present bool
	}{
		{"/objects/0/a~1b/~0x", true}, {"/objects/0/missing", false},
		{"/objects/-1", false}, {"/objects/1", false}, {"/objects/not-an-index", false},
		{"/scalar/child", false}, {"", true},
	} {
		t.Run(test.pointer, func(t *testing.T) {
			if got := witnessPresent(document, witnessPointer(test.pointer)); got != test.present {
				t.Fatalf("presence = %t; want %t", got, test.present)
			}
		})
	}
	for _, test := range []struct {
		pointer, kind, want string
	}{
		{"", "missing", "<root>"}, {"/objects/0", "missing", "objects.0"},
		{"/untrusted/0", "extra_forbidden", "<field>.0"},
		{"/unsafe~1name", "value_error", "<field>"},
		{"/" + strings.Repeat("x", 65), "value_error", "<field>"},
	} {
		if got := witnessLocation(witnessPointer(test.pointer), test.kind); got != test.want {
			t.Errorf("location = %q; want %q", got, test.want)
		}
	}
	if got := witnessFailureType(document, []string{"missing"}, false, false); got != "missing" {
		t.Errorf("missing value kind = %q", got)
	}
	if got := witnessFailureType(document, []string{"scalar"}, false, true); got != "string_pattern_mismatch" {
		t.Errorf("identifier value kind = %q", got)
	}
	if got := witnessDiagnostic("fixture", []byte("null"), errors.New("refused")); !strings.Contains(got, "<root> (value_error)") {
		t.Errorf("root diagnostic = %q", got)
	}
}
