package parity

import (
	"context"
	"encoding/json"
	"testing"
)

func TestCoverageRequiresOneOwnerForEachRecordedKey(t *testing.T) {
	run := func(context.Context, Case) (json.RawMessage, error) { return json.RawMessage(`{}`), nil }
	cases := []Case{{Surface: "cli", Command: "semantic parse"}}
	key := cases[0].Key()
	for _, test := range []struct {
		name       string
		registered map[string]Runner
		inventory  runnerInventory
		wantError  bool
	}{
		{"implemented", map[string]Runner{key: run}, runnerInventory{Implemented: []string{key}}, false},
		{"runtime key", nil, runnerInventory{Runtime: []string{key}}, false},
		{"removed runner", nil, runnerInventory{Implemented: []string{key}}, true},
		{"nil runner", map[string]Runner{key: nil}, runnerInventory{Implemented: []string{key}}, true},
		{"no cases", map[string]Runner{key: run, "cli other": run}, runnerInventory{Implemented: []string{key, "cli other"}}, true},
		{"untracked runner", map[string]Runner{key: run}, runnerInventory{}, true},
		{"duplicate inventory", map[string]Runner{key: run}, runnerInventory{Implemented: []string{key, key}}, true},
		{"unclassified key", nil, runnerInventory{}, true},
		{"two owners", map[string]Runner{key: run}, runnerInventory{Implemented: []string{key}, Runtime: []string{key}}, true},
		{"runtime key with a runner", map[string]Runner{key: run}, runnerInventory{Runtime: []string{key}}, true},
		{"runtime key without cases", map[string]Runner{key: run}, runnerInventory{Implemented: []string{key}, Runtime: []string{"http GET /absent"}}, true},
		{"duplicate runtime key", nil, runnerInventory{Runtime: []string{key, key}}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := checkCoverage(cases, test.registered, test.inventory)
			if got := err != nil; got != test.wantError {
				t.Errorf("checkCoverage() failed = %t, want %t; error = %v", got, test.wantError, err)
			}
		})
	}
}
