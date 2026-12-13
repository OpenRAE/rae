package admission

import (
	"encoding/json"
	"errors"
	"testing"
)

// featureContext resolves only the features that it supports.
type featureContext struct{ supported string }

func (featureContext) MixedCompositionSnapshot() MixedCompositionSnapshot {
	return MixedCompositionSnapshot{}
}
func (c featureContext) ResolveMixedFeature(_, _ string, requirement json.RawMessage) error {
	var row struct {
		Feature string `json:"feature"`
	}
	if err := json.Unmarshal(requirement, &row); err != nil || row.Feature != c.supported {
		return errors.New("unsupported feature")
	}
	return nil
}

func TestMixedFeatureDowngradeNeedsTheExactGrantAndAResolvedFeature(t *testing.T) {
	grant := MixedFeatureDowngrade{ProfileID: "profile", ComponentID: "component", Feature: "replay", RequiredLevel: "exact", AllowedLevel: "bounded", PolicyRef: "policy:downgrade", ProvenanceRef: "provenance:downgrade"}
	downgrade := map[string]any{"feature": "replay", "required_level": "exact", "allowed_downgrade_level": "bounded", "downgrade_policy_ref": "policy:downgrade", "downgrade_provenance_ref": "provenance:downgrade"}
	resolution := &mixedResolution{context: featureContext{supported: "replay"}, snapshot: MixedCompositionSnapshot{FeatureDowngrades: []MixedFeatureDowngrade{grant}}}
	if err := resolution.feature("profile", "component", downgrade); err != nil {
		t.Fatalf("a granted downgrade was refused: %v", err)
	}
	if err := resolution.feature("profile", "other-component", downgrade); err == nil {
		t.Fatal("a downgrade without a grant for its component was admitted")
	}
	if err := resolution.feature("profile", "component", map[string]any{"feature": "pause"}); err == nil {
		t.Fatal("a feature that the context does not resolve was admitted")
	}
	resolution.work = 100000
	if err := resolution.feature("profile", "component", map[string]any{"feature": "replay"}); err == nil {
		t.Fatal("a resolution past its work bound was admitted")
	}
}

func TestClosedSequenceScopeAdmitsOnlyDeclaredPositions(t *testing.T) {
	observed := []any{"a", "b", "c"}
	if result := closedSequenceScope(observed, nil, "/items", map[string]bool{"0": true, "1": true, "2": true}); result.Status != assuranceConformant {
		t.Fatalf("declared positions = %s", result.Status)
	}
	if result := closedSequenceScope(observed, nil, "/items", map[string]bool{"0": true, "2": true}); result.Status == assuranceConformant {
		t.Fatal("an undeclared position was admitted")
	}
	rule := &constraintNode{Kind: termSequence, Items: []*constraintNode{{}, {}}}
	if result := closedSequenceScope(observed, rule, "/items", map[string]bool{"2": true}); result.Status != assuranceConformant {
		t.Fatalf("sequence items with a declared tail = %s", result.Status)
	}
	if result := closedSequenceScope(observed, rule, "/items", map[string]bool{"x": true}); result.Status == assuranceConformant {
		t.Fatal("a position past the sequence items without a declaration was admitted")
	}
}
