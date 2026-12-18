package parity

import "testing"

func TestCLIRegistryReplayUsesNativeDeclarations(t *testing.T) {
	runner := runners()["cli-schema registry"]
	if runner == nil {
		t.Fatal("CLI registry has no native runner")
	}
	cases, err := sharedTestCases()
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, c := range cases {
		if c.Key() != "cli-schema registry" {
			continue
		}
		actual, err := runner(t.Context(), c)
		if err != nil {
			t.Fatal(err)
		}
		diff, err := compareResults(c.Result, actual)
		if err != nil || diff != "" {
			t.Fatalf("registry: %v\n%s", err, diff)
		}
		count++
	}
	if count == 0 {
		t.Fatal("missing recorded registry")
	}
}
