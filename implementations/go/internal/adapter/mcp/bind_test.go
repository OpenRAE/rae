package mcp

import (
	"encoding/json"
	"runtime"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestBindBooleansFollowTheReferenceRules checks the lax boolean rules that
// the reference argument model applies, as probed on the reference.
func TestBindBooleansFollowTheReferenceRules(t *testing.T) {
	cases := []struct {
		raw  string
		want any
		code string
	}{
		{`true`, true, ""}, {`false`, false, ""}, {`0`, false, ""}, {`1`, true, ""}, {`0.0`, false, ""}, {`1.0`, true, ""},
		{`2`, nil, codeBoolParsing}, {`-1`, nil, codeBoolParsing}, {`2.0`, nil, codeBoolParsing},
		{`0.5`, nil, codeBoolType}, {`1e400`, nil, codeBoolType}, {`1000000000000000000000000000000`, nil, codeBoolType},
		{`-9223372036854775808`, nil, codeBoolParsing}, {`9223372036854775808`, nil, codeBoolType}, {`18446744073709551616`, nil, codeBoolType}, {`1e999999999`, nil, codeBoolType},
		{`"true"`, true, ""}, {`"TRUE"`, true, ""}, {`"Yes"`, true, ""}, {`"oFf"`, false, ""}, {`"1"`, true, ""}, {`"0"`, false, ""},
		{`"t"`, true, ""}, {`"f"`, false, ""}, {`"y"`, true, ""}, {`"n"`, false, ""},
		{`" true"`, nil, codeBoolParsing}, {`"maybe"`, nil, codeBoolParsing}, {`""`, nil, codeBoolParsing}, {`"2"`, nil, codeBoolParsing}, {`"1.0"`, nil, codeBoolParsing}, {`"\"true\""`, nil, codeBoolParsing},
		{`"[1]"`, nil, codeBoolParsing}, {`"{}"`, nil, codeBoolParsing}, {`"null"`, nil, codeBoolParsing},
		{`null`, nil, codeBoolType}, {`[]`, nil, codeBoolType}, {`{}`, nil, codeBoolType},
	}
	properties := []property{{name: "flag", kind: "boolean", fallback: false}}
	for _, c := range cases {
		t.Run(c.raw, func(t *testing.T) {
			bound, codes := bind(properties, json.RawMessage(`{"flag":`+c.raw+`}`))
			if c.code != "" {
				if bound != nil || len(codes) != 1 || codes["flag"] != c.code {
					t.Fatalf("codes = %v, want %s", codes, c.code)
				}
				return
			}
			if bound == nil || bound["flag"] != c.want {
				t.Fatalf("bound = %v (codes %v), want %v", bound, codes, c.want)
			}
		})
	}
}

// TestLargeExponentBindsWithoutALargeInteger keeps the boolean conversion
// small for a short literal with a large exponent.
func TestLargeExponentBindsWithoutALargeInteger(t *testing.T) {
	properties := []property{{name: "flag", kind: "boolean", fallback: false}}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	bind(properties, json.RawMessage(`{"flag":1e999999999}`))
	runtime.ReadMemStats(&after)
	if grown := after.TotalAlloc - before.TotalAlloc; grown > 1<<20 {
		t.Fatalf("binding allocated %d bytes", grown)
	}
}

// TestBindStringsDefaultsAndUnknownArguments checks required, default,
// type and undeclared-argument handling.
func TestBindStringsDefaultsAndUnknownArguments(t *testing.T) {
	properties := []property{{name: "text", kind: "string", required: true}, {name: "flag", kind: "boolean", fallback: false}, {name: "mode", kind: "string", fallback: "basic"}}
	bound, codes := bind(properties, json.RawMessage(`{"text":"x"}`))
	if !cmp.Equal(map[string]any(bound), map[string]any{"text": "x", "flag": false, "mode": "basic"}) {
		t.Fatalf("bound = %v, codes = %v", bound, codes)
	}
	if bound, codes := bind(properties, json.RawMessage(`{"text":"x","unknown":5}`)); bound != nil || len(codes) != 0 {
		t.Fatalf("an undeclared argument was bound: %v, codes = %v", bound, codes)
	}
	for _, raw := range []string{`{"text":5}`, `{"text":null}`, `{"text":true}`, `{"text":[]}`} {
		if bound, codes := bind(properties, json.RawMessage(raw)); bound != nil || codes["text"] != codeStringType {
			t.Errorf("%s: codes = %v", raw, codes)
		}
	}
	if bound, codes := bind(properties, nil); bound != nil || codes["text"] != codeMissing {
		t.Errorf("absent arguments: codes = %v", codes)
	}
	if bound, _ := bind(properties, json.RawMessage(`[1]`)); bound != nil {
		t.Error("an array of arguments was bound")
	}
}

// TestArgumentErrorTextNamesFieldsInSchemaOrder checks the issue #1543
// text: fields in schema order, declared types and codes, never values.
func TestArgumentErrorTextNamesFieldsInSchemaOrder(t *testing.T) {
	properties := []property{{name: "a", kind: "string", required: true}, {name: "b", kind: "boolean"}}
	_, codes := bind(properties, json.RawMessage(`{"b":"do-not-disclose-42"}`))
	got := argumentError("probe", properties, codes)
	want := "Invalid arguments for tool probe: a: expected string (missing); b: expected boolean (bool_parsing)"
	if got != want {
		t.Fatalf("argumentError = %q, want %q", got, want)
	}
	if argumentError("probe", properties, nil) != "Invalid arguments for tool probe: arguments do not match the tool input schema" {
		t.Fatal("unmatched arguments text differs")
	}
}
