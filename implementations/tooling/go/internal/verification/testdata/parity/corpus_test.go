package parity

import (
	"encoding/json"
	"os"
	"testing"
)

// TestCorpus checks each SDL command against the corpus. It fails when a
// recorded command has no owner. Commands and cases are independent, so they run in
// parallel.
func TestCorpus(t *testing.T) {
	cases, err := loadTestCases()
	if err != nil {
		t.Fatalf("Load(testdata) error = %v", err)
	}
	if err = checkCorpusInventory(os.DirFS("testdata"), cases); err != nil {
		t.Fatal(err)
	}
	byKey := map[string][]Case{}
	for _, c := range cases {
		byKey[c.Key()] = append(byKey[c.Key()], c)
	}
	registered := runners()
	var inventory runnerInventory
	if err = decodeFile(os.DirFS("."), "runner-inventory.json", &inventory); err != nil {
		t.Fatalf("read implemented inventory: %v", err)
	}
	if err := checkCoverage(cases, registered, inventory); err != nil {
		t.Fatal(err)
	}
	if !hexDigest(inventory.RuntimeComparison, 40) {
		t.Fatal("the runtime keys do not name their last comparison")
	}
	for _, key := range inventory.Implemented {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			checkCases(t, registered[key], byKey[key])
		})
	}
}

// checkCases runs each case in parallel and compares its result with the
// recorded result. A runner must be safe for concurrent cases.
func checkCases(t *testing.T, run Runner, cases []Case) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			got, err := run(t.Context(), c)
			if err != nil {
				t.Fatalf("run(%s) error = %v", c.Name, err)
			}
			diff, err := compareCaseResults(c, expectedResult(t, c), got)
			if err != nil {
				t.Fatalf("compareResults() error = %v", err)
			}
			if diff != "" {
				t.Errorf("run(%s) result mismatch (-want +got):\n%s", c.Name, diff)
			}
		})
	}
}

func expectedResult(t *testing.T, c Case) json.RawMessage {
	t.Helper()
	expected := c.Result
	decision := ""
	switch c.Key() {
	case "primitive ingress-exception":
		decision = "maintainer-1822-2026-11-02"
	case "shared carrier":
		decision = "maintainer-1779-2026-10-31"
	}
	if c.Surface == "mcp" && governedProse(expected) {
		// A reference prose refusal that parses as YAML is free text, not machine data.
		decision = "maintainer-1786-2026-11-29"
	}
	if decision != "" {
		var governed struct {
			Decision  string          `json:"decision"`
			Go        json.RawMessage `json:"go"`
			Reference json.RawMessage `json:"reference"`
		}
		if err := json.Unmarshal(expected, &governed); err != nil {
			t.Fatal(err)
		}
		if governed.Decision != decision || len(governed.Reference) == 0 {
			t.Fatal("compatibility case has no approved decision or reference outcome")
		}
		expected = governed.Go
	}
	return expected
}

// governedProse reports a recorded MCP prose refusal with a maintainer decision.
func governedProse(result json.RawMessage) bool {
	var governed struct {
		Decision string `json:"decision"`
	}
	return json.Unmarshal(result, &governed) == nil && governed.Decision == "maintainer-1786-2026-11-29"
}
