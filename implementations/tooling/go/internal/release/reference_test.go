package release

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// The recorded results come from the verifier that this package replaced.
func TestNativeVerifierMatchesRecordedReference(t *testing.T) {
	raw, err := os.ReadFile("testdata/verifier-reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name     string    `json:"name"`
		Input    string    `json:"input"`
		Code     string    `json:"code"`
		Producer *producer `json:"producer"`
	}
	if err = json.Unmarshal(raw, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("the reference has %d cases: %v", len(cases), err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			parsed, err := parseVerifier([]byte(tc.Input))
			if got := failureCode(err); got != tc.Code {
				t.Fatalf("parseVerifier() code = %q, want %q", got, tc.Code)
			}
			if tc.Producer == nil {
				return
			}
			if diff := cmp.Diff(*tc.Producer, parsed); diff != "" {
				t.Errorf("reference differs (-want +got):\n%s", diff)
			}
		})
	}
}
