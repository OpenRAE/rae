package realization

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestPortablePlanRequiresOriginalSourceBinding(t *testing.T) {
	plan := portableReferenceLibrary(t).Plans["plans-17"]
	for _, row := range []struct {
		name   string
		change func(*testing.T, map[string]any)
	}{
		{"substituted binding", func(t *testing.T, doc map[string]any) {
			t.Helper()
			for _, raw := range requireType[[]any](t, doc["realization_authority"]) {
				authority := requireType[map[string]any](t, raw)
				if authority["requirement_kind"] == "runtime-database-services" {
					authority["constraint_binding"] = "sha256:" + strings.Repeat("a", 64)
				}
			}
		}},
		{"removed selected value", func(t *testing.T, doc map[string]any) {
			t.Helper()
			operation := requireType[map[string]any](t, requireType[[]any](t, doc["operations"])[0])
			payload := requireType[map[string]any](t, operation["payload"])
			spec := requireType[map[string]any](t, payload["spec"])
			node := requireType[map[string]any](t, spec["node"])
			runtime := requireType[map[string]any](t, node["runtime"])
			delete(runtime, "database_services")
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			value, err := nativeValue(requireJSON(t, plan))
			requireNoError(t, err)
			doc := requireType[map[string]any](t, value)
			row.change(t, doc)
			var changed binding.ProvisioningPlanV1
			requireNoError(t, json.Unmarshal(requireJSON(t, doc), &changed))
			findings, err := PlannedAuthorityDiagnostics(changed, EvaluationOptions{})
			requireNoError(t, err)
			if len(findings) != 1 || findings[0].Code != "realization.authority-selection-invalid" {
				t.Fatalf("changed source binding yielded %+v", findings)
			}
		})
	}
}
