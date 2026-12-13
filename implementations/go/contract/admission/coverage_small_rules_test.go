package admission

import (
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

func TestControlReviewEffectNeedsTypedReferencesAndDistinctDecisions(t *testing.T) {
	reference := func(kind, id string) map[string]any { return map[string]any{termKind: kind, "id": id} }
	review := map[string]any{
		"supervisor_authority": reference(termAuthority, "authority:supervisor"),
		"approval_ref":         reference(messageControl, "message:approve"),
		"denial_ref":           reference(messageControl, "message:deny"),
		termClock:              reference(termClock, "time.clock.scenario"),
		"resumption_policy":    reference(termPolicy, "policy:resume"),
	}
	if err := controlReviewEffect(review); err != nil {
		t.Fatalf("a typed review was refused: %v", err)
	}
	review["denial_ref"] = review["approval_ref"]
	if controlReviewEffect(review) == nil {
		t.Fatal("a review with one reference for both decisions was admitted")
	}
	review["approval_ref"] = reference(termPolicy, "policy:approve")
	if controlReviewEffect(review) == nil {
		t.Fatal("a review with a reference of the wrong kind was admitted")
	}
}

func TestExecutionPolicyRulesPreferTheLongerNamespaceAndThenTheDeeperScope(t *testing.T) {
	short := executionPolicyRule{namespace: []string{"a"}, scope: "/x/y"}
	long := executionPolicyRule{namespace: []string{"a", "b"}, scope: "/x"}
	if !long.nearer(short) || short.nearer(long) {
		t.Fatal("the longer namespace is not nearer")
	}
	deep := executionPolicyRule{namespace: []string{"a"}, scope: "/x/y/z"}
	if !deep.nearer(short) || short.nearer(deep) {
		t.Fatal("the deeper scope is not nearer")
	}
}

func TestConditionSelectionsNeedEachRequiredSelection(t *testing.T) {
	assignment := map[string]any{termRequiredSelections: []any{"a", "b"}}
	if !conditionSelections(map[string]any{"realized_selections": []any{"b", "a", "c"}}, assignment) {
		t.Fatal("a run with each required selection was refused")
	}
	if conditionSelections(map[string]any{"realized_selections": []any{"a"}}, assignment) {
		t.Fatal("a run without a required selection was admitted")
	}
}

func TestTaskClaimsEvidenceThroughObservationsOrMetrics(t *testing.T) {
	protocol := func(value map[string]any) map[string]any { return map[string]any{"evaluation_protocol": value} }
	if !taskClaimsEvidence(protocol(map[string]any{"observation_requirements": []any{"o"}})) {
		t.Fatal("an observation requirement claims no evidence")
	}
	if !taskClaimsEvidence(protocol(map[string]any{"metric_definitions": map[string]any{"m": map[string]any{"evidence_requirements": []any{"e"}}}})) {
		t.Fatal("a metric evidence requirement claims no evidence")
	}
	if taskClaimsEvidence(protocol(map[string]any{"metric_definitions": map[string]any{"m": map[string]any{}}})) {
		t.Fatal("a task without requirements claims evidence")
	}
}

func TestControlResultPayloadsAgreeWithTheirRuleOutcome(t *testing.T) {
	for _, test := range []struct {
		result map[string]any
		valid  bool
	}{
		{map[string]any{"rule_outcome": resultNotTriggered, "status": termResolved, "evaluated_basis": []any{"b"}}, true},
		{map[string]any{"rule_outcome": resultNotTriggered, "status": termResolved, "payload": map[string]any{}, "evaluated_basis": []any{"b"}}, false},
		{map[string]any{"rule_outcome": "triggered", "status": termResolved, "payload": map[string]any{}}, true},
		{map[string]any{"rule_outcome": "triggered", "status": termResolved}, false},
		{map[string]any{"rule_outcome": "triggered", "status": "pending", "evaluated_basis": []any{"b"}}, false},
		{map[string]any{"rule_outcome": "triggered", "status": termResolved, "payload": map[string]any{}, "next_provider_state": map[string]any{termKind: termProviderState}}, true},
		{map[string]any{"rule_outcome": "triggered", "status": "pending", "next_provider_state": map[string]any{termKind: termProviderState}}, false},
	} {
		if err := controlResultPayloadV2(test.result); (err == nil) != test.valid {
			t.Fatalf("%v: err = %v, want valid %v", test.result, err, test.valid)
		}
	}
}

func TestExecutionPolicyEvidenceNeedsAdmittedRealizationValues(t *testing.T) {
	owner, err := New()
	if err != nil {
		t.Fatal(err)
	}
	limits := ingress.Limits{MaxBytes: 1 << 20, MaxDepth: 64}
	value, err := AdmitFragment(owner, RealizationValue, map[string]any{"kind": "value"}, limits)
	if err != nil {
		t.Fatal(err)
	}
	other, native := value.(fragment)
	if !native {
		t.Fatal("an admitted value is not native")
	}
	other.profile = RealizationConstraint
	policy := map[string]any{fieldEvidenceRefs: []any{"evidence-1"}}
	resolved, err := executionPolicyEvidence(policy, map[string]Fragment{"evidence-1": value})
	if err != nil || resolved["evidence-1"] == nil {
		t.Fatalf("resolved = %v, %v", resolved, err)
	}
	if _, err = executionPolicyEvidence(policy, map[string]Fragment{}); err == nil {
		t.Fatal("absent evidence was resolved")
	}
	if _, err = executionPolicyEvidence(policy, map[string]Fragment{"evidence-1": other}); err == nil {
		t.Fatal("evidence of another profile was resolved")
	}
}
