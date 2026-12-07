package admission

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestArchivalObservationPartitionsExactSelectorsByScopeAndPurpose(t *testing.T) {
	owner := boundTestOwner(t)
	var document binding.ObservationDemandV1
	raw := []byte(`{"schema_version":"observation-demand/v1","document_id":"runtime-evidence","scope_profile":"recursive-realization-constraint/v1","rules":[
		{"rule_id":"events","scope":"/nodes","purpose":"experimental","selector":{"semantic_scope":"/nodes","data_kind":"stream","names":["events"],"excluded_scopes":["/nodes/private"]},"mode":"selected","collection":"require","redaction":"none","integrity":"checksum"},
		{"rule_id":"child-only","scope":"/nodes","purpose":"experimental","selector":{"semantic_scope":"/nodes/child","data_kind":"stream","names":["details"]},"mode":"selected","collection":"require","redaction":"none","integrity":"checksum"},
		{"rule_id":"description","scope":"/nodes/child","purpose":"realization-description","mode":"none","export":"forbid"}
	]}`)
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	output, err := NormalizeObservationDemands(owner, document, []string{"/nodes", "/nodes/child"}, DefaultConstraintLimits())
	if err != nil || len(output.Diagnostics) != 0 {
		t.Fatalf("unexpected policy rejection or conflict: %v, %v", err, output.Diagnostics)
	}
	assertArchivalObservationScopes(t, output.Effective)
}

func assertArchivalObservationScopes(t *testing.T, effective []Fragment) {
	t.Helper()
	found := map[string][]string{}
	for _, fragment := range effective {
		result := fragment.Document()
		scope, purpose := stringAt(result, "scope"), stringAt(result, "purpose")
		if purpose == "realization-description" {
			if scope != "/nodes/child" || stringAt(result, "basis") != "backend-selected" ||
				stringAt(result, "origins", "export") != "description" || !slices.Equal(stringsOf(at(result, "prohibited_stages")), []string{"export"}) {
				t.Fatalf("description export policy lost its authority: %v", result)
			}
			found["description"] = []string{scope}
			continue
		}
		for _, selector := range array(at(result, "selectors")) {
			recordArchivalSelector(t, found, scope, selector)
		}
	}
	slices.Sort(found["events"])
	if !slices.Equal(found["events"], []string{"/nodes", "/nodes/child"}) ||
		!slices.Equal(found["details"], []string{"/nodes/child"}) ||
		!slices.Equal(found["description"], []string{"/nodes/child"}) {
		t.Fatalf("policy selectors assigned to wrong scopes: %v", found)
	}
}

func recordArchivalSelector(t *testing.T, found map[string][]string, scope string, selector any) {
	t.Helper()
	for _, name := range stringsOf(at(selector, "names")) {
		found[name] = append(found[name], scope)
		if name == "events" && scope == "/nodes" && !slices.Equal(stringsOf(at(selector, "excluded_scopes")), []string{"/nodes/child", "/nodes/private"}) {
			t.Fatalf("parent selector lost its exclusions: %v", selector)
		}
	}
}

func TestArchivalObservationRejectsIncompletePolicyDocuments(t *testing.T) {
	owner := boundTestOwner(t)
	for _, raw := range []string{
		`{}`,
		`{"schema_version":"observation-demand/v1","document_id":"incomplete","scope_profile":"recursive-realization-constraint/v1","rules":[{"rule_id":"a","scope":"","purpose":"experimental"}]}`,
	} {
		var document binding.ObservationDemandV1
		if err := json.Unmarshal([]byte(raw), &document); err != nil {
			t.Fatal(err)
		}
		resolved, err := NormalizeObservationDemands(owner, document, []string{"/nodes"}, DefaultConstraintLimits())
		if err == nil || len(resolved.Effective) != 0 {
			t.Fatalf("invalid policy produced admitted observation authority: %+v", resolved)
		}
	}
}
