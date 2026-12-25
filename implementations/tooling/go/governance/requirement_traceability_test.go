package governance

import (
	"slices"
	"testing"
)

func TestTraceabilityRequiresGoLinks(t *testing.T) {
	t.Parallel()
	const (
		code        = "implementations/go/processor/plan.go"
		test        = "implementations/go/processor/plan_test.go"
		missingCode = "traceability-missing-implements"
		missingTest = "traceability-missing-tests"
	)
	policy := &requirementPolicy{codeRoots: []string{"implementations/go"}, testRoots: []string{"implementations/go"}}
	linked := []requirementLink{{"IMPLEMENTS", "CODE_FILE", code}, {"TESTS", "TEST", test}}
	for _, tc := range []struct {
		name    string
		links   []requirementLink
		changed []string
		want    []string
	}{
		{"unlinked code", nil, []string{code}, []string{missingCode}},
		{"unlinked test", nil, []string{test}, []string{missingTest}},
		{"code link does not cover a test", []requirementLink{{"IMPLEMENTS", "CODE_FILE", test}}, []string{test}, []string{missingTest}},
		{"linked code and test", linked, []string{code, test}, nil},
		{"file outside the roots", nil, []string{"implementations/tooling/go/arch/model.go"}, nil},
		{"file without Go source", nil, []string{"implementations/go/go.mod"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var got []string
			for _, f := range requirementTraceabilityFindings(policy, requirementFact{uid: "SEM-200"}, tc.links, tc.changed) {
				got = append(got, f.RuleID)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("rules = %v, want %v", got, tc.want)
			}
		})
	}
}
