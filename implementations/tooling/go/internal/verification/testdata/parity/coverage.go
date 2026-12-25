package parity

import (
	"errors"
	"fmt"
	"maps"
	"slices"
)

// runnerInventory gives each recorded key one owner. The runtime keys belong
// to OpenRAE/runtime. Their last comparison in this repository was at
// RuntimeComparison, before the runtime source left it.
type runnerInventory struct {
	Implemented       []string `json:"implemented"`
	Runtime           []string `json:"runtime"`
	RuntimeComparison string   `json:"runtime_comparison"`
}

// checkCoverage enforces the inventory independently of the runner registry.
// Each recorded key needs a runner or the runtime owner, and not both.
func checkCoverage(cases []Case, registered map[string]Runner, inventory runnerInventory) error {
	recorded := map[string]bool{}
	for _, c := range cases {
		recorded[c.Key()] = true
	}
	var problems []error
	report := func(format, key string) { problems = append(problems, fmt.Errorf(format, key)) }
	owned := map[string]bool{}
	for _, key := range slices.Concat(inventory.Implemented, inventory.Runtime) {
		if owned[key] {
			report("key %q has more than one inventory entry", key)
		}
		owned[key] = true
		if !recorded[key] {
			report("inventory key %q has no cases", key)
		}
	}
	for _, key := range inventory.Implemented {
		if registered[key] == nil {
			report("implemented key %q has no runner", key)
		}
	}
	for key := range registered {
		if !slices.Contains(inventory.Implemented, key) {
			report("runner %q is not in the implemented inventory", key)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(recorded)) {
		if !owned[key] {
			report("recorded key %q has no owner", key)
		}
	}
	return errors.Join(problems...)
}
