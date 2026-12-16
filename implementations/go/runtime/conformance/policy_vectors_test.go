package conformance

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"testing"
)

func TestPolicyDiagnosticCountsMatchIndependentPython(t *testing.T) {
	file, err := os.Open("testdata/policy-judgment-vectors.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	compressed, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := compressed.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	var rows []struct {
		Expectation string `json:"expectation"`
		Released    bool   `json:"released"`
		Refused     bool   `json:"refused"`
		Audited     bool   `json:"audited"`
		Calls       int    `json:"calls"`
		Invalid     bool   `json:"invalid"`
		Mutated     bool   `json:"mutated"`
		Evidence    bool   `json:"evidence"`
		Weaker      bool   `json:"weaker"`
		Failures    int    `json:"failure_count"`
	}
	if err = json.NewDecoder(compressed).Decode(&rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 768 {
		t.Fatalf("finite source matrix has %d cases", len(rows))
	}
	for i, row := range rows {
		measured := policyMeasurement{Released: row.Released, Refused: row.Refused, Audited: row.Audited, BackendCalls: row.Calls, InvalidRecord: row.Invalid, MutatedExisting: row.Mutated, Declared: "exact", Effective: "exact"}
		if row.Evidence {
			measured.EvidenceRefs = []string{"evidence:policy"}
		}
		if row.Weaker {
			measured.Effective = "bounded"
		}
		actual := policyViolations(PolicyCase{Expectation: row.Expectation, ExpectAudit: true}, measured)
		if len(actual) != row.Failures {
			t.Fatalf("source case %d: Go reports %d failures; Python reports %d", i, len(actual), row.Failures)
		}
	}
}
