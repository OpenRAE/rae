package parity

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRetiredNamesCompareExactly(t *testing.T) {
	const retired = "implementations/python/packages/raes/language_service.py"
	const current = "implementations/go/internal/sdl/authoring/editor.go"
	want := json.RawMessage(`{"refs":["` + retired + `"],"id":"one"}`)
	for _, tc := range []struct {
		name, command, got string
		equal              bool
	}{
		{"current name", "raes_agent_guidance", `{"refs":["` + current + `"],"id":"one"}`, true},
		{"retired name", "raes_agent_guidance", string(want), false},
		{"other name", "raes_agent_guidance", `{"refs":["implementations/go/other.go"],"id":"one"}`, false},
		{"other field", "raes_agent_guidance", `{"refs":["` + current + `"],"id":"two"}`, false},
		{"other command", "sdl_validate", `{"refs":["` + current + `"],"id":"one"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			diff, err := compareCaseResults(Case{Surface: "mcp", Command: tc.command}, want, json.RawMessage(tc.got))
			if err != nil || (diff == "") != tc.equal {
				t.Fatalf("difference %q, error %v, want equal %v", diff, err, tc.equal)
			}
		})
	}
}

func TestRetiredNamesAreRecordedAndReplaced(t *testing.T) {
	names, err := retiredNames()
	if err != nil {
		t.Fatal(err)
	}
	var recorded strings.Builder
	cases, err := loadTestCases()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if namesRetiredSources(c) {
			recorded.Write(expectedResult(t, c))
		}
	}
	for name, current := range names {
		quoted, err := json.Marshal(name)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(recorded.String(), string(quoted)) {
			t.Errorf("no recorded result has %q", name)
		}
		if strings.Contains(current, "python") || strings.HasSuffix(current, ".py") {
			t.Errorf("the current name %q is a retired source", current)
		}
	}
}
