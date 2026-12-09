package governance

import (
	"math"
	"math/big"
	"slices"
)

func (site dslFindingSite) validateReviews(exec dslExecution) map[string]int {
	counts := map[string]int{}
	for _, raw := range site.study.execution[researchReviewsField] {
		row := object(raw)
		if !researchFields(row, dslReviewKeys) {
			continue
		}
		id := pythonStr(row.get("review_id"))
		attemptID, reviewerID := scientificString(row, "attempt_id"), scientificString(row, "reviewer_subject_id")
		attempt, reviewer := exec.attempts[attemptID], exec.subjects[reviewerID]
		if attempt == nil || reviewer == nil {
			site.add("review-join", id+": unknown attempt or reviewer")
			continue
		}
		task := site.study.catalogs["tasks"][scientificString(attempt, "task_id")]
		if !relatedWorkEqual(row.get("task_id"), attempt.get("task_id")) || !relatedWorkEqual(row.get("variant_id"), attempt.get("variant_id")) ||
			reviewerID == scientificString(attempt, researchSubjectID) || reviewer.get("consent_status") != researchConsentRecorded ||
			!dslValueSet(task, researchArtifactStageIDs)["review-judgment"] || !dslValueSet(task, researchPersonaIDs)[scientificString(reviewer, researchPersonaID)] {
			site.add("review-join", id+": review does not match an eligible independent reviewer and parent task")
		}
		confidence, numeric := dslNumber(row.get("confidence"))
		if !researchBoundedText(row.get("judgment"), 500) || !numeric || math.IsNaN(confidence) || confidence < 0 || confidence > 1 ||
			!researchHasID(row.get("rationale_code")) || !researchBoundedText(row.get("fixed_at"), 100) {
			site.add("review-shape", id+": invalid fixed judgment")
		}
		counts[attemptID]++
	}
	return counts
}

func (site dslFindingSite) validateDisagreements() {
	s := site.study
	reviews := dslByID(s.execution[researchReviewsField], "review_id")
	for _, raw := range s.execution["disagreements"] {
		row := object(raw)
		if !researchFields(row, dslDisagreementKeys) {
			continue
		}
		id := pythonStr(row.get("disagreement_id"))
		ids, valid := dslNonemptyStrings(row.get("review_ids"))
		attempts := map[string]bool{}
		for _, id := range ids {
			if review := reviews[id]; review != nil {
				attempts[pythonStr(review.get("attempt_id"))] = true
			}
		}
		if !valid || len(ids) < 2 || len(sdlCatalogDifference(sdlCatalogSet(ids), s.executionIDs["review_ids"])) > 0 || len(attempts) != 1 {
			site.add("disagreement-join", id+": reviews must share one parent attempt")
		}
		if row.get("originals_preserved") != true {
			site.add("disagreement-preservation", id+": originals must be preserved")
		}
	}
}

type dslTaskShape struct{ task, condition, variant string }

type dslCompletion struct {
	workloads       map[string][]*mapping
	shapes          map[dslTaskShape]bool
	reviewsComplete bool
}

func (site dslFindingSite) validateCompletion(exec dslExecution, reviews map[string]int) {
	s := site.study
	completion := s.scopedWorkloads(exec, reviews)
	people, active := s.completedPersonas(exec, completion.workloads)
	gap := s.hasWorkloadGap(exec, completion.workloads)
	if gap {
		site.add("subject-workload", "complete execution does not satisfy every active subject's assigned task groups")
	}
	target, validTarget := pythonInteger(object(s.protocol.get("sampling_plan")).get("target_total"), true)
	ethics := scientificString(object(s.snapshot.get("ethics_review")), researchStatusField)
	if ethics != "approved" || !validTarget || target.Cmp(big.NewInt(int64(active))) > 0 || !s.personaFloorsMet(people) ||
		!s.taskShapesComplete(completion.shapes) || !completion.reviewsComplete || gap {
		site.add("completion-coverage", "complete execution lacks approved ethics, subject workload/minima, task/condition/variant coverage, or required independent reviews")
	}
}

func (s *dslStudy) scopedWorkloads(exec dslExecution, reviews map[string]int) dslCompletion {
	result := dslCompletion{workloads: map[string][]*mapping{}, shapes: map[dslTaskShape]bool{}, reviewsComplete: true}
	for id, attempt := range exec.attempts {
		if attempt.get("outcome") == researchWithdrawn || !dslAttemptInScope(attempt, s.scope) {
			continue
		}
		subjectID := scientificString(attempt, researchSubjectID)
		task, condition, variant := scientificString(attempt, "task_id"), scientificString(attempt, "tooling_condition_id"), scientificString(attempt, "variant_id")
		result.workloads[subjectID] = append(result.workloads[subjectID], attempt)
		result.shapes[dslTaskShape{task, condition, variant}] = true
		if dslValueSet(s.catalogs["tasks"][task], researchArtifactStageIDs)["review-judgment"] && reviews[id] == 0 {
			result.reviewsComplete = false
		}
	}
	return result
}

func dslAttemptInScope(attempt *mapping, scope map[string]map[string]bool) bool {
	return scope[researchTaskIDs][scientificString(attempt, "task_id")] &&
		scope[researchPersonaIDs][scientificString(attempt, researchPersonaID)] &&
		scope[researchToolingConditionIDs][scientificString(attempt, "tooling_condition_id")] &&
		scope[researchVariantIDs][scientificString(attempt, "variant_id")]
}

func (s *dslStudy) completedPersonas(exec dslExecution, workloads map[string][]*mapping) (map[string]int, int) {
	counts := map[string]int{}
	active := 0
	for subject, attempts := range workloads {
		row := exec.subjects[subject]
		persona := scientificString(row, researchPersonaID)
		if len(attempts) > 0 && row.get("consent_status") == researchConsentRecorded && s.scope[researchPersonaIDs][persona] {
			counts[persona]++
			active++
		}
	}
	return counts, active
}

func (s *dslStudy) personaFloorsMet(counts map[string]int) bool {
	for id := range s.scope[researchPersonaIDs] {
		if count, valid := pythonInteger(s.catalogs[researchPersonasField][id].get("minimum_completed_subjects"), true); valid && count.Cmp(big.NewInt(int64(counts[id]))) > 0 {
			return false
		}
	}
	return true
}

func (s *dslStudy) taskShapesComplete(actual map[dslTaskShape]bool) bool {
	for id := range s.scope[researchTaskIDs] {
		task := s.catalogs["tasks"][id]
		conditions := dslIntersect(dslValueSet(task, researchToolingConditionIDs), s.scope[researchToolingConditionIDs])
		variants := dslIntersect(dslValueSet(task, researchVariantIDs), s.scope[researchVariantIDs])
		for condition := range conditions {
			for variant := range variants {
				if !actual[dslTaskShape{id, condition, variant}] {
					return false
				}
			}
		}
	}
	return true
}

func (s *dslStudy) hasWorkloadGap(exec dslExecution, workloads map[string][]*mapping) bool {
	requirements := dslRows(object(s.protocol.get("execution_plan")).get("subject_task_requirements"))
	for id, subject := range exec.subjects {
		if subject.get("consent_status") != researchConsentRecorded || !s.scope[researchPersonaIDs][scientificString(subject, researchPersonaID)] {
			continue
		}
		if s.subjectWorkloadGap(workloads[id], requirements) {
			return true
		}
	}
	return false
}

func (s *dslStudy) subjectWorkloadGap(attempts []*mapping, requirements []any) bool {
	for _, raw := range requirements {
		row := object(raw)
		kinds, validKinds := dslNonemptyStrings(row.get("task_kinds"))
		minimum, validMinimum := pythonInteger(row.get("minimum_assigned_attempts"), false)
		if !validKinds || !validMinimum {
			continue
		}
		count := 0
		for _, attempt := range attempts {
			task := s.catalogs["tasks"][scientificString(attempt, "task_id")]
			if slices.Contains(kinds, scientificString(task, researchKindField)) {
				count++
			}
		}
		if minimum.Cmp(big.NewInt(int64(count))) > 0 {
			return true
		}
	}
	return false
}
