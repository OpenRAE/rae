package admission

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

// The reference model of each nested definition refused these documents.
func TestFragmentsUseTheRulesOfTheirNestedOwner(t *testing.T) {
	raw, err := os.ReadFile("testdata/nested-owner-refusals.json")
	if err != nil {
		t.Fatal(err)
	}
	var refusals []struct {
		Contract   string          `json:"contract"`
		Definition string          `json:"definition"`
		Document   json.RawMessage `json:"document"`
	}
	if err = json.Unmarshal(raw, &refusals); err != nil || len(refusals) == 0 {
		t.Fatalf("the reference has %d refusals: %v", len(refusals), err)
	}
	validator := boundTestOwner(t)
	limits := ingress.Limits{MaxBytes: 1 << 20, MaxDepth: 64}
	for index, tc := range refusals {
		pointer := schemaDefinitionsPrefix + tc.Definition
		if err = validator.CheckModelFragment(tc.Contract, pointer, tc.Document, limits); modelRefusalKind(err) != "refused" {
			t.Errorf("%s case %d: %v", tc.Definition, index, err)
		}
	}
}
