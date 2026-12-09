package governance

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
)

type dslMeasureTally struct {
	aggregation              string
	withdrawn, opportunities int
	outcomes                 map[string]int
	values                   []float64
	observationIDs           []string
	err                      error
}

type dslMeasures struct {
	rows  map[string]map[string]any
	order []string
}

type dslMeasureInput struct {
	scope      map[string]map[string]bool
	experience map[string]bool
	subjects   map[string]*mapping
	withdrawn  map[string]bool
	observed   map[dslOpportunity]*mapping
}

func (s *dslStudy) recomputeMeasures(scope map[string]map[string]bool, experience map[string]bool) (dslMeasures, error) {
	input, err := s.measureInput(scope, experience)
	if err != nil {
		return dslMeasures{}, err
	}
	order := dslRecordOrder(dslRows(s.protocol.get("measures")), researchMeasureID)
	tallies := map[string]*dslMeasureTally{}
	enabled := []string{}
	for _, id := range order {
		if scope[researchMeasureIDs][id] {
			tallies[id] = &dslMeasureTally{aggregation: scientificString(s.catalogs["measures"][id], "aggregation"), outcomes: map[string]int{}, observationIDs: []string{}}
			enabled = append(enabled, id)
		}
	}
	selected, matched := map[string]bool{}, map[dslOpportunity]bool{}
	for _, raw := range dslRows(s.snapshot.get(researchAttemptsField)) {
		attempt := object(raw)
		id, task, variant, ok := input.attempt(attempt, s.catalogs["tasks"])
		if !ok {
			continue
		}
		selected[id] = true
		withdrawn := input.withdrawn[scientificString(attempt, researchSubjectID)] || attempt.get("outcome") == researchWithdrawn
		if err := s.recordMeasureAttempt(input, enabled, tallies, matched, dslAttemptEvidence{id, task, variant, withdrawn}); err != nil {
			return dslMeasures{}, err
		}
	}
	if err := input.checkExtras(matched, selected); err != nil {
		return dslMeasures{}, err
	}
	return finishedDSLMeasures(enabled, tallies)
}

func finishedDSLMeasures(enabled []string, tallies map[string]*dslMeasureTally) (dslMeasures, error) {
	out := dslMeasures{rows: map[string]map[string]any{}, order: enabled}
	for _, id := range enabled {
		tally := tallies[id]
		if !dslOptions(tally.aggregation, "count median proportion") {
			return dslMeasures{}, fmt.Errorf("invalid measure aggregation for %s", pythonRepr(id))
		}
		if tally.err != nil {
			return dslMeasures{}, tally.err
		}
		out.rows[id] = tally.result(id)
	}
	return out, nil
}

type dslAttemptEvidence struct {
	id, task, variant string
	withdrawn         bool
}

func (s *dslStudy) recordMeasureAttempt(input dslMeasureInput, enabled []string, tallies map[string]*dslMeasureTally, matched map[dslOpportunity]bool, attempt dslAttemptEvidence) error {
	id, task, variant := attempt.id, attempt.task, attempt.variant
	for _, measureID := range enabled {
		measure := s.catalogs["measures"][measureID]
		if !dslValueSet(measure, researchTaskIDs)[task] {
			continue
		}
		stages, err := dslMeasureStages(measure, task, variant)
		if err != nil {
			return err
		}
		for _, stage := range stages {
			if !input.scope[researchArtifactStageIDs][stage] {
				continue
			}
			key := dslOpportunity{id, measureID, stage}
			observation := input.observed[key]
			if observation != nil {
				matched[key] = true
			}
			tallies[measureID].record(measureID, observation, attempt.withdrawn)
		}
	}
	return nil
}

func (s *dslStudy) measureInput(scope map[string]map[string]bool, experience map[string]bool) (dslMeasureInput, error) {
	snapshot := s.snapshot
	input := dslMeasureInput{scope: scope, experience: experience,
		subjects:  dslByID(dslRows(snapshot.get(researchSubjectsField)), researchSubjectID),
		withdrawn: map[string]bool{}, observed: map[dslOpportunity]*mapping{},
	}
	for _, field := range []string{researchAttemptsField, researchObservationsField, researchWithdrawalsField} {
		if _, ok := snapshot.get(field).([]any); snapshot.has(field) && !ok {
			return dslMeasureInput{}, errors.New("snapshot execution records must be lists")
		}
	}
	for _, raw := range dslRows(snapshot.get(researchWithdrawalsField)) {
		if id, ok := object(raw).get(researchSubjectID).(string); ok {
			input.withdrawn[id] = true
		}
	}
	for _, raw := range dslRows(snapshot.get(researchObservationsField)) {
		row := object(raw)
		key, valid := dslObservationKey(row)
		if !valid {
			continue
		}
		if input.observed[key] != nil {
			return dslMeasureInput{}, fmt.Errorf("duplicate observation opportunity %s/%s/%s", key.attempt, key.measure, key.stage)
		}
		input.observed[key] = row
	}
	return input, nil
}

func (input dslMeasureInput) attempt(row *mapping, tasks map[string]*mapping) (string, string, string, bool) {
	id, idOK := row.get("attempt_id").(string)
	task, taskOK := row.get("task_id").(string)
	variant, variantOK := row.get("variant_id").(string)
	ok := idOK && taskOK && variantOK && tasks[task] != nil && dslAttemptInScope(row, input.scope)
	if input.experience != nil {
		subject := input.subjects[scientificString(row, researchSubjectID)]
		ok = ok && input.experience[scientificString(subject, "experience_band")]
	}
	return id, task, variant, ok
}

func (input dslMeasureInput) checkExtras(matched map[dslOpportunity]bool, selected map[string]bool) error {
	keys := slices.SortedFunc(maps.Keys(input.observed), func(a, b dslOpportunity) int {
		return cmp.Or(cmp.Compare(a.attempt, b.attempt), cmp.Compare(a.measure, b.measure), cmp.Compare(a.stage, b.stage))
	})
	extras := make([]any, 0, 5)
	for _, key := range keys {
		if !matched[key] && selected[key.attempt] && input.scope[researchMeasureIDs][key.measure] && input.scope[researchArtifactStageIDs][key.stage] {
			extras = append(extras, yamlTuple{key.attempt, key.measure, key.stage})
			if len(extras) == 5 {
				break
			}
		}
	}
	if len(extras) > 0 {
		return fmt.Errorf("observations without protocol-declared opportunities: %s", pythonRepr(extras))
	}
	return nil
}

func (t *dslMeasureTally) record(measure string, row *mapping, withdrawn bool) {
	t.opportunities++
	if withdrawn {
		t.withdrawn++
		return
	}
	if row == nil {
		t.outcomes[researchMissing]++
		return
	}
	id, valid := row.get("observation_id").(string)
	if !valid {
		t.noteError(fmt.Errorf("%s: observations require ids", measure))
		return
	}
	t.observationIDs = append(t.observationIDs, id)
	t.outcomes[scientificString(row, "outcome")]++
	if raw := row.get("value"); raw != nil {
		number, valid := dslNumber(raw)
		switch {
		case !valid:
			t.noteError(fmt.Errorf("%s: observation values must be numeric or null", measure))
		case t.aggregation == "proportion" && number != 0 && number != 1:
			t.noteError(fmt.Errorf("%s: proportion observations must be 0 or 1", measure))
		default:
			t.values = append(t.values, number)
		}
	}
}

func (t *dslMeasureTally) noteError(err error) {
	if t.err == nil {
		t.err = err
	}
}

func (t *dslMeasureTally) result(id string) map[string]any {
	denominator := t.opportunities - t.withdrawn
	status := researchEvaluated
	var numerator, value any
	switch {
	case denominator == 0:
		status = researchNotEvaluated
	case len(t.values) != denominator:
		status = "incomplete"
	case t.aggregation == "median":
		slices.Sort(t.values)
		middle := len(t.values) / 2
		value = t.values[middle]
		if len(t.values)%2 == 0 {
			value = (t.values[middle-1] + t.values[middle]) / 2
		}
	default:
		var sum float64
		for _, sample := range t.values {
			sum += sample
		}
		numerator, value = sum, sum
		if t.aggregation == "proportion" {
			value = sum / float64(denominator)
		}
	}
	return map[string]any{
		researchMeasureID: id, researchStatusField: status, "statistic": t.aggregation, "numerator": numerator, "denominator": denominator,
		"opportunity_count": t.opportunities, "withdrawn_count": t.withdrawn, "observed_count": len(t.values),
		"missing_count": t.outcomes[researchMissing], "abandoned_count": t.outcomes["abandoned"], "tool_failed_count": t.outcomes["tool_failed"],
		"value": value, researchObservationIDsField: t.observationIDs,
	}
}

func dslRecordOrder(rows []any, field string) []string {
	var order []string
	seen := map[string]bool{}
	for _, raw := range rows {
		if id, valid := object(raw).get(field).(string); valid && !seen[id] {
			seen[id] = true
			order = append(order, id)
		}
	}
	return order
}

func dslMatches(actual, expected any) bool {
	raw, err := json.Marshal(expected)
	if err != nil {
		return false
	}
	decoded, err := decodeJSON(raw, 0, false)
	return err == nil && dslSame(actual, decoded)
}

func dslSame(a, b any) bool {
	if left, number := dslNumber(a); number {
		right, valid := dslNumber(b)
		return valid && left == right
	}
	switch left := a.(type) {
	case []any:
		right, valid := b.([]any)
		return valid && slices.EqualFunc(left, right, dslSame)
	case *mapping:
		right := object(b)
		if left.size() != right.size() || right == nil {
			return false
		}
		for _, key := range left.keys {
			if !right.has(key) || !dslSame(left.get(key), right.get(key)) {
				return false
			}
		}
		return true
	default:
		return relatedWorkEqual(a, b)
	}
}
