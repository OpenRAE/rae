package sdl_test

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/go/sdl"
)

func TestVariableNamesRetainsAuthoringGrammar(t *testing.T) {
	limit := strings.Repeat("a", 64)
	for _, test := range []struct {
		input string
		want  []string
	}{
		{"${n}", []string{"n"}},
		{"${1n}", []string{"1n"}},
		{"${123}", []string{"123"}},
		{"${1kit.__private.2n}", []string{"1kit.__private.2n"}},
		{"${__private.n}", []string{"__private.n"}},
		{"${" + limit + "." + limit + "}", []string{limit + "." + limit}},
		{"text-${2n}-${n}-${2n}${123}", []string{"2n", "n", "123"}},
		{"", nil},
		{"${N}", nil},
		{"${_n}", nil},
		{"${__private}", nil},
		{"${kit.__private}", nil},
		{"${bad..n}", nil},
		{"${n", nil},
		{"${}", nil},
		{"${" + limit + "a}", nil},
		{"${" + limit + "a.n}", nil},
		{"${kit." + limit + "a}", nil},
	} {
		t.Run(test.input, func(t *testing.T) {
			if diff := cmp.Diff(test.want, sdl.VariableNames(test.input)); diff != "" {
				t.Errorf("VariableNames (-want +got):\n%s", diff)
			}
		})
	}
	names := sdl.VariableNames("${1n}")
	names[0] = "changed"
	if got := sdl.VariableNames("${1n}"); !cmp.Equal(got, []string{"1n"}) {
		t.Errorf("VariableNames after caller mutation = %v, want [1n]", got)
	}
}
