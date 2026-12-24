package governance

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

func grantsFor(t *testing.T, original, selected string) ([]string, error) {
	t.Helper()
	terms, err := parseLicense(original)
	if err != nil {
		t.Fatalf("parse %q: %v", original, err)
	}
	choice, err := parseLicense(selected)
	if err != nil {
		t.Fatalf("parse %q: %v", selected, err)
	}
	return selectedGrants(terms, choice)
}

func TestLicenseGrantSelection(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		original, selected string
		want               []string
	}{
		{"MIT", "MIT", []string{"MIT"}},
		{"MIT OR Apache-2.0", "MIT", []string{"MIT"}},
		{"MIT AND BSD-3-Clause", "MIT AND BSD-3-Clause", []string{"BSD-3-Clause", "MIT"}},
		{"MIT OR Apache-2.0 AND BSD-3-Clause", "Apache-2.0 AND BSD-3-Clause", []string{"Apache-2.0", "BSD-3-Clause"}},
		{"(MIT OR Apache-2.0) AND BSD-3-Clause", "MIT AND BSD-3-Clause", []string{"BSD-3-Clause", "MIT"}},
		{"(MIT OR Apache-2.0) AND MIT", "MIT AND Apache-2.0", []string{"Apache-2.0", "MIT"}},
		{"(MIT AND Apache-2.0) AND BSD-3-Clause", "BSD-3-Clause AND MIT AND Apache-2.0", []string{"Apache-2.0", "BSD-3-Clause", "MIT"}},
		{"MIT WITH LLVM-exception", "MIT WITH LLVM-exception", []string{"MIT WITH LLVM-exception"}},
	} {
		t.Run(tc.original+" as "+tc.selected, func(t *testing.T) {
			t.Parallel()
			got, err := grantsFor(t, tc.original, tc.selected)
			if err != nil || !slices.Equal(got, tc.want) {
				t.Fatalf("grants = %v, %v; want %v", got, err, tc.want)
			}
		})
	}
}

func TestLicenseGrantRefusals(t *testing.T) {
	t.Parallel()
	for _, tc := range [][2]string{
		{"MIT OR Apache-2.0", "BSD-3-Clause"},
		{"MIT AND Apache-2.0", "MIT"},
		{"MIT", "MIT OR Apache-2.0"},
		{"MIT WITH LLVM-exception", "MIT"},
		{"MIT AND MIT", "MIT AND Apache-2.0"},
	} {
		t.Run(tc[0]+" as "+tc[1], func(t *testing.T) {
			t.Parallel()
			got, err := grantsFor(t, tc[0], tc[1])
			if !errors.Is(err, errLicenseSelection) {
				t.Fatalf("grants = %v, %v; want a selection refusal", got, err)
			}
		})
	}
}

func TestLicenseExpressionRefusals(t *testing.T) {
	t.Parallel()
	for _, value := range []string{
		"", " ", "MIT trailing", "MIT OR", "AND MIT", "(MIT", "MIT)", "MIT WITH", "MIT WITH (", "MIT AND ()", "MIT; Apache-2.0", "MIT/X11",
		strings.Repeat("(", 200) + "MIT" + strings.Repeat(")", 200),
		strings.Repeat("A", 8193),
	} {
		if _, err := parseLicense(value); !errors.Is(err, errLicenseExpression) {
			t.Errorf("parse %.20q: error = %v, want a refusal", value, err)
		} else if category, ok := fault.CategoryOf(err); !ok || category != fault.InvalidInput {
			t.Errorf("parse %.20q: category = %v, want invalid input", value, category)
		}
	}
}
