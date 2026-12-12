package admission

import (
	"maps"
	"slices"
	"testing"
)

const toolManifestInput = "ae0c7adad1df02ab0602665122295e9a4a2b909236c2b54c5ff501c6264610e5"

// withoutAutonomy removes every autonomous execution claim and keeps the
// execution bindings and the tool claim.
func withoutAutonomy(runtime map[string]any) {
	runtime["supports_autonomous_execution"] = false
	runtime["supports_execution_control"] = false
	runtime["supports_bounded_concurrency"] = false
	features, _ := runtime["supported_behavior_features"].([]any)
	runtime["supported_behavior_features"] = slices.DeleteFunc(slices.Clone(features), func(item any) bool { return item == "autonomous_execution" })
	support, _ := runtime["feature_support"].([]any)
	runtime["feature_support"] = slices.DeleteFunc(slices.Clone(support), func(item any) bool {
		entry, _ := item.(map[string]any)
		return entry["feature"] == "autonomous_execution"
	})
	for _, field := range append(autonomousListFields(), "supported_autonomous_action_contracts") {
		if field != "execution_bindings" {
			runtime[field] = []any{}
		}
	}
	for _, field := range append(autonomousLimitFields(), "max_execution_services", "max_concurrent_actions", "resource_budgets") {
		runtime[field] = nil
	}
}

func toolSemantics(runtime map[string]any, versions ...any) {
	claim, _ := runtime["invocation_tool_actions"].(map[string]any)
	claim["semantic_versions"] = versions
}

func extraBinding(runtime map[string]any, action string) {
	bindings, _ := runtime["execution_bindings"].([]any)
	first, _ := bindings[0].(map[string]any)
	extra := make(map[string]any, len(first))
	maps.Copy(extra, first)
	extra["binding_id"], extra["action_contract_address"] = "delivery-extra", action
	runtime["execution_bindings"] = append(bindings, extra)
}

// The verdicts come from the Python capability model on the same manifest.
func TestDeliveryToolClaimsNeedNoAutonomousExecution(t *testing.T) {
	const v1, v2 = "participant-invocation-tool-actions/v1", "participant-invocation-tool-actions/v2"
	cases := []struct {
		name     string
		edit     func(map[string]any)
		admitted bool
	}{
		{"autonomous and delivery claims offer distinct actions", func(r map[string]any) {
			toolSemantics(r, v1, v2)
			extraBinding(r, "participant.action-contract.delivery-only")
		}, true},
		{"autonomous claim binds an undeclared action", func(r map[string]any) {
			extraBinding(r, "participant.action-contract.delivery-only")
		}, false},
		{"delivery-only claim keeps its bindings", func(r map[string]any) {
			withoutAutonomy(r)
			toolSemantics(r, v2)
		}, true},
		{"delivery-only claim without bindings", func(r map[string]any) {
			withoutAutonomy(r)
			toolSemantics(r, v2)
			r["execution_bindings"] = []any{}
		}, true},
		{"autonomous claim without autonomy", func(r map[string]any) {
			withoutAutonomy(r)
			r["execution_bindings"] = []any{}
		}, false},
		{"autonomous bindings without autonomy", func(r map[string]any) {
			withoutAutonomy(r)
		}, false},
		{"delivery claim without tool affordances", func(r map[string]any) {
			withoutAutonomy(r)
			toolSemantics(r, v2)
			delete(r, "tool_profiles")
		}, false},
		{"delivery bindings repeat an identity", func(r map[string]any) {
			withoutAutonomy(r)
			toolSemantics(r, v2)
			bindings, _ := r["execution_bindings"].([]any)
			r["execution_bindings"] = append(bindings, bindings[0])
		}, false},
	}
	e := boundTestOwner(t)
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			root, _ := decodeRuleObject(t, string(retainedParityBlob(t, toolManifestInput))).(map[string]any)
			capabilities, _ := root["capabilities"].(map[string]any)
			runtime, _ := capabilities["participant_runtime"].(map[string]any)
			item.edit(runtime)
			err := referenceModelResult(e, "backend-manifest-v2", controlJSON(t, root))
			if (err == nil) != item.admitted {
				t.Fatalf("admitted=%v, want %v: %v", err == nil, item.admitted, err)
			}
		})
	}
}
