package governance

import (
	"fmt"
	"maps"
	"slices"
)

const (
	dslStratumDriftRule   = "stratum-drift"
	dslEvidenceStatusRule = "evidence-status"
	dslAnalysisIDRule     = "analysis-id"
	dslAnalysisShapeRule  = "analysis-shape"
)

type dslDimensions struct {
	rows  map[string]map[string]any
	order []string
}

func (s *dslStudy) validateAnalysis() {
	const rule = dslAnalysisShapeRule
	site := dslFindingSite{s, s.analysisPath}
	if !site.shape(s.analysis, dslAnalysisKeys, rule, researchAnalysisField) {
		return
	}
	site.analysisHeader()
	storedMeasures := site.list(s.analysis.get("measure_results"), dslCatalogLimit, rule, "measure_results")
	measureIDs := site.ids(storedMeasures, researchMeasureID, dslAnalysisIDRule, "measure result")
	if !maps.Equal(measureIDs, s.scope[researchMeasureIDs]) {
		site.add("analysis-measure-coverage", "analysis must contain one result for every claim-scoped measure")
	}
	measures, err := s.recomputeMeasures(s.scope, nil)
	if err != nil {
		site.add("observation-value", err.Error())
	}
	site.compareAnalysisRows(storedMeasures, measures.rows, "measure")
	dimensions, err := s.recomputeDimensions(s.scope[researchDimensionIDs], measures)
	if err != nil {
		site.add("threshold-evaluation", err.Error())
	}
	storedDimensions := site.list(s.analysis.get("dimension_results"), dslCatalogLimit, rule, "dimension_results")
	dimensionIDs := site.ids(storedDimensions, researchDimensionID, dslAnalysisIDRule, "dimension result")
	if !maps.Equal(dimensionIDs, s.scope[researchDimensionIDs]) {
		site.add("analysis-dimension-coverage", "analysis must contain one result for every claim-scoped dimension")
	}
	site.compareAnalysisRows(storedDimensions, dimensions.rows, researchDimensionKind)
	strata := site.validateStoredStrata()
	site.analysisEvidence()
	if s.snapshot.get("execution_status") == researchNotStarted {
		site.unstartedAnalysis(storedDimensions)
	}
	site.validateEvidenceStatus(strata)
}

func (site dslFindingSite) analysisHeader() {
	s := site.study
	joins := []struct {
		field  string
		target any
		label  string
	}{
		{"protocol_revision", s.protocol.get("revision"), "protocol revision"},
		{"snapshot_id", s.snapshot.get("snapshot_id"), "snapshot id"},
		{"execution_status", s.snapshot.get("execution_status"), "execution status"},
	}
	for _, join := range joins {
		if !dslSame(s.analysis.get(join.field), join.target) {
			site.add("analysis-join", join.label+" mismatch")
		}
	}
	if !dslOptions(s.analysis.get(researchEvidenceStatusField), dslEvidenceStatuses) {
		site.add(dslEvidenceStatusRule, "invalid evidence status")
	}
}

func (site dslFindingSite) compareAnalysisRows(rows []any, expected map[string]map[string]any, kind string) {
	keys, explanation := dslMeasureResultKeys, "stored aggregate does not match frozen observations"
	if kind == researchDimensionKind {
		keys, explanation = dslDimensionResultKeys, "stored threshold result does not match recomputed measures"
	}
	for index, raw := range rows {
		if !site.shape(raw, keys, dslAnalysisShapeRule, dslIndex(kind+"_results", index)) {
			continue
		}
		row := object(raw)
		id := pythonStr(row.get(kind + "_id"))
		if kind == researchDimensionKind {
			refs, valid := stringList(row.get(researchObservationIDsField), true)
			if !valid || len(sdlCatalogDifference(sdlCatalogSet(refs), site.study.executionIDs["observation_ids"])) > 0 {
				site.add("analysis-observation-join", id+": unknown supporting observations")
			}
		}
		if wanted := expected[id]; wanted == nil || !dslMatches(row, wanted) {
			site.add("analysis-"+kind+"-drift", id+": "+explanation)
		}
	}
}

func (s *dslStudy) recomputeDimensions(selected map[string]bool, measures dslMeasures) (dslDimensions, error) {
	out := dslDimensions{rows: map[string]map[string]any{}}
	for _, raw := range dslRows(s.protocol.get("thresholds")) {
		row := object(raw)
		if row == nil {
			continue
		}
		id, idOK := row.get(researchDimensionID).(string)
		conditions := dslRows(row.get("conditions"))
		if !idOK || row.get("logic") != "all" || len(conditions) == 0 {
			return dslDimensions{}, fmt.Errorf("invalid threshold for %s", pythonRepr(row.get(researchDimensionID)))
		}
		if !selected[id] {
			continue
		}
		result, err := dslDimension(id, conditions, measures.rows)
		if err != nil {
			return dslDimensions{}, err
		}
		if out.rows[id] == nil {
			out.order = append(out.order, id)
		}
		out.rows[id] = result
	}
	return out, nil
}

type dslThresholdCondition struct {
	measure, operator string
	target, actual    any
	value, limit      float64
	missing           bool
	refs              []string
}

func dslDimension(id string, conditions []any, measures map[string]map[string]any) (map[string]any, error) {
	resolved := make([]dslThresholdCondition, 0, len(conditions))
	missing := false
	for _, raw := range conditions {
		item, err := dslResolveCondition(id, object(raw), measures)
		if err != nil {
			return nil, err
		}
		missing = missing || item.missing
		resolved = append(resolved, item)
	}
	if missing {
		return dslUnevaluatedDimension(id), nil
	}
	records, refs := []map[string]any{}, []string{}
	pass := true
	seen := map[string]bool{}
	for _, item := range resolved {
		passed := item.compare()
		records = append(records, map[string]any{researchMeasureID: item.measure, researchOperatorField: item.operator, "target": item.target, "actual": item.actual, researchPassed: passed})
		pass = pass && passed
		for _, ref := range item.refs {
			if !seen[ref] {
				refs = append(refs, ref)
				seen[ref] = true
			}
		}
	}
	outcome := researchThresholdFailed
	if pass {
		outcome = "pass"
	}
	return map[string]any{researchDimensionID: id, researchStatusField: researchEvaluated, researchThresholdResult: outcome, researchConditionResultsField: records, researchObservationIDsField: refs}, nil
}

func dslResolveCondition(id string, row *mapping, measures map[string]map[string]any) (dslThresholdCondition, error) {
	if row == nil {
		return dslThresholdCondition{}, fmt.Errorf("%s: threshold condition must be an object", id)
	}
	measureID, operator := scientificString(row, researchMeasureID), scientificString(row, researchOperatorField)
	target := row.get("target")
	limit, num := dslNumber(target)
	if !num || !dslOptions(operator, ">= <= ==") {
		return dslThresholdCondition{}, fmt.Errorf("%s: invalid threshold operator or target", id)
	}
	measure := measures[measureID]
	if measure == nil {
		return dslThresholdCondition{}, fmt.Errorf("%s: threshold references unknown measure %s", id, pythonRepr(row.get(researchMeasureID)))
	}
	actual := measure["value"]
	value, _ := dslNumber(actual)
	refs, _ := measure[researchObservationIDsField].([]string)
	return dslThresholdCondition{measure: measureID, operator: operator, target: target, actual: actual, value: value, limit: limit, missing: actual == nil, refs: refs}, nil
}

func (condition dslThresholdCondition) compare() bool {
	switch condition.operator {
	case ">=":
		return condition.value >= condition.limit
	case "<=":
		return condition.value <= condition.limit
	default:
		return condition.value == condition.limit
	}
}

func dslUnevaluatedDimension(id string) map[string]any {
	return map[string]any{researchDimensionID: id, researchStatusField: researchNotEvaluated, researchThresholdResult: researchNotEvaluated, researchConditionResultsField: []any{}, researchObservationIDsField: []string{}}
}

func (site dslFindingSite) validateStoredStrata() []map[string]any {
	s := site.study
	rows := site.list(s.analysis.get("stratum_results"), dslCatalogLimit, dslAnalysisShapeRule, "stratum_results")
	if s.snapshot.get("execution_status") == researchNotStarted {
		if len(rows) > 0 {
			site.add(dslStratumDriftRule, "not-started analysis cannot persist derived stratum results")
		}
		return nil
	}
	expected, err := s.recomputeStrata()
	if err != nil {
		site.add(dslStratumDriftRule, err.Error())
	}
	byID := map[string]map[string]any{}
	for _, row := range expected {
		id, _ := row["stratum_id"].(string)
		byID[id] = row
	}
	ids := site.ids(rows, "stratum_id", dslAnalysisIDRule, "stratum result")
	if !maps.Equal(ids, sdlCatalogMapKeys(byID)) {
		site.add("stratum-coverage", "analysis must persist one independently recomputed result for every bound stratum")
	}
	for index, raw := range rows {
		if !site.shape(raw, dslStratumResultKeys, dslAnalysisShapeRule, dslIndex("stratum_results", index)) {
			continue
		}
		id := pythonStr(object(raw).get("stratum_id"))
		if result := byID[id]; result == nil || !dslMatches(raw, result) {
			site.add(dslStratumDriftRule, id+": stored stratum result does not match frozen observations")
		}
	}
	return expected
}

func (s *dslStudy) recomputeStrata() ([]map[string]any, error) {
	results := make([]map[string]any, 0, len(s.strata))
	for _, stratum := range s.strata {
		measures, err := s.recomputeMeasures(stratum.scope, stratum.experience)
		if err != nil {
			return nil, err
		}
		dimensions, err := s.recomputeDimensions(stratum.scope[researchDimensionIDs], measures)
		if err != nil {
			return nil, err
		}
		results = append(results, map[string]any{
			"stratum_id": stratum.id, "role": stratum.role, "measure_results": dslOrderedResults(measures.order, measures.rows),
			"dimension_results": dslOrderedResults(dimensions.order, dimensions.rows),
		})
	}
	return results, nil
}

func dslOrderedResults(order []string, byID map[string]map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(order))
	for _, id := range order {
		out = append(out, byID[id])
	}
	return out
}

func (site dslFindingSite) analysisEvidence() {
	raw := site.study.analysis.get("claim")
	if !site.shape(raw, dslClaimKeys, dslAnalysisShapeRule, "claim") {
		return
	}
	refs := dslRows(object(raw).get("evidence_artifacts"))
	if len(refs) != 3 {
		site.add("claim-evidence", "claim must name protocol, snapshot, and analysis artifacts")
		return
	}
	for _, value := range refs {
		path, typed := value.(string)
		if !typed {
			site.add("claim-evidence-path", "unsafe or missing claim evidence artifact "+pythonRepr(value))
		} else if _, exists := researchRegularPath(site.study.repo, path); !exists {
			site.add("claim-evidence-path", "unsafe or missing claim evidence artifact "+pythonRepr(value))
		}
	}
}

func (site dslFindingSite) unstartedAnalysis(results []any) {
	if site.study.analysis.get(researchEvidenceStatusField) != researchUntested {
		site.add(dslEvidenceStatusRule, "not-started execution must remain untested")
	}
	for _, raw := range results {
		row := object(raw)
		if row == nil {
			continue
		}
		id := pythonStr(row.get(researchDimensionID))
		expected := dslUnevaluatedDimension(id)
		for _, key := range []string{researchStatusField, researchThresholdResult, researchConditionResultsField, researchObservationIDsField} {
			if !dslMatches(row.get(key), expected[key]) {
				site.add("not-started-analysis", id+": not-started result contains derived evidence")
				break
			}
		}
	}
}

func (site dslFindingSite) validateEvidenceStatus(strata []map[string]any) {
	s := site.study
	allPass, anyFail := dslGatingOutcomes(strata)
	execution := s.snapshot.get("execution_status")
	demonstrated := execution == researchExecutionComplete && allPass &&
		!dslAnyRecord(s.snapshot, "disagreements", researchStatusField, "unresolved") && !dslAnyRecord(s.snapshot, "deviations", "severity", "invalidating")
	refuted := execution == researchExecutionComplete && anyFail
	records := slices.ContainsFunc([]string{researchSubjectsField, researchAttemptsField, researchObservationsField, researchReviewsField, "deviations", researchWithdrawalsField},
		func(field string) bool { return len(dslRows(s.snapshot.get(field))) > 0 })
	switch status := s.analysis.get(researchEvidenceStatusField); {
	case status == researchDemonstrated && !demonstrated:
		site.add(dslEvidenceStatusRule, "demonstrated requires every bound gating stratum to pass without unresolved critical disagreement or invalidating deviation")
	case status == researchRefuted && !refuted:
		site.add(dslEvidenceStatusRule, "refuted requires a complete execution with at least one gating-stratum dimension failure")
	case status == researchPartial && (execution == researchNotStarted || !records || demonstrated || refuted):
		site.add(dslEvidenceStatusRule, "partial requires relevant execution evidence that is not yet a demonstrated or refuted result")
	case status == researchUntested && execution != researchNotStarted:
		site.add(dslEvidenceStatusRule, "untested is reserved for a not-started execution without evidence records")
	}
}

func dslGatingOutcomes(strata []map[string]any) (bool, bool) {
	allPass, anyFail, hasGating := true, false, false
	for _, stratum := range strata {
		if stratum["role"] != "gating" {
			continue
		}
		hasGating = true
		dimensions, _ := stratum["dimension_results"].([]map[string]any)
		allPass = allPass && len(dimensions) > 0
		for _, result := range dimensions {
			allPass = allPass && result[researchStatusField] == researchEvaluated && result[researchThresholdResult] == "pass"
			anyFail = anyFail || result[researchStatusField] == researchEvaluated && result[researchThresholdResult] == researchThresholdFailed
		}
	}
	return allPass && hasGating, anyFail
}

func dslAnyRecord(snapshot *mapping, field, key, expected string) bool {
	return slices.ContainsFunc(dslRows(snapshot.get(field)), func(raw any) bool { return object(raw).get(key) == expected })
}
