package admission

import (
	"encoding/json"
	"strings"
	"testing"
)

// SCE-003: each verdict comes from the Python reference models. The published
// contracts must refuse the same policies, decisions and interventions.
func TestDifficultyModelsMatchIndependentPython(t *testing.T) {
	t.Parallel()
	var reference struct {
		Documents map[string]json.RawMessage
		Cases     []struct {
			Name, Contract string
			Changes        []struct {
				Path  string
				Value json.RawMessage
			}
			Admitted bool
		}
	}
	readFullReferenceJSON(t, "testdata/difficulty-model-verdicts.json", &reference)
	if len(reference.Cases) != 57 {
		t.Fatal("difficulty model inventory changed", len(reference.Cases))
	}
	v := boundTestOwner(t)
	for _, c := range reference.Cases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			document := decodeRuleObject(t, string(reference.Documents[c.Contract]))
			for _, change := range c.Changes {
				var replacement any
				if err := decodeExact(change.Value, &replacement); err != nil {
					t.Fatal(err)
				}
				document = changedValue(t, document, strings.Split(change.Path, "/"), replacement, false)
			}
			raw, err := json.Marshal(document)
			if err != nil {
				t.Fatal(err)
			}
			if err := v.CheckPortable(c.Contract, raw, difficultyLimits()); (err == nil) != c.Admitted {
				t.Fatalf("CheckPortable() error = %v; reference admitted = %v", err, c.Admitted)
			}
		})
	}
}
