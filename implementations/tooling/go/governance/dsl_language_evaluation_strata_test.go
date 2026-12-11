package governance

import (
	"maps"
	"slices"
	"testing"
)

func TestDSLLanguageEvaluationBoundStrataReference(t *testing.T) {
	interpreter := languageEvaluationExecutionInterpreter(t)
	for _, tc := range []struct {
		name, failingStratum, path string
		adjust                     func(languageEvaluationExecution, map[string]any)
		rules                      []string
	}{
		{"gating-failure-under-passing-pool", "persona-gates-benchmark-designer", languageEvaluationTestAnalysis, languageEvaluationGateByPersona, []string{"evidence-status"}},
		{"comparison-failure-does-not-gate", "backend-comparison", languageEvaluationTestAnalysis, languageEvaluationSeparateComparison, nil},
		{"out-of-scope-persona-does-not-affect-claim", "", languageEvaluationTestAnalysis, languageEvaluationExcludeAuditor, nil},
		{"subjects-need-workload-in-bound-condition", "", languageEvaluationTestSnapshot, languageEvaluationShiftWorkloadOutsideClaim, []string{"subject-workload"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := languageEvaluationFixture(t)
			languageEvaluationRunFixture(t, interpreter, languageEvaluationBuildExecution, root, "demonstrated")
			bundle := languageEvaluationExecution{
				protocol: languageEvaluationObject(t, root, languageEvaluationTestProtocol),
				snapshot: languageEvaluationObject(t, root, languageEvaluationTestSnapshot),
				analysis: languageEvaluationObject(t, root, languageEvaluationTestAnalysis),
			}
			manifest := languageEvaluationObject(t, root, languageEvaluationTestManifest)
			tc.adjust(bundle, manifest["claim_binding"].(map[string]any)) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
			languageEvaluationWrite(t, root, languageEvaluationTestManifest, manifest)
			languageEvaluationWrite(t, root, languageEvaluationTestProtocol, bundle.protocol)
			languageEvaluationWrite(t, root, languageEvaluationTestSnapshot, bundle.snapshot)
			languageEvaluationWrite(t, root, languageEvaluationTestAnalysis, bundle.analysis)
			languageEvaluationRunFixture(t, interpreter, languageEvaluationRefreshExecution, root, "demonstrated")
			analysis := languageEvaluationObject(t, root, languageEvaluationTestAnalysis)
			checkLanguageEvaluationStrata(t, analysis, tc.failingStratum, tc.name == "gating-failure-under-passing-pool")
			languageEvaluationCompareEvidence(t, root, tc.path, tc.rules)
		})
	}
}

func languageEvaluationGateByPersona(b languageEvaluationExecution, binding map[string]any) {
	languageEvaluationFailAttempts(b, "subject_id", "subject-benchmark-designer-1", "subject-benchmark-designer-2")
	group := languageEvaluationRecord(binding, "strata", 0)
	group["group_id"] = "persona-gates"
	group["partition_by"] = []any{"persona_id"}
}

func languageEvaluationSeparateComparison(b languageEvaluationExecution, binding map[string]any) {
	languageEvaluationFailAttempts(b, "persona_id", "backend-implementer")
	gating := languageEvaluationRecord(binding, "strata", 0)
	comparison := maps.Clone(gating)
	gating["group_id"] = "target-population"
	languageEvaluationExcludePersona(gating, "backend-implementer")
	comparison["group_id"] = "backend-comparison"
	comparison["role"] = "comparison"
	comparison["persona_ids"] = []any{"backend-implementer"}
	binding["strata"] = []any{gating, comparison}
}

func languageEvaluationExcludeAuditor(b languageEvaluationExecution, binding map[string]any) {
	const auditor = "assurance-auditor"
	claim := b.analysis["claim"].(map[string]any)                                //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
	languageEvaluationExcludePersona(claim["scope"].(map[string]any), auditor)   //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
	languageEvaluationExcludePersona(binding["scope"].(map[string]any), auditor) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
	languageEvaluationExcludePersona(languageEvaluationRecord(binding, "strata", 0), auditor)
	languageEvaluationFind(b.protocol, "personas", "persona_id", auditor)["minimum_completed_subjects"] = 0
	b.protocol["sampling_plan"].(map[string]any)["target_total"] = 25 //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
}

func languageEvaluationShiftWorkloadOutsideClaim(b languageEvaluationExecution, binding map[string]any) {
	scope := map[string]any{
		"persona_ids": []any{"benchmark-designer"}, "task_ids": []any{"author-multihost-experiment", "independent-review-change"},
		"tooling_condition_ids": []any{"public-docs-only"}, "variant_ids": []any{"multihost-reference", "review-hidden-assumption-change"},
		"dimension_ids": []any{"usability-comprehension", "reviewability"},
		"measure_ids":   []any{"task-completion", "critical-semantic-errors", "critical-review-items", "majority-missed-critical-items"},
	}
	maps.Copy(b.analysis["claim"].(map[string]any)["scope"].(map[string]any), scope) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
	maps.Copy(binding["scope"].(map[string]any), scope)                              //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
	group := languageEvaluationRecord(binding, "strata", 0)
	group["persona_ids"] = scope["persona_ids"]
	group["tooling_condition_ids"] = scope["tooling_condition_ids"]
	for _, record := range b.protocol["personas"].([]any) { //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		persona := record.(map[string]any) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		if persona["persona_id"] != "benchmark-designer" {
			persona["minimum_completed_subjects"] = 0
		}
	}
	b.protocol["sampling_plan"].(map[string]any)["target_total"] = 5 //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
	const attemptID = "attempt-2"
	attempt := languageEvaluationFind(b.snapshot, "attempts", "attempt_id", attemptID)
	attempt["tooling_condition_id"] = "public-tools"
	for _, record := range b.snapshot["observations"].([]any) { //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		observation := record.(map[string]any) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		if observation["attempt_id"] == attemptID {
			observation["tooling_condition_id"] = "public-tools"
		}
	}
}

func languageEvaluationExcludePersona(group map[string]any, excluded string) {
	group["persona_ids"] = slices.DeleteFunc(group["persona_ids"].([]any), func(item any) bool { //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		return item == excluded
	})
}

func languageEvaluationFailAttempts(b languageEvaluationExecution, key string, affected ...any) {
	failed := make(map[any]bool)
	for _, item := range b.snapshot["observations"].([]any) { //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		observation := item.(map[string]any) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		if observation["measure_id"] == "task-completion" && slices.Contains(affected, observation[key]) {
			failed[observation["attempt_id"]] = true
		}
	}
	for _, item := range b.snapshot["attempts"].([]any) { //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		attempt := item.(map[string]any) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		if failed[attempt["attempt_id"]] {
			attempt["outcome"] = "failed"
		}
	}
	for _, item := range b.snapshot["observations"].([]any) { //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		observation := item.(map[string]any) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		if failed[observation["attempt_id"]] {
			observation["outcome"] = "failed"
			if observation["measure_id"] == "task-completion" {
				observation["value"] = 0
			}
		}
	}
}

func checkLanguageEvaluationStrata(t *testing.T, analysis map[string]any, failingStratum string, pooledPass bool) {
	t.Helper()
	if failingStratum != "" {
		stratum := languageEvaluationFind(analysis, "stratum_results", "stratum_id", failingStratum)
		if stratum == nil || languageEvaluationFind(stratum, "dimension_results", "threshold_result", "fail") == nil {
			t.Errorf("expected a failed dimension threshold in stratum %q", failingStratum)
		}
	}
	if pooledPass {
		for _, record := range analysis["dimension_results"].([]any) { //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
			result := record.(map[string]any) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
			if result["threshold_result"] != "pass" {
				t.Errorf("pooled threshold for %v is %v, want pass", result["dimension_id"], result["threshold_result"])
			}
		}
	}
}
