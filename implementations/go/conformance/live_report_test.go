package conformance

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLiveReportBindings(t *testing.T) {
	checker, err := NewChecker("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	binding := ModularControlEvidence{Obligation: "duplicate", SelectedObligations: []string{"duplicate"}, ArtifactDigests: map[string]string{"selection": "sha256:" + strings.Repeat("a", 64), "apparatus": "sha256:" + strings.Repeat("b", 64), "ledger": "sha256:" + strings.Repeat("c", 64)}, ExactReplays: 1}
	item := Case{Name: "duplicate", Contract: "participant-control-evaluation-v2", Valid: true, Passed: false, Basis: HermeticLive, ProbeDigest: "sha256:" + strings.Repeat("d", 64), ModularControl: &binding, MixedBinding: &MixedBackendCaseBinding{Subject: "edge", Condition: "nominal"}}
	report := Report{Profile: "modular-control-runtime/v2", Passed: false, Cases: []Case{item}}
	report.Claim = BoundedClaim(report.Profile, report.Cases, ClaimScope{Left: "backend-target:stub"})
	raw, err := checker.EncodeReport(report)
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Cases []map[string]any `json:"cases"`
	}
	if err = json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	modular, ok := payload.Cases[0]["modular_control"].(map[string]any)
	if !ok {
		t.Fatalf("modular_control = %v, want measured binding", payload.Cases[0]["modular_control"])
	}
	for _, key := range []string{"claimed_effect_kinds", "excluded_effect_kinds", "support", "owner_observations", "refusal_causes"} {
		if values, present := modular[key].([]any); !present || len(values) != 0 {
			t.Errorf("%s = %v, want empty array", key, modular[key])
		}
	}
	mixed, ok := payload.Cases[0]["mixed_binding"].(map[string]any)
	if !ok || mixed["subject"] != "edge" {
		t.Fatalf("mixed binding = %v", mixed)
	}
	if mixed["profile_id"] != nil {
		t.Errorf("profile_id = %v, want null", mixed["profile_id"])
	}
}

func TestModularReportRejectsUnboundPass(t *testing.T) {
	checker, err := NewChecker("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	for _, obligation := range []string{"duplicate", "restart", "authority"} {
		t.Run(obligation, func(t *testing.T) {
			item := Case{Name: obligation, Contract: "participant-control-evaluation-v2", Valid: true, Passed: true, ModularControl: &ModularControlEvidence{Obligation: obligation, SelectedObligations: []string{obligation}}}
			report := Report{Profile: "modular-control-runtime/v2", Passed: true, Cases: []Case{item}}
			report.Claim = BoundedClaim(report.Profile, report.Cases, ClaimScope{Left: "backend-target:stub"})
			if _, err := checker.EncodeReport(report); err == nil {
				t.Fatal("unbound measured pass was serialized")
			}
		})
	}
}

func TestMixedReportRequiresMeasuredCoordinatesForAPass(t *testing.T) {
	checker, err := NewChecker("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	item := Case{Name: "edge-executes", Contract: "mixed-backend-execution-binding-v1", Valid: true, Passed: true, Basis: HermeticLive, Configuration: "configuration", ToolDigest: "tool", EnvironmentDigest: "environment", MixedBinding: &MixedBackendCaseBinding{Subject: "edge", Condition: "nominal", Components: []MixedComponentCoordinate{{ComponentID: "component"}}}}
	check := func(candidate Case) error {
		report := Report{Profile: "mixed-backend-execution", Passed: true, Cases: []Case{candidate}}
		report.Claim = BoundedClaim(report.Profile, report.Cases, ClaimScope{Left: "backend-target:mixed"})
		return checker.ValidateReport(report)
	}
	if err = check(item); err != nil {
		t.Fatalf("complete finite mixed report was refused: %v", err)
	}
	for _, edit := range []func(*Case){func(c *Case) { c.Configuration = "" }, func(c *Case) { c.ToolDigest = "" }, func(c *Case) { c.EnvironmentDigest = "" }, func(c *Case) { c.MixedBinding = &MixedBackendCaseBinding{Subject: "edge", Condition: "nominal"} }} {
		bad := item
		edit(&bad)
		if err = check(bad); err == nil {
			t.Fatal("a mixed pass omitted measured coordinates")
		}
	}
}
