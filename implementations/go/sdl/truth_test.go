package sdl_test

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/go/sdl"
)

func truthValues() []sdl.TruthValue {
	return []sdl.TruthValue{sdl.TruthTrue, sdl.TruthFalse, sdl.TruthUnknown, sdl.TruthUnsupported}
}

// truthSequences lists each sequence of up to three outcomes in the order of the recorded table.
func truthSequences() [][]sdl.TruthValue {
	all, previous := [][]sdl.TruthValue{nil}, [][]sdl.TruthValue{nil}
	for range 3 {
		var next [][]sdl.TruthValue
		for _, head := range previous {
			for _, value := range truthValues() {
				next = append(next, append(append([]sdl.TruthValue(nil), head...), value))
			}
		}
		all, previous = append(all, next...), next
	}
	return all
}

func composedTruth(t *testing.T, mode sdl.TruthCompositionMode, threshold *int) string {
	t.Helper()
	codes := map[sdl.TruthValue]string{sdl.TruthTrue: "T", sdl.TruthFalse: "F", sdl.TruthUnknown: "U", sdl.TruthUnsupported: "X"}
	var table strings.Builder
	for _, sequence := range truthSequences() {
		result, err := sdl.ComposeTruth(sequence, mode, threshold)
		if err != nil {
			if result != "" {
				t.Fatalf("a refusal returned %q", result)
			}
			table.WriteString("!")
			continue
		}
		table.WriteString(codes[result])
	}
	return table.String()
}

func TestTruthCompositionMatchesTheReferenceTable(t *testing.T) {
	raw, err := os.ReadFile("testdata/truth-composition-reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference map[string]string
	if err = json.Unmarshal(raw, &reference); err != nil || len(reference) != 18 {
		t.Fatalf("the reference has %d tables: %v", len(reference), err)
	}
	for name, want := range reference {
		mode, text, _ := strings.Cut(name, "/")
		var threshold *int
		if count, parseErr := strconv.Atoi(text); parseErr == nil {
			threshold = &count
		}
		if diff := cmp.Diff(want, composedTruth(t, sdl.TruthCompositionMode(mode), threshold)); diff != "" {
			t.Errorf("%s (-want +got):\n%s", name, diff)
		}
	}
}

func TestSubjectQuantifiersUseTheCompositionTables(t *testing.T) {
	two := 2
	for quantifier, mode := range map[sdl.SubjectQuantifier]sdl.TruthCompositionMode{
		sdl.QuantifyAll: sdl.ComposeAllOf, sdl.QuantifyAny: sdl.ComposeAnyOf, sdl.QuantifyAtLeast: sdl.ComposeAtLeast,
	} {
		for _, threshold := range []*int{nil, &two} {
			for _, sequence := range truthSequences() {
				want, wantErr := sdl.ComposeTruth(sequence, mode, threshold)
				got, err := sdl.QuantifySubjectTruth(sequence, quantifier, threshold)
				if got != want || (err == nil) != (wantErr == nil) {
					t.Fatalf("%s over %v = %q, %v; want %q, %v", quantifier, sequence, got, err, want, wantErr)
				}
			}
		}
	}
}

func TestAssertionPolarityKeepsIndeterminateOutcomes(t *testing.T) {
	negated := map[sdl.TruthValue]sdl.TruthValue{
		sdl.TruthTrue: sdl.TruthFalse, sdl.TruthFalse: sdl.TruthTrue,
		sdl.TruthUnknown: sdl.TruthUnknown, sdl.TruthUnsupported: sdl.TruthUnsupported,
	}
	for value, want := range negated {
		if got, err := sdl.EvaluateAssertion(value, sdl.NegativeAssertion); err != nil || got != want {
			t.Errorf("negative %s = %q, %v; want %q", value, got, err, want)
		}
		if got, err := sdl.EvaluateAssertion(value, sdl.PositiveAssertion); err != nil || got != value {
			t.Errorf("positive %s = %q, %v", value, got, err)
		}
	}
}

func TestTruthAlgebraRefusesUnknownTerms(t *testing.T) {
	valid, private := []sdl.TruthValue{sdl.TruthTrue}, []sdl.TruthValue{sdl.TruthTrue, "PRIVATE"}
	calls := map[string]func() (sdl.TruthValue, error){
		"value":            func() (sdl.TruthValue, error) { return sdl.ComposeTruth(private, sdl.ComposeAnyOf, nil) },
		"mode":             func() (sdl.TruthValue, error) { return sdl.ComposeTruth(valid, "PRIVATE", nil) },
		"quantifier":       func() (sdl.TruthValue, error) { return sdl.QuantifySubjectTruth(valid, "PRIVATE", nil) },
		"polarity":         func() (sdl.TruthValue, error) { return sdl.EvaluateAssertion(sdl.TruthTrue, "PRIVATE") },
		"assertion value":  func() (sdl.TruthValue, error) { return sdl.EvaluateAssertion("PRIVATE", sdl.PositiveAssertion) },
		"quantified value": func() (sdl.TruthValue, error) { return sdl.QuantifySubjectTruth(private, sdl.QuantifyAny, nil) },
	}
	for name, call := range calls {
		if got, err := call(); err == nil || got != "" || strings.Contains(err.Error(), "PRIVATE") {
			t.Errorf("%s = %q, %v; want a refusal without the value", name, got, err)
		}
	}
}
