package control

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
)

func TestRuntimeProviderRequiresCapabilitiesForEachEffectivePolicy(t *testing.T) {
	const source = `name: policy-fixture
nodes:
  server: {type: compute}
execution_policy:
  default: {policy_id: run-deadline, response: terminate, budget_ms: 20000}
  scopes:
    - scope: /nodes/server
      policy: {policy_id: node-deadline, response: terminate, budget_ms: 7500}
`
	owner, _, plan := plannerRuntimeConfigured(t, source, func(manifest *binding.BackendManifestV2, _ *Components, _ *planning.Options) {
		if err := setField(&manifest.ExecutionPolicy, map[string]any{"responses": []string{"terminate"}}); err != nil {
			t.Fatal(err)
		}
	})
	bound, err := owner.providerCommand(effectRequest{kind: provisioningDomain, plan: plan.Provisioning()})
	if err != nil || len(bound.policies) == 0 || bound.budget != 7500*time.Millisecond {
		t.Fatalf("provider command lost the tighter plan budget: %v, %v", bound.budget, err)
	}
	for _, row := range []struct {
		name, capabilities string
		admitted           bool
	}{
		{"matching policy", `{"responses":["terminate"]}`, true},
		{"different policy", `{"responses":["retry"]}`, false},
		{"unavailable policy declaration", "", false},
		{"malformed policy declaration", `[]`, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			var capabilities binding.BackendOperationCapabilitiesV1
			if row.capabilities != "" {
				if err := setField(&capabilities.ExecutionPolicy, json.RawMessage(row.capabilities)); err != nil {
					t.Fatal(err)
				}
			}
			err := owner.checkProviderPolicy(capabilities, bound.policies)
			if (err == nil) != row.admitted {
				t.Fatalf("provider policy admission = %v, expected %t", err, row.admitted)
			}
		})
	}
}
