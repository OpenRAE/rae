package parity

import (
	"context"
	"encoding/json"
	"testing"
)

func TestCoverageRequiresImplementedRunners(t *testing.T) {
	run := func(context.Context, Case) (json.RawMessage, error) { return json.RawMessage(`{}`), nil }
	cases := []Case{{Surface: "cli", Command: "semantic parse"}}
	key := cases[0].Key()
	for _, test := range []struct {
		name        string
		registered  map[string]Runner
		implemented []string
		wantError   bool
	}{
		{"implemented", map[string]Runner{key: run}, []string{key}, false},
		{"removed runner", nil, []string{key}, true},
		{"nil runner", map[string]Runner{key: nil}, []string{key}, true},
		{"no cases", map[string]Runner{"cli other": run}, []string{"cli other"}, true},
		{"untracked runner", map[string]Runner{key: run}, nil, true},
		{"duplicate inventory", map[string]Runner{key: run}, []string{key, key}, true},
		{"missing runner", nil, nil, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := checkCoverage(cases, test.registered, test.implemented)
			if got := err != nil; got != test.wantError {
				t.Errorf("checkCoverage() failed = %t, want %t; error = %v", got, test.wantError, err)
			}
		})
	}
}
