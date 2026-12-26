package governance

import (
	"strings"
	"testing"
)

type languageEvaluationEvidenceCase struct {
	name, path string
	change     func(map[string]any)
	rules      []string
}

func TestDSLLanguageEvaluationEvidenceReference(t *testing.T) {
	for _, tc := range languageEvaluationEvidenceCases() {
		t.Run(tc.name, func(t *testing.T) {
			root := languageEvaluationFixture(t)
			object := languageEvaluationObject(t, root, tc.path)
			tc.change(object)
			languageEvaluationWrite(t, root, tc.path, object)
			languageEvaluationCompareEvidence(t, root, tc.path, tc.rules)
		})
	}
}

func languageEvaluationEvidenceCases() []languageEvaluationEvidenceCase {
	return []languageEvaluationEvidenceCase{
		{"unknown-claim-scope", languageEvaluationTestAnalysis, func(a map[string]any) {
			scope := a["claim"].(map[string]any)["scope"].(map[string]any)        //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
			scope["task_ids"] = append(scope["task_ids"].([]any), "missing-task") //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		}, []string{"claim-scope"}},
		{"narrower-claim-than-bound", languageEvaluationTestAnalysis, func(a map[string]any) {
			scope := a["claim"].(map[string]any)["scope"].(map[string]any) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
			ids := scope["persona_ids"].([]any)                            //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
			scope["persona_ids"] = ids[:len(ids)-1]
		}, []string{"claim-binding"}},
		{"supplementary-claim-path", languageEvaluationTestSupplement, func(a map[string]any) {
			scope := a["claim"].(map[string]any)["scope"].(map[string]any) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
			scope["task_ids"] = []any{"missing-task"}
		}, []string{"claim-scope"}},
		{"invalid-stratum-role", languageEvaluationTestManifest, func(m map[string]any) {
			languageEvaluationRecord(m["claim_binding"].(map[string]any), "strata", 0)["role"] = "observer" //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		}, []string{"claim-strata"}},
		{"unsafe-claim-evidence", languageEvaluationTestAnalysis, func(a map[string]any) {
			a["claim"].(map[string]any)["evidence_artifacts"].([]any)[0] = "../outside.json" //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		}, []string{"claim-evidence-path"}},
		{"claim-evidence-must-be-file", languageEvaluationTestAnalysis, func(a map[string]any) {
			a["claim"].(map[string]any)["evidence_artifacts"].([]any)[0] = "docs/explain/sdl" //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		}, []string{"claim-evidence-path"}},
		{"unsafe-public-surface", languageEvaluationTestSnapshot, func(s map[string]any) {
			languageEvaluationRecord(s, "public_surface", 0)["artifact"] = "docs/../outside.md"
		}, []string{"public-surface-path"}},
		{"invalid-public-surface-scalar", languageEvaluationTestSnapshot, func(s map[string]any) {
			languageEvaluationRecord(s, "public_surface", 0)["artifact"] = map[string]any{"path": "not-text"}
		}, []string{"public-surface-path"}},
		{"malformed-source-locator", languageEvaluationTestProtocol, func(p map[string]any) {
			languageEvaluationRecord(p, "sources", 0)["locator"] = nil
		}, []string{"source-locator"}},
		{"source-locator-userinfo", languageEvaluationTestProtocol, func(p map[string]any) {
			languageEvaluationRecord(p, "sources", 0)["locator"] = "https://researcher@example.test/paper"
		}, []string{"source-secret"}},
		{"source-locator-secret-query", languageEvaluationTestProtocol, func(p map[string]any) {
			languageEvaluationRecord(p, "sources", 0)["locator"] = "https://example.test/paper?aCCess_%74oken="
		}, []string{"source-secret"}},
		{"source-locator-not-pinned", languageEvaluationTestProtocol, func(p map[string]any) {
			for _, source := range p["sources"].([]any) { //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
				entry := source.(map[string]any) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
				if entry["kind"] == "repository-internal" {
					entry["locator"] = strings.ReplaceAll(entry["locator"].(string), entry["revision"].(string), strings.Repeat("0", 40)) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
				}
			}
		}, []string{"source-pin"}},
		{"closed-protocol-keys", languageEvaluationTestProtocol, func(p map[string]any) {
			languageEvaluationRecord(p, "tasks", 0)["backend_hint"] = "private"
		}, []string{"protocol-shape"}},
		{"protocol-join-with-unknown-id", languageEvaluationTestProtocol, func(p map[string]any) {
			languageEvaluationRecord(p, "tasks", 0)["persona_ids"] = []any{"missing-persona"}
		}, []string{"task-join"}},
		{"malformed-task-scalar", languageEvaluationTestProtocol, func(p map[string]any) {
			languageEvaluationRecord(p, "tasks", 0)["variant_ids"] = 1
		}, []string{"task-join"}},
		{"incomplete-stage-declarations", languageEvaluationTestProtocol, func(p map[string]any) {
			measure := languageEvaluationRecord(p, "measures", 0)
			applicability := measure["stage_applicability"].([]any) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
			measure["stage_applicability"] = applicability[:len(applicability)-1]
		}, []string{"measure-stage-coverage"}},
		{"incomplete-workload-plan", languageEvaluationTestProtocol, func(p map[string]any) {
			plan := p["execution_plan"].(map[string]any)                                      //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
			plan["subject_task_requirements"] = plan["subject_task_requirements"].([]any)[:1] //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		}, []string{"subject-workload-plan"}},
		{"required-catalog-coverage", languageEvaluationTestProtocol, func(p map[string]any) {
			languageEvaluationRemove(p, "dimensions", "dimension_id", "reviewability")
			languageEvaluationRemove(p, "thresholds", "dimension_id", "reviewability")
			languageEvaluationRemove(p, "personas", "persona_id", "assurance-auditor")
			languageEvaluationRemove(p, "tasks", "kind", "ambiguous")
		}, []string{"dimension-coverage", "persona-coverage", "task-kind-coverage"}},
		{"catalog-entry-limit", languageEvaluationTestProtocol, func(p map[string]any) {
			first := languageEvaluationRecord(p, "sources", 0)
			sources := make([]any, 129)
			for i := range sources {
				sources[i] = first
			}
			p["sources"] = sources
		}, []string{"protocol-shape"}},
		{"execution-record-limit", languageEvaluationTestSnapshot, func(s map[string]any) {
			deviation := map[string]any{
				"deviation_id": "deviation", "scope": "all", "severity": "minor", "disposition": "keep", "rationale": "test",
			}
			deviations := make([]any, 20_001)
			for i := range deviations {
				deviations[i] = deviation
			}
			s["deviations"] = deviations
		}, []string{"snapshot-shape"}},
		{"not-started-with-attempts", languageEvaluationTestSnapshot, func(s map[string]any) {
			s["attempts"] = []any{map[string]any{"attempt_id": "fabricated"}}
		}, []string{"not-started-observations"}},
		{"not-started-demonstration", languageEvaluationTestAnalysis, func(a map[string]any) {
			a["evidence_status"] = "demonstrated"
		}, []string{"evidence-status"}},
		{"complete-without-required-coverage", languageEvaluationTestSnapshot, func(s map[string]any) {
			s["execution_status"] = "complete"
			s["ethics_review"].(map[string]any)["status"] = "approved" //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		}, []string{"completion-coverage"}},
		{"stale-measure-result", languageEvaluationTestAnalysis, func(a map[string]any) {
			languageEvaluationRecord(a, "measure_results", 0)["value"] = 1
		}, []string{"analysis-measure-drift"}},
	}
}

func languageEvaluationRemove(object map[string]any, listKey, field, value string) {
	var kept []any
	for _, record := range object[listKey].([]any) { //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		if record.(map[string]any)[field] != value { //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
			kept = append(kept, record)
		}
	}
	object[listKey] = kept
}

func languageEvaluationCompareEvidence(t *testing.T, root, path string, rules []string) {
	t.Helper()
	report, err := CheckResearch(t.Context(), ResearchRequest{Tool: languageEvaluationTestTool, Root: root})
	if err != nil {
		t.Fatal(err)
	}
	wantExit := 0
	if len(rules) != 0 {
		wantExit = 1
	}
	if report.ExitCode != wantExit || report.Text != "" {
		t.Errorf("Go exit %d and text %q, want exit %d and empty text", report.ExitCode, report.Text, wantExit)
	}
	languageEvaluationCheckRules(t, "Go", report.Findings, path, rules)
}

func languageEvaluationCheckRules(t *testing.T, checker string, findings []Finding, expectedPath string, rules []string) {
	t.Helper()
	if len(rules) == 0 && len(findings) != 0 {
		t.Errorf("%s reported findings for an accepted fixture: %v", checker, findings)
	}
	for _, rule := range rules {
		path := expectedPath
		if rule == "claim-strata" {
			path = languageEvaluationTestAnalysis
		}
		if rule == "source-secret" || rule == "source-locator" {
			path = ""
		}
		if !languageEvaluationHasFinding(findings, "dsl-evaluation-"+rule, path) {
			t.Errorf("%s is missing rule %s at %q in %v", checker, rule, path, findings)
		}
	}
}

func languageEvaluationHasFinding(findings []Finding, rule, path string) bool {
	for _, finding := range findings {
		if finding.RuleID == rule && ((finding.Path == nil && path == "") || (finding.Path != nil && *finding.Path == path)) {
			return true
		}
	}
	return false
}
