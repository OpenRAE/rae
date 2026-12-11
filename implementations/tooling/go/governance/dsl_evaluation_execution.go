package governance

import (
	"fmt"
	"maps"
	"slices"
)

const dslAttemptJoinRule = "attempt-join"

func (site dslFindingSite) validateAttempts(exec dslExecution) {
	s := site.study
	for _, raw := range s.execution[researchAttemptsField] {
		row := object(raw)
		id, typed := row.get("attempt_id").(string)
		if !typed || !researchFields(row, dslAttemptKeys) {
			continue
		}
		subjectID, taskID := scientificString(row, researchSubjectID), scientificString(row, "task_id")
		task, subject := s.catalogs["tasks"][taskID], exec.subjects[subjectID]
		outcome := row.get("outcome")
		if !dslOptions(outcome, dslAttemptOutcomes) {
			site.add("attempt-outcome", id+": invalid outcome")
		}
		if task == nil || subject == nil {
			site.add(dslAttemptJoinRule, id+": unknown task or subject")
			continue
		}
		site.attemptJoins(row, task, subject, id, taskID)
		if exec.withdrawn[subjectID] != (outcome == researchWithdrawn) {
			site.add("withdrawal-join", id+": withdrawn subject and attempt outcome disagree")
		}
		site.attemptIdentity(row, id)
	}
}

func (site dslFindingSite) attemptIdentity(row *mapping, id string) {
	if !researchHasID(row.get("study_run_id")) {
		site.add("attempt-identity", id+": invalid study run id")
	}
	if !researchBoundedText(row.get("started_at"), 100) || !researchBoundedText(row.get("ended_at"), 100) {
		site.add("attempt-identity", id+": timestamps must be text")
	}
	if _, valid := stringList(row.get("observation_ids"), true); !valid {
		site.add("attempt-observation-join", id+": invalid observation ids")
	}
}

func (site dslFindingSite) attemptJoins(row, task, subject *mapping, id, taskID string) {
	persona, variant := scientificString(row, researchPersonaID), scientificString(row, "variant_id")
	if persona != scientificString(subject, researchPersonaID) || !dslValueSet(task, researchPersonaIDs)[persona] ||
		!dslValueSet(task, researchToolingConditionIDs)[scientificString(row, "tooling_condition_id")] || !dslValueSet(task, researchVariantIDs)[variant] {
		site.add(dslAttemptJoinRule, id+": subject, persona, task, condition, or variant mismatch")
	}
	namedVariant := site.study.catalogs["variants"][variant]
	if namedVariant == nil || scientificString(namedVariant, "task_id") != taskID {
		site.add(dslAttemptJoinRule, id+": variant belongs to another task")
	}
}

func (site dslFindingSite) validateObservations(exec dslExecution) {
	s := site.study
	for _, raw := range s.execution[researchObservationsField] {
		row := object(raw)
		if !researchFields(row, dslObservationKeys) {
			continue
		}
		id, idOK := row.get("observation_id").(string)
		key, valid := dslObservationKey(row)
		if !idOK || !valid {
			site.add("observation-identity", "observation identity fields must be text")
			continue
		}
		site.recordObservation(exec, row, key, id)
		attempt, measure, task := exec.attempts[key.attempt], s.catalogs["measures"][key.measure], s.catalogs["tasks"][scientificString(row, "task_id")]
		if attempt == nil || measure == nil || task == nil {
			site.add("observation-join", id+": unknown parent attempt, task, or measure")
			continue
		}
		site.observationJoins(row, attempt, measure, task, key, id)
		site.observationValue(row, key.measure, id)
		refs, valid := stringList(row.get("evidence_refs"), true)
		if !valid || slices.ContainsFunc(refs, func(ref string) bool { return !dslSafePath(s.repo, ref) }) {
			site.add("observation-evidence", id+": evidence refs must be repository-confined paths")
		}
	}
}

func (site dslFindingSite) recordObservation(exec dslExecution, row *mapping, key dslOpportunity, id string) {
	if exec.observed[key] != nil {
		site.add("observation-identity", "duplicate attempt-measure-stage observation at "+id)
	}
	exec.observed[key] = row
	if exec.children[key.attempt] == nil {
		exec.children[key.attempt] = map[string]bool{}
	}
	exec.children[key.attempt][id] = true
}

func dslObservationKey(row *mapping) (dslOpportunity, bool) {
	attempt, attemptOK := row.get("attempt_id").(string)
	measure, measureOK := row.get(researchMeasureID).(string)
	stage, stageOK := row.get("artifact_stage").(string)
	return dslOpportunity{attempt, measure, stage}, attemptOK && measureOK && stageOK
}

func (site dslFindingSite) observationJoins(row, attempt, measure, task *mapping, key dslOpportunity, id string) {
	parentFields := []string{"study_run_id", "task_id", researchPersonaID, researchSubjectID, "tooling_condition_id", "variant_id", "outcome"}
	if !relatedWorkEqual(row.get("protocol_revision"), site.study.protocol.get("revision")) ||
		slices.ContainsFunc(parentFields, func(field string) bool { return !relatedWorkEqual(row.get(field), attempt.get(field)) }) {
		site.add("observation-parent-join", id+": observation does not match its parent attempt")
	}
	expected := dslIntersect(dslValueSet(task, researchDimensionIDs), dslValueSet(measure, researchDimensionIDs))
	dimensions, valid := dslNonemptyStrings(row.get(researchDimensionIDs))
	stages, _ := dslMeasureStages(measure, scientificString(attempt, "task_id"), scientificString(attempt, "variant_id"))
	if !dslValueSet(task, researchArtifactStageIDs)[key.stage] || !slices.Contains(stages, key.stage) ||
		!dslValueSet(measure, researchTaskIDs)[scientificString(row, "task_id")] || !valid || !maps.Equal(sdlCatalogSet(dimensions), expected) {
		site.add("observation-task-join", id+": stage, measure, or dimensions are not declared for the task")
	}
}

func (site dslFindingSite) observationValue(row *mapping, measure, id string) {
	outcome := row.get("outcome")
	if !dslOptions(outcome, dslObservationOutcomes) {
		site.add("observation-outcome", id+": invalid outcome")
	}
	raw := row.get("value")
	number, numeric := dslNumber(raw)
	valid := raw == nil
	switch {
	case measure == "task-completion":
		expected := 0.0
		if outcome == "completed" {
			expected = 1
		}
		valid = numeric && number == expected
	case outcome == "completed" || outcome == researchFailed:
		valid = numeric
	}
	if !valid {
		site.add("observation-value", id+": value does not represent its attempt outcome")
	}
}

func dslMeasureStages(measure *mapping, task, variant string) ([]string, error) {
	value := measure.get("stage_applicability")
	rows, isList := value.([]any)
	id := pythonStr(measure.get(researchMeasureID))
	if measure.has("stage_applicability") && !isList {
		return nil, fmt.Errorf("%s: stage applicability must be a list", id)
	}
	var stages []string
	matches := 0
	for _, raw := range rows {
		row := object(raw)
		if scientificString(row, "task_id") != task {
			continue
		}
		variants, ok := dslNonemptyStrings(row.get(researchVariantIDs))
		candidates, valid := dslNonemptyStrings(row.get(researchArtifactStageIDs))
		if ok && valid && slices.Contains(variants, variant) {
			matches++
			stages = candidates
		}
	}
	if matches != 1 {
		return nil, fmt.Errorf("%s: expected one stage declaration for %s/%s", id, task, variant)
	}
	return stages, nil
}

func (site dslFindingSite) validateOpportunities(exec dslExecution) {
	expected, absent := 0, false
	for _, id := range exec.attemptOrder {
		count, missing := site.attemptCoverage(exec, id, exec.attempts[id])
		expected += count
		absent = absent || missing
	}
	invalid := absent || expected != len(exec.observed)
	if invalid {
		site.add("opportunity-coverage", "observations must exactly cover every non-withdrawn protocol-declared attempt-measure-stage opportunity")
	}
	for _, id := range exec.attemptOrder {
		attempt := exec.attempts[id]
		if children, valid := stringList(attempt.get("observation_ids"), true); valid && !maps.Equal(sdlCatalogSet(children), exec.children[id]) {
			site.add("attempt-observation-join", id+": observation ids do not match child records")
		}
	}
}

func (site dslFindingSite) attemptCoverage(exec dslExecution, id string, attempt *mapping) (int, bool) {
	task, variant := scientificString(attempt, "task_id"), scientificString(attempt, "variant_id")
	withdrawn := attempt.get("outcome") == researchWithdrawn
	count, missing := 0, false
	for measureID, measure := range site.study.catalogs["measures"] {
		if !dslValueSet(measure, researchTaskIDs)[task] {
			continue
		}
		stages, _ := dslMeasureStages(measure, task, variant)
		for stage := range sdlCatalogSet(stages) {
			if withdrawn {
				continue
			}
			count++
			missing = missing || exec.observed[dslOpportunity{id, measureID, stage}] == nil
		}
	}
	return count, missing
}
