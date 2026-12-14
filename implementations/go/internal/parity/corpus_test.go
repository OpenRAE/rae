package parity

import (
	"encoding/json"
	"maps"
	"os"
	"slices"
	"strconv"
	"testing"
)

// TestCorpus checks each command that has a runner against the corpus. It
// skips each command without a runner, so its output reports the commands
// that the Go implementation does not cover yet. Commands and cases are
// independent, so they run in parallel.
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
	var inventory struct {
		Implemented []string `json:"implemented"`
	}
	if err = decodeFile(os.DirFS("."), "runner-inventory.json", &inventory); err != nil {
		t.Fatalf("read implemented inventory: %v", err)
	}
	complete := false
	if value, ok := os.LookupEnv("RAES_PARITY_REQUIRE_COMPLETE"); ok {
		complete, err = strconv.ParseBool(value)
		if err != nil {
			t.Fatalf("RAES_PARITY_REQUIRE_COMPLETE: %v", err)
		}
	}
	if err := checkCoverage(cases, registered, inventory.Implemented, complete); err != nil {
		t.Fatal(err)
	}
	for _, key := range slices.Sorted(maps.Keys(byKey)) {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			run, ok := registered[key]
			if !ok {
				t.Skipf("no Go runner covers %q (%d cases)", key, len(byKey[key]))
			}
			checkCases(t, run, byKey[key])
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
	// The approved #2116 cutover refuses old revision contexts. Preserve the
	// original recorded verdict and input bytes; compare the current refusal.
	if c.Key() == "schema validate" && len(c.Args) == 1 && c.Args[0] == "sdl-semantic-migration-context-v1" {
		var context struct {
			Target string `json:"target_revision"`
		}
		if json.Unmarshal(c.Files["payload.json"], &context) == nil && context.Target == "raes-progressive-semantics/v1" {
			return json.RawMessage(`{"valid":false}`)
		}
	}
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

func TestCurrentOnlyRevisionExpectationKeepsOtherCases(t *testing.T) {
	for _, test := range []struct{ contract, revision, want string }{
		{"sdl-semantic-migration-context-v1", "raes-progressive-semantics/v1", `{"valid":false}`},
		{"sdl-semantic-migration-context-v1", "raes-progressive-semantics/v2", `{"valid":true}`},
		{"another-contract-v1", "raes-progressive-semantics/v1", `{"valid":true}`},
	} {
		c := Case{Surface: "schema", Command: "validate", Args: []string{test.contract}, Files: map[string][]byte{"payload.json": []byte(`{"target_revision":"` + test.revision + `"}`)}, Result: json.RawMessage(`{"valid":true}`)}
		if string(expectedResult(t, c)) != test.want {
			t.Fatal("revision expectation changed an unrelated case")
		}
	}
}

// governedProse reports a recorded MCP prose refusal with a maintainer decision.
func governedProse(result json.RawMessage) bool {
	var governed struct {
		Decision string `json:"decision"`
	}
	return json.Unmarshal(result, &governed) == nil && governed.Decision == "maintainer-1786-2026-11-29"
}
