package source

import (
	"fmt"
	"strings"
	"testing"
)

func TestBlockDepthCountsActiveAncestors(t *testing.T) {
	var siblings strings.Builder
	for i := range 300 {
		fmt.Fprintf(&siblings, "entry_%d:\n  nested:\n    value: text\n", i)
	}
	options := DefaultOptions()
	options.Limits.MaxDepth = 8
	for _, raw := range []string{siblings.String(), "root:\n" + strings.Repeat(" ", 200) + "leaf: text\n", "root: [\n    {leaf: text}\n]\n"} {
		if _, err := Decode([]byte(raw), options); err != nil {
			t.Fatalf("shallow source refused: %v", err)
		}
	}
	var nested strings.Builder
	for i := range 10 {
		fmt.Fprintf(&nested, "%sentry:\n", strings.Repeat(" ", i))
	}
	nested.WriteString("          value: text\n")
	for _, raw := range []string{nested.String(), strings.Repeat("- ", 10) + "text\n", strings.Repeat("[", 10) + "text" + strings.Repeat("]", 10)} {
		requireLimit(t, []byte(raw), options)
	}
}

// The reference refuses a variable placeholder in a literal key after key
// analysis, without a source finding, so the source owner admits it.
func TestLiteralMappingKeysKeepVariableTokens(t *testing.T) {
	for _, raw := range []string{"labels: {'${name}': text}\n", "labels: {'prefix-${name}': text}\n", "labels: {'${UPPER}': text}\n", "profile_value: {'${name}': text}\n"} {
		if _, err := Decode([]byte(raw), DefaultOptions()); err != nil {
			t.Fatalf("Decode(%q) error = %v", raw, err)
		}
	}
}
