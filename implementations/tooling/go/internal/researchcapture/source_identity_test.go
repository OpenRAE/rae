package researchcapture

import (
	"strings"
	"testing"
)

func TestRecordedSourceIdentityKeepsTheHistoricalBoundary(t *testing.T) {
	t.Parallel()
	valid := `{"profile":"python-reference-source/v2","base_revision":"` + strings.Repeat("a", 40) + `","checkout_state":"modified","implementation_digest":"` + strings.Repeat("b", 64) + `"}`
	for _, spec := range []struct {
		name, input string
		valid       bool
	}{
		{"recorded", valid, true},
		{"legacy", strings.Replace(valid, "/v2", "/v1", 1), true},
		{"unknown-profile", strings.Replace(valid, "python-reference-source", "other", 1), false},
		{"invalid-commit", strings.Replace(valid, strings.Repeat("a", 40), "branch-name", 1), false},
		{"invalid-digest", strings.Replace(valid, strings.Repeat("b", 64), "old", 1), false},
		{"invalid-posture", strings.Replace(valid, "modified", "unknown", 1), false},
		{"unknown-member", strings.TrimSuffix(valid, "}") + `,"current":true}`, false},
		{"duplicate", strings.TrimSuffix(valid, "}") + `,"profile":"python-reference-source/v2"}`, false},
		{"missing", `null`, false},
	} {
		t.Run(spec.name, func(t *testing.T) {
			if got := RecordedSourceValid([]byte(spec.input)); got != spec.valid {
				t.Fatalf("recorded source valid = %t, want %t", got, spec.valid)
			}
		})
	}
}
