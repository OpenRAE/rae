package admission

import (
	"slices"
	"strings"
	"testing"
)

func TestArchivalTrialAllocationRequiresDesignedProfileAndExactDraws(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(map[string]any)
	}{
		{name: "baseline"},
		{name: "non-designed compiler", change: func(plan map[string]any) { object(plan["profiles"])["compiler_profile"] = "trial-compiler-v1" }},
		{name: "allocation missing", change: func(plan map[string]any) { delete(plan, "allocation") }},
		{name: "undeclared allocation profile", change: func(plan map[string]any) { object(plan["profiles"])["allocation_profile"] = "none" }},
		{name: "foreign stochastic control", change: func(plan map[string]any) {
			object(at(plan, "allocation", "policy"))["stochastic_control_ref"] = "foreign"
		}},
		{name: "invalid root seed", change: func(plan map[string]any) {
			object(at(plan, "stochastic_controls", "sample-control", "executable_binding", "root_entropy"))["value"] = strings.Repeat("x", 64)
		}},
		{name: "incomplete shuffle", change: func(plan map[string]any) { object(plan["allocation"])["draws"] = []any{} }},
		{name: "changed draw address", change: func(plan map[string]any) {
			object(at(array(at(plan, "allocation", "draws"))[0], "address"))["namespace"] = "foreign"
		}},
		{name: "changed dispatch order", change: func(plan map[string]any) { slices.Reverse(array(at(plan, "allocation", "entry_order"))) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := fixtureObject(t, "fixtures/plans/admitted-trial-plan-v1/valid/factorial-randomized.json")
			if tc.change != nil {
				tc.change(plan)
			}
			if err := trialAllocation(plan, string(controlJSON(t, plan)), ""); (err == nil) != (tc.change == nil) {
				t.Fatalf("trial allocation = %v", err)
			}
		})
	}
}

func TestArchivalTrialRejectsStalePlanHandleAndMalformedRetainedChildren(t *testing.T) {
	owner := boundTestOwner(t)
	structural := schemaOnlyTestOwner(t, owner)
	ref, baseline := archivalStudyInputs(t, structural)
	plan := object(decodeRuleObject(t, string(ref.Plan)))
	plan["plan_digest"] = "sha256:" + strings.Repeat("a", 64)
	stalePlan := archivalExperimentValue(t, structural, trialPlanContract, controlJSON(t, plan))
	if _, err := TrialEntryOrder(owner, stalePlan); err == nil {
		t.Fatal("stale plan handle produced a dispatch order")
	}
	if _, err := TrialPlanProjection(owner, stalePlan, experimentProjectionLimits()); err == nil {
		t.Fatal("stale plan handle produced archival bytes")
	}
	if err := ValidateTrialStudy(owner, TrialStudyInputs{Plan: stalePlan, Study: baseline.Study}); err == nil {
		t.Fatal("stale plan handle admitted a study")
	}
	plan = object(decodeRuleObject(t, string(ref.Plan)))
	entryID := stringAt(object(decodeRuleObject(t, string(ref.Run))), "trial_provenance", "plan_entry_id")
	entry := object(at(plan, "entries", entryID))
	cleanup := at(plan, "cleanup_plans", stringAt(entry, "execution_controls", "cleanup_plan_ref"))
	validEntry, validCleanup := controlJSON(t, entry), controlJSON(t, cleanup)
	if size, err := TrialEntryRetainedBytes(owner, validEntry, validCleanup); err != nil || size <= 0 {
		t.Fatalf("valid retained trial entry size=%d, err=%v", size, err)
	}
	for _, tc := range []struct {
		name           string
		entry, cleanup []byte
	}{
		{"non-object entry", []byte(`[]`), validCleanup},
		{"incomplete entry", []byte(`{}`), validCleanup},
		{"non-object cleanup", validEntry, []byte(`[]`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if size, err := TrialEntryRetainedBytes(owner, tc.entry, tc.cleanup); err == nil || size != 0 {
				t.Fatalf("invalid retained trial entry size=%d, err=%v", size, err)
			}
		})
	}
}
