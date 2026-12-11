package governance

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

const (
	dslClaimStrataRule = "claim-strata"
	dslClaimScopeRule  = "claim-scope"
)

func dslScopeFields() [][2]string {
	return [][2]string{
		{researchPersonaIDs, researchPersonaIDs}, {researchTaskIDs, researchTaskIDs}, {researchToolingConditionIDs, "condition_ids"},
		{researchVariantIDs, researchVariantIDs}, {researchArtifactStageIDs, "stage_ids"}, {researchDimensionIDs, researchDimensionIDs}, {researchMeasureIDs, researchMeasureIDs},
	}
}

func (s *dslStudy) validateScope() {
	site := dslFindingSite{s, s.analysisPath}
	s.scope = map[string]map[string]bool{}
	claim := object(s.analysis.get("claim"))
	rawScope := claim.get("scope")
	validShape := site.shape(rawScope, dslClaimScopeKeys, dslClaimScopeRule, "claim scope")
	for _, field := range dslScopeFields() {
		known := s.catalogIDs[field[1]]
		if !validShape {
			s.scope[field[0]] = known
			continue
		}
		value := object(rawScope).get(field[0])
		ids, _ := stringList(value, true)
		if !dslIDSubset(value, known) {
			site.add(dslClaimScopeRule, "claim scope "+field[0]+" must be a non-empty unique subset of the protocol catalog")
		}
		s.scope[field[0]] = dslIntersect(sdlCatalogSet(ids), known)
	}
	if validShape {
		site.scopeJoins()
	}
	binding := s.entry.get("claim_binding")
	if !site.shape(binding, dslClaimBindingKeys, "claim-binding", "claim binding") {
		return
	}
	site.validateBinding(claim, object(binding))
}

func (site dslFindingSite) scopeJoins() {
	s := site.study
	scope := s.scope
	for _, id := range slices.Sorted(maps.Keys(scope[researchTaskIDs])) {
		task := s.catalogs["tasks"][id]
		for _, field := range []string{researchPersonaIDs, researchToolingConditionIDs, researchVariantIDs, researchArtifactStageIDs} {
			if !dslIntersects(dslValueSet(task, field), scope[field]) {
				site.add(dslClaimScopeRule, id+": claim scope must retain an eligible persona, condition, variant, and stage")
				break
			}
		}
		if !s.scopeHasTaskMeasure(id) {
			site.add(dslClaimScopeRule, id+": claim scope has no applicable measure")
		}
	}
	thresholds := s.thresholds()
	for _, id := range slices.Sorted(maps.Keys(scope[researchDimensionIDs])) {
		required := dslThresholdMeasures(thresholds[id])
		if len(required) == 0 || len(sdlCatalogDifference(required, scope[researchMeasureIDs])) > 0 {
			site.add(dslClaimScopeRule, id+": claim scope must include every threshold measure")
		}
	}
}

func (s *dslStudy) scopeHasTaskMeasure(id string) bool {
	for measure := range s.scope[researchMeasureIDs] {
		if dslValueSet(s.catalogs["measures"][measure], researchTaskIDs)[id] {
			return true
		}
	}
	return false
}

func (site dslFindingSite) validateBinding(claim, binding *mapping) {
	const rule = "claim-binding"
	id := binding.get("claim_id")
	if !researchHasID(id) || !relatedWorkEqual(id, claim.get("claim_id")) {
		site.add(rule, "manifest claim binding must name the analysis claim_id exactly")
	}
	raw := binding.get("scope")
	if site.shape(raw, dslClaimScopeKeys, rule, "claim binding scope") {
		scope := object(raw)
		for field := range strings.FieldsSeq(dslClaimScopeKeys) {
			ids, ok := dslNonemptyStrings(scope.get(field))
			set := sdlCatalogSet(ids)
			if !ok || len(ids) != len(set) || !maps.Equal(set, site.study.scope[field]) {
				site.add(rule, "analysis claim scope "+field+" must exactly match its manifest binding")
			}
		}
	}
	site.expandStrata(binding.get("strata"))
}

func (site dslFindingSite) expandStrata(raw any) {
	const rule = dslClaimStrataRule
	rows := site.list(raw, 16, rule, "claim binding strata")
	groupIDs := site.ids(rows, "group_id", rule, "claim stratum group")
	seen := map[string]bool{}
	duplicate, gating, overflow := false, false, false
	for i, raw := range rows {
		if !site.shape(raw, dslStratumGroupKeys, rule, dslIndex("claim binding strata", i)) {
			continue
		}
		for _, stratum := range site.expandStratumGroup(object(raw)) {
			duplicate = duplicate || seen[stratum.id]
			gating = gating || stratum.role == "gating"
			seen[stratum.id] = true
			if len(site.study.strata) == dslCatalogLimit {
				overflow = true
				continue
			}
			site.study.strata = append(site.study.strata, stratum)
		}
	}
	if len(groupIDs) != len(rows) || duplicate || len(site.study.strata) == 0 {
		site.add(rule, "claim binding requires unique groups and expanded stratum ids")
	}
	if !gating {
		site.add(rule, "claim binding requires a gating stratum")
	}
	if overflow {
		site.add(rule, fmt.Sprintf("claim binding expands beyond %d strata", dslCatalogLimit))
	}
}

func (site dslFindingSite) expandStratumGroup(group *mapping) []dslStratum {
	const rule = dslClaimStrataRule
	scope := site.study.scope
	id, role := scientificString(group, "group_id"), scientificString(group, "role")
	axes, validAxes := stringList(group.get("partition_by"), true)
	possibleAxes := sdlCatalogSet(strings.Fields(dslStratumPartitionAxes))
	experience := dslValueSet(object(site.study.protocol.get("sampling_plan")), "experience_bands")
	values := make([][]string, 0, 3)
	fields := [][2]string{{researchPersonaID, researchPersonaIDs}, {"experience_band", "experience_band_ids"}, {"tooling_condition_id", researchToolingConditionIDs}}
	allowed := []map[string]bool{scope[researchPersonaIDs], experience, scope[researchToolingConditionIDs]}
	valid := researchHasID(id) && dslOptions(role, dslStratumRoles) && validAxes && len(axes) == len(sdlCatalogSet(axes)) &&
		len(sdlCatalogDifference(sdlCatalogSet(axes), possibleAxes)) == 0
	for i, field := range fields {
		raw := group.get(field[1])
		items, _ := stringList(raw, true)
		values = append(values, items)
		valid = valid && dslIDSubset(raw, allowed[i])
	}
	if !valid {
		site.add(rule, "claim stratum group "+pythonRepr(group.get("group_id"))+" has invalid role, partition axes, or catalog filters")
		return nil
	}
	return site.expandStratumAxes(id, role, axes, values)
}

func (site dslFindingSite) expandStratumAxes(id, role string, axes []string, values [][]string) []dslStratum {
	const rule = dslClaimStrataRule
	personas := dslPartition(values[0], slices.Contains(axes, researchPersonaID))
	bands := dslPartition(values[1], slices.Contains(axes, "experience_band"))
	conditions := dslPartition(values[2], slices.Contains(axes, "tooling_condition_id"))
	var expanded []dslStratum
	for _, persona := range personas {
		for _, band := range bands {
			for _, condition := range conditions {
				qualified := id + persona.suffix + band.suffix + condition.suffix
				slice := site.study.stratumScope(persona.values, condition.values)
				if !researchHasID(qualified) || len(slice[researchTaskIDs]) == 0 || len(slice[researchMeasureIDs]) == 0 || len(slice[researchDimensionIDs]) == 0 {
					site.add(rule, "claim stratum "+pythonRepr(qualified)+" has no complete task/measure/dimension slice")
					continue
				}
				expanded = append(expanded, dslStratum{id: qualified, role: role, scope: slice, experience: band.values})
				if len(expanded) > dslCatalogLimit {
					return expanded
				}
			}
		}
	}
	return expanded
}

type dslPartitionSelection struct {
	suffix string
	values map[string]bool
}

func dslPartition(values []string, split bool) []dslPartitionSelection {
	if !split {
		return []dslPartitionSelection{{values: sdlCatalogSet(values)}}
	}
	items := make([]dslPartitionSelection, 0, len(values))
	for _, item := range values {
		items = append(items, dslPartitionSelection{suffix: "-" + item, values: map[string]bool{item: true}})
	}
	return items
}

func (s *dslStudy) stratumScope(personas, conditions map[string]bool) map[string]map[string]bool {
	tasks, variants, measures, dimensions := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for id := range s.scope[researchTaskIDs] {
		task := s.catalogs["tasks"][id]
		if dslIntersects(dslValueSet(task, researchPersonaIDs), personas) && dslIntersects(dslValueSet(task, researchToolingConditionIDs), conditions) {
			tasks[id] = true
		}
	}
	for id := range s.scope[researchVariantIDs] {
		if tasks[scientificString(s.catalogs["variants"][id], "task_id")] {
			variants[id] = true
		}
	}
	for id := range s.scope[researchMeasureIDs] {
		if dslIntersects(dslValueSet(s.catalogs["measures"][id], researchTaskIDs), tasks) {
			measures[id] = true
		}
	}
	thresholds := s.thresholds()
	for id := range s.scope[researchDimensionIDs] {
		required := dslThresholdMeasures(thresholds[id])
		if len(required) > 0 && len(sdlCatalogDifference(required, measures)) == 0 {
			dimensions[id] = true
		}
	}
	return map[string]map[string]bool{
		researchPersonaIDs: personas, researchTaskIDs: tasks, researchToolingConditionIDs: conditions,
		researchVariantIDs: variants, researchArtifactStageIDs: s.scope[researchArtifactStageIDs], researchDimensionIDs: dimensions, researchMeasureIDs: measures,
	}
}

func (s *dslStudy) thresholds() map[string]*mapping {
	return dslByID(dslRows(s.protocol.get("thresholds")), researchDimensionID)
}

func dslThresholdMeasures(row *mapping) map[string]bool {
	result := map[string]bool{}
	for _, raw := range dslRows(row.get("conditions")) {
		if id, typed := object(raw).get(researchMeasureID).(string); typed {
			result[id] = true
		}
	}
	return result
}

func dslIntersects(left, right map[string]bool) bool {
	for item := range left {
		if right[item] {
			return true
		}
	}
	return false
}

func dslIntersect(left, right map[string]bool) map[string]bool {
	items := map[string]bool{}
	for item := range left {
		if right[item] {
			items[item] = true
		}
	}
	return items
}
