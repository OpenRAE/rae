package source

import "testing"

func limitRange(t *testing.T, raw string, depth int) (Range, bool) {
	t.Helper()
	options := DefaultOptions()
	options.Limits.MaxDepth = depth
	_, err := Decode([]byte(raw), options)
	for _, finding := range Diagnostics(err) {
		if finding.Code == sourceLimitCode {
			return finding.Range, true
		}
	}
	return Range{}, false
}

// The reference counts a block root collection as one level of depth and
// marks a block collection start without width.
func TestRegressionDepthCountsTheBlockRoot(t *testing.T) {
	tests := []struct {
		raw    string
		want   Range
		refuse bool
	}{
		{"a: [[[x]]]\n", Range{Position{1, 6}, Position{1, 7}}, true},
		{"[[[[x]]]]\n", Range{Position{1, 4}, Position{1, 5}}, true},
		{"a:\n  - - - x\n", Range{Position{2, 7}, Position{2, 7}}, true},
	}
	for _, tt := range tests {
		got, refused := limitRange(t, tt.raw, 3)
		if refused != tt.refuse || got != tt.want {
			t.Errorf("Decode(%q) depth refusal = %v at %v, want %v at %v", tt.raw, refused, got, tt.refuse, tt.want)
		}
	}
}

// A double-quoted surrogate escape is located from its opening quote.
func TestRegressionSurrogateRangeStartsAtTheQuote(t *testing.T) {
	for raw, want := range map[string]Range{
		"name: \"legacy\\ud800\"\n":                  {Position{1, 7}, Position{1, 21}},
		"name: fixture\ndescription: \"x\\ud800\"\n": {Position{2, 14}, Position{2, 23}},
	} {
		_, err := Decode([]byte(raw), DefaultOptions())
		findings := Diagnostics(err)
		if len(findings) != 1 || findings[0].Code != "sdl.utf8" || findings[0].Range != want {
			t.Errorf("Decode(%q) = %+v, want one sdl.utf8 finding at %v", raw, findings, want)
		}
	}
}

// The reference scanner refuses these sources at the marks below.
func TestRegressionReferenceScannerMarks(t *testing.T) {
	for raw, want := range map[string]Position{
		"* ":                        {1, 2},
		"]":                         {1, 1},
		"!aÁ":                       {1, 3},
		"|À>B":                      {1, 2},
		"{{not: valid: yaml: [}":    {1, 13},
		"% =":                       {1, 2},
		"  name: x\nother: value\n": {2, 1},
		"name: a\tb\n":              {1, 8},
		"name: x\nother:\tvalue\n":  {2, 7},
	} {
		_, err := Decode([]byte(raw), DefaultOptions())
		findings := Diagnostics(err)
		if len(findings) != 1 || findings[0].Code != parseCode || findings[0].Range != (Range{want, want}) {
			t.Errorf("Decode(%q) = %+v, want one sdl.parse finding at %v", raw, findings, want)
		}
	}
	for _, raw := range []string{"a: &x 1\nb: *x\n", "a: |\n  one\n  two\nb: final\n", "a: \"x\\ty\"\n"} {
		if _, err := Decode([]byte(raw), DefaultOptions()); err != nil {
			t.Errorf("Decode(%q) error = %v, want admission", raw, err)
		}
	}
}

// A sequence item whose last value is a nested block sequence ends where the
// next item starts, as the reference end marks report it.
func TestRegressionBlockItemEndsAtTheNextItem(t *testing.T) {
	raw := "a:\n  - id: x\n    refs:\n      - one\n      - two\n  - id: y\n"
	document, err := Decode([]byte(raw), DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if got, want := document.Ranges()["/a/0"].End, (Position{6, 3}); got != want {
		t.Errorf("range of /a/0 ends at %v, want %v", got, want)
	}
}
