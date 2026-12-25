package parity

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
)

// TestProcessorPlanDiagnosticsUseTheRetainedMembers checks the raw command
// output before the recorder projection drops diagnostic prose.
func TestProcessorPlanDiagnosticsUseTheRetainedMembers(t *testing.T) {
	source := []byte("name: example\nnodes:\n  demo: {type: compute, os: linux}\n")
	err := executeCase(t.Context(), Case{Args: []string{"processor", "plan", "scenario.yaml", "--format", "json"}, Files: map[string][]byte{"scenario.yaml": source}},
		func(_ string, code int, stdout []byte, _ map[string]any) error {
			var document struct {
				Diagnostics []map[string]any `json:"diagnostics"`
			}
			if err := json.Unmarshal(stdout, &document); err != nil {
				return err
			}
			if code != 1 || len(document.Diagnostics) == 0 {
				t.Fatalf("status %d, stdout %s", code, stdout)
			}
			for _, finding := range document.Diagnostics {
				keys := slices.Sorted(maps.Keys(finding))
				if !slices.Equal(keys, []string{"address", "code", "domain", "message", "severity"}) {
					t.Fatalf("diagnostic members = %v", keys)
				}
			}
			return nil
		})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPlanProjectionKeepsPayloadMembers(t *testing.T) {
	document := map[string]any{
		"diagnostics": []any{map[string]any{"code": "example", "domain": "provisioning", "address": "host", "severity": "error", "message": "reported-diagnostic-message"}},
		"provisioning": map[string]any{
			"diagnostics": []any{},
			"operations": []any{map[string]any{"payload": map[string]any{
				"diagnostics": []any{map[string]any{"code": "user-data", "message": "retained-payload-value"}},
			}}},
		},
	}
	raw, err := json.Marshal(projectJSON("cli processor plan", document))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "retained-payload-value") || strings.Contains(string(raw), "reported-diagnostic-message") {
		t.Fatalf("projection = %s", raw)
	}
}

func TestProcessorPlanProjectionOmitsCredentialMaterialValues(t *testing.T) {
	source := []byte(`name: example
nodes:
  server: {type: compute}
accounts:
  operator:
    node: server
    username: operator
    credential_bindings:
      - credential_id: login
        purpose: primary_authentication
        auth_method: password
        material: {classification: secret_fixture, value: fixture-password}
`)
	result, err := commandRunner()(t.Context(), Case{Args: []string{"processor", "plan", "scenario.yaml", "--format", "json"}, Files: map[string][]byte{"scenario.yaml": source}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(result), "fixture-password") {
		t.Fatal("plan inspection exposed credential material")
	}
	if !strings.Contains(string(result), `"value_present":true`) {
		t.Fatalf("presence projection missing: %s", result)
	}
}
