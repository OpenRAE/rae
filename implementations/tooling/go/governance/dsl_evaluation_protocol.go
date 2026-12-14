package governance

import (
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/text/cases"
)

type dslProtocolCatalog struct {
	field, identity, label, keys string
}

func dslProtocolCatalogs() []dslProtocolCatalog {
	return []dslProtocolCatalog{
		{"dimensions", researchDimensionID, researchDimensionKind, dslDimensionKeys},
		{researchPersonasField, researchPersonaID, "persona", dslPersonaKeys},
		{"tooling_conditions", "condition_id", "tooling condition", dslConditionKeys},
		{"artifact_stages", "stage_id", "artifact stage", dslStageKeys},
		{researchSourcesField, "source_id", "source", dslSourceKeys},
		{"tasks", "task_id", "task", dslTaskKeys},
		{"variants", "variant_id", "variant", dslVariantKeys},
		{"measures", researchMeasureID, "measure", dslMeasureKeys},
	}
}

func (s *dslStudy) validateProtocol() {
	site := dslFindingSite{s, s.protocolPath}
	if !site.shape(s.protocol, dslProtocolKeys, researchProtocolShapeRule, researchProtocolField) {
		return
	}
	records := map[string][]any{}
	for _, catalog := range dslProtocolCatalogs() {
		records[catalog.field] = site.list(s.protocol.get(catalog.field), dslCatalogLimit, researchProtocolShapeRule, catalog.field)
	}
	records["thresholds"] = site.list(s.protocol.get("thresholds"), dslCatalogLimit, researchProtocolShapeRule, "thresholds")
	for _, catalog := range dslProtocolCatalogs() {
		rows := records[catalog.field]
		s.catalogIDs[catalog.identity+"s"] = site.ids(rows, catalog.identity, "protocol-id", catalog.label)
		s.catalogs[catalog.field] = dslByID(rows, catalog.identity)
	}
	site.protocolCoverage()
	for _, catalog := range dslProtocolCatalogs()[:5] {
		site.protocolRows(records[catalog.field], catalog)
	}
	variantsByTask := site.validateVariants(records["variants"])
	site.validateTasks(records["tasks"], variantsByTask)
	site.validatePlans(records)
}

func (site dslFindingSite) protocolCoverage() {
	required := []struct{ key, rule, label, ids string }{
		{researchDimensionIDs, "dimension-coverage", "dimensions", dslRequiredDimensionIDs},
		{researchPersonaIDs, "persona-coverage", researchPersonasField, dslRequiredPersonaIDs},
	}
	for _, entry := range required {
		missing := sdlCatalogDifference(sdlCatalogSet(strings.Fields(entry.ids)), site.study.catalogIDs[entry.key])
		if len(missing) > 0 {
			site.add(entry.rule, "missing required "+entry.label+": "+pythonRepr(missing))
		}
	}
	order := []string{researchUntested, researchPartial, researchDemonstrated, researchRefuted}
	if actual, ok := stringList(site.study.protocol.get("evidence_status_values"), true); !ok || !slices.Equal(order, actual) {
		site.add("status-vocabulary", "evidence statuses must preserve ADR-021 order and vocabulary")
	}
}

func (site dslFindingSite) protocolRows(rows []any, catalog dslProtocolCatalog) {
	for index, raw := range rows {
		if !site.shape(raw, catalog.keys, researchProtocolShapeRule, dslIndex(catalog.field, index)) {
			continue
		}
		row := object(raw)
		switch catalog.field {
		case researchPersonasField:
			if value, valid := pythonInteger(row.get("minimum_completed_subjects"), false); !valid || value.Sign() < 0 {
				site.add("sampling-plan", pythonStr(row.get(researchPersonaID))+": minimum_completed_subjects must be non-negative")
			}
		case researchSourcesField:
			site.protocolSource(row)
		}
	}
}

func (site dslFindingSite) protocolSource(row *mapping) {
	prefix := pythonStr(row.get("source_id")) + ": "
	site.sourceLocator(prefix, row.get("locator"))
	if row.get("primary") != true {
		site.add("source-primary", prefix+"source must be primary")
	}
	if row.get(researchKindField) != researchRepositorySource {
		if row.get("revision") != nil || row.get("artifact_path") != nil {
			site.add("source-shape", prefix+"publication must not claim a repository revision/path")
		}
		return
	}
	revision := scientificString(row, "revision")
	locator, typed := row.get("locator").(string)
	switch {
	case !relatedWorkGitRevision.MatchString(revision):
		site.add(researchSourcePinRule, prefix+"invalid Git revision")
	case typed && !strings.Contains(locator, revision):
		site.add(researchSourcePinRule, prefix+"locator does not bind the declared Git revision")
	}
	artifact, typed := row.get("artifact_path").(string)
	switch {
	case !typed:
		site.add(researchSourcePathRule, prefix+"missing artifact path")
	case !site.study.artifact(artifact, false):
		site.add(researchSourcePathRule, prefix+"unsafe or missing path")
	}
}

func (site dslFindingSite) sourceLocator(prefix string, raw any) {
	site.path = ""
	text, typed := raw.(string)
	if !typed {
		site.add("source-locator", prefix+"locator must be text")
		return
	}
	parsed, err := url.Parse(text)
	if err != nil || parsed.Scheme != researchHTTPS || parsed.Host == "" {
		site.add("source-locator", prefix+"locator must be absolute HTTPS")
	}
	if parsed == nil {
		return
	}
	if parsed.User != nil {
		site.add("source-secret", prefix+"locator contains URI userinfo")
	}
	var matches []string
	for key := range parsed.Query() {
		folded := cases.Fold().String(key)
		if dslOptions(folded, "access_token api_key apikey auth authorization client_secret key password secret sig signature token") {
			matches = append(matches, folded)
		}
	}
	if len(matches) > 0 {
		slices.Sort(matches)
		site.add("source-secret", prefix+"locator contains secret-bearing query keys "+pythonRepr(slices.Compact(matches)))
	}
}

func (site dslFindingSite) validateVariants(rows []any) map[string]map[string]bool {
	byTask := map[string]map[string]bool{}
	for _, task := range slices.Sorted(maps.Keys(site.study.catalogIDs[researchTaskIDs])) {
		byTask[task] = map[string]bool{}
	}
	for i, raw := range rows {
		if !site.shape(raw, dslVariantKeys, researchProtocolShapeRule, dslIndex("variants", i)) {
			continue
		}
		row := object(raw)
		task := scientificString(row, "task_id")
		id, valid := row.get("variant_id").(string)
		if byTask[task] == nil {
			site.add("variant-join", pythonStr(row.get("variant_id"))+": unknown task")
		} else if valid {
			byTask[task][id] = true
		}
	}
	return byTask
}

func (site dslFindingSite) validateTasks(rows []any, variants map[string]map[string]bool) {
	kinds := map[string]bool{}
	for i, raw := range rows {
		if !site.shape(raw, dslTaskKeys, researchProtocolShapeRule, dslIndex("tasks", i)) {
			continue
		}
		row := object(raw)
		id, valid := row.get("task_id").(string)
		if !valid {
			site.add("protocol-id", "task id must be text")
			continue
		}
		if kind, ok := row.get(researchKindField).(string); ok {
			kinds[kind] = true
		} else {
			site.add("task-kind-coverage", id+": task kind must be text")
		}
		site.taskJoins(row, id, variants[id])
	}
	if missing := sdlCatalogDifference(sdlCatalogSet(strings.Fields(dslRequiredTaskKinds)), kinds); len(missing) > 0 {
		site.add("task-kind-coverage", "missing required task kinds: "+pythonRepr(missing))
	}
}

func (site dslFindingSite) taskJoins(row *mapping, id string, variants map[string]bool) {
	fields := [][2]string{
		{researchPersonaIDs, researchPersonaIDs}, {researchDimensionIDs, researchDimensionIDs}, {researchSourceRefs, "source_ids"},
		{researchArtifactStageIDs, "stage_ids"}, {researchToolingConditionIDs, "condition_ids"}, {researchVariantIDs, researchVariantIDs},
	}
	for _, join := range fields {
		ids, ok := dslNonemptyStrings(row.get(join[0]))
		if !ok || len(sdlCatalogDifference(sdlCatalogSet(ids), site.study.catalogIDs[join[1]])) > 0 {
			site.add("task-join", fmt.Sprintf("%s: invalid or empty %s", id, join[0]))
		}
	}
	if ids, okay := stringList(row.get(researchVariantIDs), true); okay && len(sdlCatalogSymmetric(sdlCatalogSet(ids), variants)) > 0 {
		site.add("task-variant-coverage", id+": task and variant catalogs disagree")
	}
}
