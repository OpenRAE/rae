package governance

import (
	"encoding/json"
	"maps"
	"math/big"
	"slices"
	"strconv"
	"strings"
)

const dslMeasureJoinRule = "measure-join"

func (site dslFindingSite) validatePlans(rows map[string][]any) {
	const rule = researchProtocolShapeRule
	site.validateMeasures(rows["measures"])
	site.validateThresholds(rows["thresholds"])
	site.validateSampling(rows[researchPersonasField])
	site.validateWorkloadPlan()
	protocol := site.study.protocol
	site.shape(protocol.get("ethics_and_privacy"), dslEthicsKeys, rule, "ethics_and_privacy")
	if !truth(protocol.get("validity_threats")) || !truth(protocol.get("analysis_plan")) {
		site.add("preregistration", "validity threats and the analysis plan must be preregistered")
	}
	if _, valid := protocol.get("amendment_log").([]any); !valid {
		site.add(rule, "amendment_log must be a list")
	}
}

func (site dslFindingSite) validateMeasures(rows []any) {
	ids := site.study.catalogIDs
	for i, raw := range rows {
		label := dslIndex("measures", i)
		if !site.shape(raw, dslMeasureKeys, researchProtocolShapeRule, label) {
			continue
		}
		measure := object(raw)
		id := pythonStr(measure.get(researchMeasureID))
		dimensions, validDimensions := dslNonemptyStrings(measure.get(researchDimensionIDs))
		tasks, validTasks := dslNonemptyStrings(measure.get(researchTaskIDs))
		if !validDimensions || len(sdlCatalogDifference(sdlCatalogSet(dimensions), ids[researchDimensionIDs])) > 0 {
			site.add(dslMeasureJoinRule, id+": invalid dimension ids")
		}
		if !validTasks || len(sdlCatalogDifference(sdlCatalogSet(tasks), ids[researchTaskIDs])) > 0 {
			site.add(dslMeasureJoinRule, id+": invalid task ids")
		} else if site.measureDimensionMismatch(tasks, dimensions) {
			site.add(dslMeasureJoinRule, id+": task applicability must share a measured dimension")
		}
		site.validateMeasureStages(measure, tasks, label, id)
	}
}

func (site dslFindingSite) measureDimensionMismatch(tasks, dimensions []string) bool {
	for _, id := range tasks {
		item := site.study.catalogs["tasks"][id]
		taskDimensions, valid := dslNonemptyStrings(item.get(researchDimensionIDs))
		if valid && !slices.ContainsFunc(taskDimensions, func(dimension string) bool { return slices.Contains(dimensions, dimension) }) {
			return true
		}
	}
	return false
}

func (site dslFindingSite) validateMeasureStages(measure *mapping, tasks []string, label, id string) {
	const rule = "measure-stage-applicability"
	label += ".stage_applicability"
	rows := site.list(measure.get("stage_applicability"), dslCatalogLimit, rule, label)
	declared := map[relatedWorkPair]bool{}
	duplicate := false
	for i, raw := range rows {
		if !site.shape(raw, dslStageApplicabilityKeys, rule, dslIndex(label, i)) {
			continue
		}
		row := object(raw)
		taskID := scientificString(row, "task_id")
		task := site.study.catalogs["tasks"][taskID]
		variants, ok := dslNonemptyStrings(row.get(researchVariantIDs))
		stages, stagesOK := dslNonemptyStrings(row.get(researchArtifactStageIDs))
		if task == nil || !slices.Contains(tasks, taskID) || !ok || !stagesOK ||
			len(sdlCatalogDifference(sdlCatalogSet(variants), dslValueSet(task, researchVariantIDs))) > 0 ||
			len(sdlCatalogDifference(sdlCatalogSet(stages), dslValueSet(task, researchArtifactStageIDs))) > 0 {
			site.add(rule, id+": invalid task, variant, or stage applicability")
			continue
		}
		for _, variant := range variants {
			key := relatedWorkPair{taskID, variant}
			duplicate = duplicate || declared[key]
			declared[key] = true
		}
	}
	expected := map[relatedWorkPair]bool{}
	for _, task := range tasks {
		for variant := range dslValueSet(site.study.catalogs["tasks"][task], researchVariantIDs) {
			expected[relatedWorkPair{task, variant}] = true
		}
	}
	if duplicate || !maps.Equal(declared, expected) {
		site.add("measure-stage-coverage", id+": every task/variant requires one stage declaration")
	}
}

func (site dslFindingSite) validateThresholds(rows []any) {
	const rule = "threshold-shape"
	thresholds := site.ids(rows, researchDimensionID, "threshold-id", "threshold")
	for i, raw := range rows {
		label := dslIndex("thresholds", i)
		if !site.shape(raw, dslThresholdKeys, researchProtocolShapeRule, label) {
			continue
		}
		row := object(raw)
		id := pythonStr(row.get(researchDimensionID))
		conditions := site.list(row.get("conditions"), 16, rule, label+".conditions")
		if row.get("logic") != "all" || len(conditions) == 0 {
			site.add(rule, id+": threshold requires non-empty all conditions")
		}
		site.validateThresholdConditions(conditions, label, id)
	}
	if !maps.Equal(thresholds, site.study.catalogIDs[researchDimensionIDs]) {
		site.add("threshold-coverage", "every dimension requires exactly one preregistered threshold")
	}
}

func (site dslFindingSite) validateThresholdConditions(conditions []any, label, id string) {
	const rule = "threshold-shape"
	for j, rawCondition := range conditions {
		if !site.shape(rawCondition, dslThresholdConditionKeys, rule, dslIndex(label+".conditions", j)) {
			continue
		}
		condition := object(rawCondition)
		_, numeric := dslNumber(condition.get("target"))
		if !numeric || !site.study.catalogIDs[researchMeasureIDs][scientificString(condition, researchMeasureID)] || !dslOptions(condition.get(researchOperatorField), ">= <= ==") {
			site.add("threshold-join", id+": invalid measure, operator, or target")
		}
	}
}

func (site dslFindingSite) validateSampling(personas []any) {
	raw := site.study.protocol.get("sampling_plan")
	if !site.shape(raw, dslSamplingKeys, researchProtocolShapeRule, "sampling_plan") {
		return
	}
	sampling := object(raw)
	minimum, minimumOK := pythonInteger(sampling.get("minimum_per_persona"), true)
	target, targetOK := pythonInteger(sampling.get("target_total"), true)
	if !minimumOK || minimum.Sign() < 1 || !targetOK {
		site.add("sampling-plan", "invalid sample sizes")
		return
	}
	required := new(big.Int)
	for _, raw := range personas {
		if count, valid := pythonInteger(object(raw).get("minimum_completed_subjects"), true); valid {
			required.Add(required, count)
		}
	}
	if target.Cmp(required) < 0 {
		site.add("sampling-plan", "target_total cannot cover the required per-persona minimum")
	}
}

func (site dslFindingSite) validateWorkloadPlan() {
	const label = "execution_plan"
	const requirements = label + ".subject_task_requirements"
	const rule = "subject-workload-plan"
	raw := site.study.protocol.get(label)
	if !site.shape(raw, dslExecutionPlanKeys, researchProtocolShapeRule, label) {
		return
	}
	rows := site.list(object(raw).get("subject_task_requirements"), 16, rule, requirements)
	ids := site.ids(rows, "requirement_id", rule, "subject task requirement")
	kinds, duplicate := map[string]bool{}, false
	for i, raw := range rows {
		if !site.shape(raw, dslSubjectTaskRequirementKeys, rule, dslIndex(requirements, i)) {
			continue
		}
		for kind := range site.workloadRequirement(object(raw)) {
			duplicate = duplicate || kinds[kind]
			kinds[kind] = true
		}
	}
	if len(ids) == 0 || duplicate || !maps.Equal(kinds, sdlCatalogSet(strings.Fields(dslRequiredTaskKinds))) {
		site.add(rule, "subject task requirements must partition every required task kind")
	}
}

func (site dslFindingSite) workloadRequirement(row *mapping) map[string]bool {
	const rule = "subject-workload-plan"
	id := pythonStr(row.get("requirement_id"))
	kinds, validKinds := dslNonemptyStrings(row.get("task_kinds"))
	count, validCount := pythonInteger(row.get("minimum_assigned_attempts"), false)
	validated := sdlCatalogSet(kinds)
	if !validKinds || !validCount || count.Sign() < 1 || len(sdlCatalogDifference(validated, sdlCatalogSet(strings.Fields(dslRequiredTaskKinds)))) > 0 {
		site.add(rule, id+": invalid task kinds or minimum")
		return nil
	}
	for _, persona := range slices.Sorted(maps.Keys(site.study.catalogIDs[researchPersonaIDs])) {
		valid := false
		for _, task := range site.study.catalogs["tasks"] {
			if validated[scientificString(task, researchKindField)] && dslValueSet(task, researchPersonaIDs)[persona] {
				valid = true
				break
			}
		}
		if !valid {
			site.add(rule, id+": no eligible task for "+persona)
		}
	}
	return validated
}

func dslValueSet(row *mapping, key string) map[string]bool {
	items, _ := stringList(row.get(key), true)
	return sdlCatalogSet(items)
}

func dslNumber(value any) (float64, bool) {
	switch value := value.(type) {
	case float64:
		return value, true
	case json.Number:
		number, err := strconv.ParseFloat(value.String(), 64)
		return number, err == nil
	default:
		return 0, false
	}
}
