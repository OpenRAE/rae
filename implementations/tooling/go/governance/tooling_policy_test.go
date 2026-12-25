package governance

import (
	"slices"
	"testing"
)

func toolingRepository(t *testing.T, tc toolingCase) string {
	t.Helper()
	fixture := newToolingFixture(t)
	if tc.mutate != nil {
		tc.mutate(t, fixture)
	}
	if !tc.noGit {
		return fixture.write(t)
	}
	root := t.TempDir()
	for name, data := range fixture.files {
		testWrite(t, root, name, data)
	}
	return root
}

func goToolingFindings(t *testing.T, root string) []Finding {
	t.Helper()
	report, err := Check(t.Context(), Request{Tool: toolingPolicyCheck, Root: root})
	if err != nil {
		t.Fatal(err)
	}
	return report.Findings
}

// TestToolingPolicyCases drives each rule through a repository state. Each case
// owns its temporary repository, so the cases run in parallel.
func TestToolingPolicyCases(t *testing.T) {
	t.Parallel()
	for _, tc := range toolingCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			findings := goToolingFindings(t, toolingRepository(t, tc))
			rules := []string{}
			for _, item := range findings {
				rules = append(rules, item.RuleID)
			}
			if len(tc.rules) == 0 && len(findings) != 0 {
				t.Fatalf("findings = %v, want none", findings)
			}
			for _, rule := range tc.rules {
				if !slices.Contains(rules, rule) {
					t.Errorf("rules = %v, want %s", rules, rule)
				}
			}
		})
	}
}
