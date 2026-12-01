package control

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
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
	checkPreparedProviderPolicies(t, owner, plan.Provisioning(), bound)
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

func checkPreparedProviderPolicies(t *testing.T, owner *runtimeOwner, plan binding.ProvisioningPlanV1, original providerCommand) {
	t.Helper()
	rows, _ := plan.Operations.Value()
	if len(rows) != 1 || len(original.policies) != 1 {
		t.Fatal("fixture must give one operation with its authored scoped policy")
	}
	row := rows[0]
	policy, err := admission.AdmitFragment(owner.validator, admission.OperationPolicyScope, original.policies[0].Document(), snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := row.Payload.Value()
	payload, err := transportObject(raw)
	if err != nil {
		t.Fatal(err)
	}
	prepared := runtimecontract.ProvisionOperation{
		Payload: payload, ExecutionPolicy: baseProviderPolicy(t, owner.validator), ExecutionPolicyScopes: []admission.Fragment{policy},
	}
	prepared.Action, _ = row.Action.Value()
	prepared.Address, _ = row.Address.Value()
	prepared.ResourceType, _ = row.ResourceType.Value()
	prepared.OrderingDependencies, _ = row.OrderingDependencies.Value()
	prepared.RefreshDependencies, _ = row.RefreshDependencies.Value()
	selected, err := planWithPreparedOperations(plan, []runtimecontract.ProvisionOperation{prepared})
	if err != nil {
		t.Fatal(err)
	}
	command, err := owner.providerCommand(effectRequest{kind: provisioningDomain, plan: selected})
	if err != nil || len(command.policies) != 2 || command.budget != original.budget {
		t.Fatalf("provider preparation discarded an effective policy or changed its budget: %v", err)
	}
	if !sameCarrier(command.policies[0].Document(), prepared.ExecutionPolicy.Document()) ||
		!sameCarrier(command.policies[1].Document(), policy.Document()) {
		t.Fatal("provider preparation changed the effective policy commitments")
	}
}

//nolint:ireturn // Effective policy is a sealed contract fragment.
func baseProviderPolicy(t *testing.T, validator *admission.Validator) admission.Fragment {
	t.Helper()
	document, err := admission.AdmitFragment(validator, admission.OperationPolicyDocument, map[string]any{
		"default": map[string]any{"policy_id": "run-deadline", "response": "terminate", "budget_ms": json.Number("20000")},
	}, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	policy, err := admission.ResolveExecutionPolicy(validator, document, "/nodes/server", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return policy
}
