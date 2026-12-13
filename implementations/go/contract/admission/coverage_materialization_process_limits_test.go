package admission

import (
	"encoding/json"
	"testing"
)

// processLimitInventory declares one process limit capability for the
// domain and binds it in the envelope configuration.
func processLimitInventory(bound bool) *materializationInventory {
	claim := map[string]any{"resource": "memory", "scopes": []any{"process"}, "minimum": json.Number("1"), "maximum": json.Number("64"), "supports_unlimited": true}
	configured := map[string]any{"resource": "memory", "scopes": []any{"process"}, "minimum": json.Number("1"), "maximum": json.Number("64"), "supports_unlimited": true}
	if !bound {
		configured["maximum"] = json.Number("32")
	}
	declaration := map[string]any{
		"domain":                            "compute",
		"supported_exact_requirement_kinds": []any{"declared-capability-match"},
		"observation_capabilities":          map[string]any{"process-resource-limits": map[string]any{"verification_scope": termConfiguration, "observation_strength": "daemon-observed"}},
		"process_resource_limits":           []any{claim},
	}
	return &materializationInventory{
		execution: materializationExecution{manifest: map[string]any{"realization_support": []any{map[string]any{"domain": "other"}, declaration}}},
		envelope:  map[string]any{termConfiguration: map[string]any{"process_resource_limits": []any{configured}}},
	}
}

func processLimitRequirement(soft, hard any) map[string]any {
	return map[string]any{
		"requirement_kind": "process-resource-limits", "domain": "compute",
		"process_resource_limits": []any{map[string]any{"resource": "memory", "scope": "process", "soft": soft, "hard": hard}},
	}
}

func TestProcessLimitsNeedABoundCapabilityThatHoldsEachDemand(t *testing.T) {
	for name, test := range map[string]struct {
		bound      bool
		soft, hard any
		admitted   bool
	}{
		"in range":          {true, json.Number("2"), json.Number("64"), true},
		"unlimited":         {true, json.Number("2"), termUnlimited, true},
		"unbound":           {false, json.Number("2"), json.Number("8"), false},
		"below the minimum": {true, json.Number("0"), json.Number("8"), false},
		"above the maximum": {true, json.Number("2"), json.Number("65"), false},
		"not an integer":    {true, json.Number("1.5"), json.Number("8"), false},
		"not a number":      {true, "two", json.Number("8"), false},
	} {
		err := processLimitInventory(test.bound).preparedSupport(processLimitRequirement(test.soft, test.hard))
		if (err == nil) != test.admitted {
			t.Fatalf("%s: err = %v, want admitted %v", name, err, test.admitted)
		}
	}
}

func TestProcessLimitValueWithoutAMaximumNeedsOnlyTheMinimum(t *testing.T) {
	capability := map[string]any{"resource": "memory"}
	if !materializationLimitValue(json.Number("9"), capability) {
		t.Fatal("a value above the default minimum was refused")
	}
	if materializationLimitValue(termUnlimited, capability) {
		t.Fatal("an unlimited value was accepted without support")
	}
}
