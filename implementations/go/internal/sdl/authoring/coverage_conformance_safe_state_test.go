package authoring

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

func TestSafeStateStringProofsKeepLiteralExpectationsAndSubjectCoverage(t *testing.T) {
	raw, err := os.ReadFile("testdata/safe-state-reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors struct {
		Cases []safeStateVector `json:"cases"`
	}
	if err = json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	var text string
	for _, vector := range vectors.Cases {
		if vector.Name == "default-safe-hold" {
			text = vector.Files["main.yaml"]
		}
	}
	if text == "" {
		t.Fatal("safe hold fixture missing")
	}
	text = strings.Replace(text, "kind: boolean", "kind: string", 1)
	text = strings.Replace(text, "expected: true", "expected: stopped", 1)
	parser, err := New(source.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	admitted := validateSafeStateProofSource(t, parser, text)
	states, err := admitted.SafeStates()
	if err != nil || len(states) != 3 {
		t.Fatalf("literal postcondition yielded %d states, error %v", len(states), err)
	}
	for _, state := range states {
		proof := object(state.Proofs["safe"]["proposition"])
		predicate := object(proof["predicate"])
		if _, present := predicate["expected_from"]; present || predicate["expected"] != "stopped" {
			t.Fatalf("state %q lost the literal expectation: %v", state.TargetRef, predicate)
		}
	}
}

func validateSafeStateProofSource(t *testing.T, parser *Parser, text string) *Document {
	t.Helper()
	document, err := parser.Decode(Request{Source: []byte(text), Name: "main.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	admitted, _, err := parser.Validate(document)
	if err != nil {
		if report, ok := errors.AsType[diagnostic.Error](err); ok {
			t.Fatalf("safe state proof refused: %v", report.Diagnostics())
		}
		t.Fatal(err)
	}
	return admitted
}
