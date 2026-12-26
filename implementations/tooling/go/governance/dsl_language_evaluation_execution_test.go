package governance

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"testing"
)

type languageEvaluationExecution struct {
	protocol, snapshot, analysis map[string]any
}

func TestDSLLanguageEvaluationCompleteExecutionReference(t *testing.T) {
	for _, tc := range []struct{ status, successes, value, threshold string }{
		{"demonstrated", "29", "1.0", "pass"},
		{"refuted", "0", "0.0", "fail"},
	} {
		t.Run(tc.status, func(t *testing.T) {
			root := languageEvaluationFixture(t)
			languageEvaluationApplyRecorded(t, root, tc.status)
			analysis := languageEvaluationObject(t, root, languageEvaluationTestAnalysis)
			languageEvaluationAssertResult(t, analysis, "measure_results", "measure_id", "task-completion", map[string]string{
				"numerator": tc.successes, "denominator": "29", "value": tc.value, "status": "evaluated",
			})
			languageEvaluationAssertResult(t, analysis, "measure_results", "measure_id", "semantic-rework-cycles", map[string]string{
				"denominator": "38", "value": "0.0", "statistic": "median",
			})
			for _, id := range []string{"usability-comprehension", "effectiveness-productivity"} {
				languageEvaluationAssertResult(t, analysis, "dimension_results", "dimension_id", id, map[string]string{
					"threshold_result": tc.threshold,
				})
			}
			languageEvaluationCompareEvidence(t, root, languageEvaluationTestAnalysis, nil)
		})
	}
}

func TestDSLLanguageEvaluationExecutionGraphReference(t *testing.T) {
	base := languageEvaluationFixture(t)
	languageEvaluationApplyRecorded(t, base, "demonstrated")
	for _, tc := range languageEvaluationExecutionCases() {
		t.Run(tc.name, func(t *testing.T) {
			root := languageEvaluationFixture(t)
			bundle := languageEvaluationExecution{
				protocol: languageEvaluationObject(t, base, languageEvaluationTestProtocol),
				snapshot: languageEvaluationObject(t, base, languageEvaluationTestSnapshot),
				analysis: languageEvaluationObject(t, base, languageEvaluationTestAnalysis),
			}
			tc.change(bundle)
			languageEvaluationWrite(t, root, languageEvaluationTestProtocol, bundle.protocol)
			languageEvaluationWrite(t, root, languageEvaluationTestSnapshot, bundle.snapshot)
			languageEvaluationWrite(t, root, languageEvaluationTestAnalysis, bundle.analysis)
			if tc.refreshed {
				languageEvaluationApplyRecorded(t, root, tc.name)
			}
			languageEvaluationCompareEvidence(t, root, tc.path, tc.rules)
		})
	}
}

type languageEvaluationExecutionCase struct {
	name, path string
	refreshed  bool // The recording holds the analysis of the changed snapshot.
	change     func(languageEvaluationExecution)
	rules      []string
}

func languageEvaluationExecutionCases() []languageEvaluationExecutionCase {
	const snapshot, analysis = languageEvaluationTestSnapshot, languageEvaluationTestAnalysis
	cases := []languageEvaluationExecutionCase{
		{"missing-stratum-results", analysis, false, func(b languageEvaluationExecution) {
			b.analysis["stratum_results"] = []any{}
		}, []string{"stratum-coverage"}},
		{"stale-stratum-results", analysis, false, func(b languageEvaluationExecution) {
			first := languageEvaluationRecord(b.analysis, "stratum_results", 0)
			languageEvaluationRecord(first, "measure_results", 0)["denominator"] = 274
		}, []string{"stratum-drift"}},
		{"unsupported-refutation", analysis, false, func(b languageEvaluationExecution) {
			b.analysis["evidence_status"] = "refuted"
		}, []string{"evidence-status"}},
		{"supported-partial", analysis, true, func(b languageEvaluationExecution) {
			b.snapshot["execution_status"] = "in_progress"
		}, nil},
		{"unsupported-untested", analysis, false, func(b languageEvaluationExecution) {
			b.snapshot["execution_status"] = "in_progress"
			b.analysis["execution_status"] = "in_progress"
			b.analysis["evidence_status"] = "untested"
		}, []string{"evidence-status"}},
		{"disconnected-observation", snapshot, false, func(b languageEvaluationExecution) {
			observation := languageEvaluationRecord(b.snapshot, "observations", 0)
			observation["persona_id"] = "assurance-auditor"
			observation["artifact_stage"] = "review-judgment"
		}, []string{"observation-parent-join", "observation-task-join"}},
		{"observation-outside-declared-stage", snapshot, false, func(b languageEvaluationExecution) {
			first := languageEvaluationFind(b.snapshot, "observations", "measure_id", "task-completion")
			first["artifact_stage"] = "authored"
		}, []string{"observation-task-join", "opportunity-coverage"}},
		{"unsafe-observation-evidence", snapshot, false, func(b languageEvaluationExecution) {
			languageEvaluationRecord(b.snapshot, "observations", 0)["evidence_refs"] = []any{"docs/../outside.json"}
		}, []string{"observation-evidence"}},
		{"boolean-observation-value", snapshot, false, func(b languageEvaluationExecution) {
			languageEvaluationRecord(b.snapshot, "observations", 0)["value"] = true
		}, []string{"observation-value"}},
		{"omitted-observation", snapshot, true, func(b languageEvaluationExecution) {
			observations := b.snapshot["observations"].([]any) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
			languageEvaluationOmitObservation(b, len(observations)-1)
		}, []string{"opportunity-coverage"}},
		{"omitted-declared-artifact-stage", snapshot, true, func(b languageEvaluationExecution) {
			for i, value := range b.snapshot["observations"].([]any) { //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
				observation := value.(map[string]any) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
				if observation["measure_id"] == "untraced-critical-changes" && observation["task_id"] == "author-multihost-experiment" && observation["artifact_stage"] == "compiled" {
					languageEvaluationOmitObservation(b, i)
					return
				}
			}
		}, []string{"opportunity-coverage"}},
		{"missing-outcome-stays-partial", analysis, true, languageEvaluationMarkAttemptMissing, nil},
		{"withdrawal-through-parent-graph", analysis, true, languageEvaluationWithdrawSubject, nil},
		{"complete-with-incomplete-workload", snapshot, true, languageEvaluationOmitSubjectWorkload, []string{"subject-workload"}},
		{"valid-disagreement", snapshot, false, func(b languageEvaluationExecution) {
			languageEvaluationAddDisagreement(b)
		}, nil},
		{"disagreement-about-different-attempt", snapshot, false, func(b languageEvaluationExecution) {
			disagreement := languageEvaluationAddDisagreement(b)
			disagreement["review_ids"].([]any)[1] = languageEvaluationRecord(b.snapshot, "reviews", 1)["review_id"] //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		}, []string{"disagreement-join"}},
		{"adjudication-discards-originals", snapshot, false, func(b languageEvaluationExecution) {
			languageEvaluationAddDisagreement(b)["originals_preserved"] = false
		}, []string{"disagreement-preservation"}},
	}
	for _, tc := range []struct {
		name, field string
		value       any
	}{
		{"empty-judgment", "judgment", ""},
		{"boolean-confidence", "confidence", true},
		{"text-confidence", "confidence", "high"},
		{"low-confidence", "confidence", -0.1},
		{"high-confidence", "confidence", 1.1},
		{"bad-rationale", "rationale_code", "not a valid rationale id"},
		{"empty-fixed-at", "fixed_at", ""},
	} {
		cases = append(cases, languageEvaluationExecutionCase{tc.name, snapshot, false, func(b languageEvaluationExecution) {
			languageEvaluationRecord(b.snapshot, "reviews", 0)[tc.field] = tc.value
		}, []string{"review-shape"}})
	}
	return append(cases, languageEvaluationReviewerCases()...)
}

func languageEvaluationReviewerCases() []languageEvaluationExecutionCase {
	var cases []languageEvaluationExecutionCase
	for _, tc := range []struct{ name, field, value string }{
		{"self-review", "reviewer_subject_id", "subject-benchmark-designer-0"},
		{"ineligible-reviewer-persona", "reviewer_subject_id", "subject-scenario-author-0"},
		{"unknown-reviewer", "reviewer_subject_id", "unknown-reviewer"},
		{"wrong-parent-task", "task_id", "author-multihost-experiment"},
		{"wrong-parent-variant", "variant_id", "different-variant"},
	} {
		cases = append(cases, languageEvaluationExecutionCase{tc.name, languageEvaluationTestSnapshot, false, func(b languageEvaluationExecution) {
			languageEvaluationRecord(b.snapshot, "reviews", 0)[tc.field] = tc.value
		}, []string{"review-join"}})
	}
	return append(cases,
		languageEvaluationExecutionCase{"withdrawn-reviewer", languageEvaluationTestSnapshot, false, func(b languageEvaluationExecution) {
			reviewer := languageEvaluationRecord(b.snapshot, "reviews", 0)["reviewer_subject_id"]
			languageEvaluationFind(b.snapshot, "subjects", "subject_id", reviewer)["consent_status"] = "withdrawn"
		}, []string{"review-join"}},
		languageEvaluationExecutionCase{"task-without-review-stage", languageEvaluationTestSnapshot, false, func(b languageEvaluationExecution) {
			taskID := languageEvaluationRecord(b.snapshot, "reviews", 0)["task_id"]
			task := languageEvaluationFind(b.protocol, "tasks", "task_id", taskID)
			task["artifact_stage_ids"] = slices.DeleteFunc(task["artifact_stage_ids"].([]any), func(value any) bool { //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
				return value == "review-judgment"
			})
		}, []string{"review-join"}})
}

func languageEvaluationOmitObservation(b languageEvaluationExecution, index int) {
	observation := languageEvaluationRecord(b.snapshot, "observations", index)
	b.snapshot["observations"] = slices.Delete(b.snapshot["observations"].([]any), index, index+1) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
	parent := languageEvaluationFind(b.snapshot, "attempts", "attempt_id", observation["attempt_id"])
	parent["observation_ids"] = slices.DeleteFunc(parent["observation_ids"].([]any), func(value any) bool { //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		return value == observation["observation_id"]
	})
}

func languageEvaluationMarkAttemptMissing(b languageEvaluationExecution) {
	attempt := languageEvaluationRecord(b.snapshot, "attempts", 0)
	attempt["outcome"] = "missing"
	for _, record := range b.snapshot["observations"].([]any) { //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		observation := record.(map[string]any) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		if observation["attempt_id"] != attempt["attempt_id"] {
			continue
		}
		observation["outcome"] = "missing"
		observation["value"] = nil
		if observation["measure_id"] == "task-completion" {
			observation["value"] = 0
		}
	}
}

func languageEvaluationOmitSubjectWorkload(b languageEvaluationExecution) {
	languageEvaluationRemove(b.snapshot, "attempts", "attempt_id", "attempt-3")
	languageEvaluationRemove(b.snapshot, "observations", "attempt_id", "attempt-3")
	languageEvaluationRemove(b.snapshot, "reviews", "attempt_id", "attempt-3")
}

func languageEvaluationWithdrawSubject(b languageEvaluationExecution) {
	subject := languageEvaluationRecord(b.snapshot, "subjects", 0)
	subject["consent_status"] = "withdrawn"
	subjectID := subject["subject_id"]
	b.snapshot["execution_status"] = "in_progress"
	b.snapshot["withdrawals"] = []any{map[string]any{
		"subject_id": subjectID, "recorded_at": "2026-07-15T11:00:00Z", "retained_aggregate_only": true,
	}}
	withdrawnAttempts := make(map[any]bool)
	for _, item := range b.snapshot["attempts"].([]any) { //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		attempt := item.(map[string]any) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		if attempt["subject_id"] == subjectID {
			attempt["outcome"] = "withdrawn"
			attempt["observation_ids"] = []any{}
			withdrawnAttempts[attempt["attempt_id"]] = true
		}
	}
	b.snapshot["observations"] = slices.DeleteFunc(b.snapshot["observations"].([]any), func(item any) bool { //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		return withdrawnAttempts[item.(map[string]any)["attempt_id"]] //nolint:errcheck // The seeded test fixture has this declared shape.
	})
	b.snapshot["reviews"] = slices.DeleteFunc(b.snapshot["reviews"].([]any), func(item any) bool { //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		review := item.(map[string]any) //nolint:errcheck // The seeded test fixture has this declared shape.
		return withdrawnAttempts[review["attempt_id"]] || review["reviewer_subject_id"] == subjectID
	})
}

func languageEvaluationAddDisagreement(b languageEvaluationExecution) map[string]any {
	first := languageEvaluationRecord(b.snapshot, "reviews", 0)
	second := maps.Clone(first)
	second["review_id"] = "review-1-second"
	second["reviewer_subject_id"] = "subject-benchmark-designer-2"
	second["judgment"] = "does not match sealed intent"
	second["rationale_code"] = "semantic-mismatch"
	b.snapshot["reviews"] = append(b.snapshot["reviews"].([]any), second) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
	result := map[string]any{
		"disagreement_id": "disagreement-attempt-1", "review_ids": []any{first["review_id"], second["review_id"]},
		"status": "resolved", "adjudication": "original fixed judgments retained with the adjudication", "originals_preserved": true,
	}
	b.snapshot["disagreements"] = append(b.snapshot["disagreements"].([]any), result) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
	return result
}

func languageEvaluationFind(object map[string]any, listKey, field string, value any) map[string]any {
	for _, item := range object[listKey].([]any) { //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		record := item.(map[string]any) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		if record[field] == value {
			return record
		}
	}
	return nil
}

// languageEvaluationApplyRecorded writes the documents that the retired
// reference produced for one case at revision 456687cb4aee.
func languageEvaluationApplyRecorded(t *testing.T, root, name string) {
	t.Helper()
	file, err := os.Open("testdata/dsl-execution-reference.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	source, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	var recorded map[string]map[string]json.RawMessage
	if err := json.NewDecoder(source).Decode(&recorded); err != nil {
		t.Fatal(err)
	}
	if len(recorded[name]) == 0 {
		t.Fatalf("no recorded execution for %s", name)
	}
	for document, data := range recorded[name] {
		testWrite(t, root, document, data)
	}
}

func languageEvaluationAssertResult(t *testing.T, object map[string]any, key, idKey, id string, want map[string]string) {
	t.Helper()
	record := languageEvaluationFind(object, key, idKey, id)
	for field, expected := range want {
		if got := record[field]; fmt.Sprint(got) != expected {
			t.Errorf("%s %s got %v, want %s", id, field, got, expected)
		}
	}
}
