package parity

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// TestParticipantHTTPCorpusCoverage makes a missing participant runner fail
// even while TestCorpus permits skips for other surfaces awaiting the Go port.
func TestParticipantHTTPCorpusCoverage(t *testing.T) {
	cases, err := loadTestCases()
	if err != nil {
		t.Fatal(err)
	}
	registered := runners()
	routes := map[string]int{}
	for _, c := range cases {
		_, path, ok := strings.Cut(c.Command, " ")
		if c.Surface == "http" && ok && strings.HasPrefix(path, "/participants/") {
			routes[c.Key()]++
		}
	}
	if len(routes) == 0 {
		t.Fatal("participant HTTP corpus contains no route cases")
	}
	for _, key := range slices.Sorted(maps.Keys(routes)) {
		if registered[key] == nil {
			t.Errorf("no Go runner covers %q (%d cases)", key, routes[key])
		}
	}
}
