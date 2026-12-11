package governance

import (
	"fmt"
	"maps"
	"math/big"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/text/cases"
)

const specificationConceptLabel = "concept "

func (b *specificationBundle) validateProtocol() {
	site := specificationSite{b, specificationCoverageProtocol}
	if !site.shape(b.protocol, specificationProtocolKeys, researchProtocolShapeRule, researchProtocolField) {
		return
	}
	site.protocolHeader()
	strata := site.catalog("coverage_strata", "stratum_id", specificationStratumKeys, "strata", nil)
	expected := strings.Fields(specificationExpectedStrata)
	actual := slices.Sorted(maps.Keys(b.ids["coverage_strata"]))
	if !slices.Equal(expected, actual) {
		site.add("strata", "coverage strata must be exactly "+pythonRepr(expected)+researchActualValueSeparator+pythonRepr(actual))
	}
	site.catalog("artifact_stages", "stage_id", specificationStageKeys, "stage-catalog", nil)
	sources := site.catalog(researchSourcesField, "source_id", specificationSourceKeys, researchSourcesField, site.protocolSource)
	site.stratumFloors(strata, sources)
	requests := site.catalog("requests", "request_id", specificationRequestKeys, "requests", site.protocolRequest)
	site.catalog("carriers", "carrier_id", specificationCarrierKeys, "carriers", nil)
	site.catalog("concepts", "concept_id", specificationConceptKeys, "concepts", site.protocolConcept)
	site.requestConcepts(requests)
	rules := b.protocol.get("execution_rules")
	if site.shape(rules, specificationExecutionRuleKeys, "execution-rules", "execution_rules") && object(rules).get("normal_execution_network_access") != false {
		site.add("execution-rules", "normal execution must be offline")
	}
}

func (site specificationSite) protocolHeader() {
	protocol := site.bundle.protocol
	for _, field := range []string{"protocol_id", "revision", "registered_at", "title", "claim", "research_question", "objective_pass_criteria", "objective_fail_criteria"} {
		if !researchBoundedText(protocol.get(field), 6000) {
			site.add(researchProtocolShapeRule, field+" is invalid")
		}
	}
	if !researchFields(object(protocol.get("classification_rules")), specificationExpectedClassifications) {
		site.add("classifications", "classification rules must be exactly "+pythonRepr(strings.Fields(specificationExpectedClassifications)))
	}
}

func (site specificationSite) catalog(field, idField, keys, rule string, check func(*mapping)) []any {
	b := site.bundle
	rows := site.list(b.protocol.get(field), rule, field)
	for i, raw := range rows {
		if site.shape(raw, keys, rule, dslIndex(field, i)) && check != nil {
			check(object(raw))
		}
	}
	b.ids[field] = site.recordIDs(rows, idField, rule, field)
	b.catalogs[field] = dslByID(rows, idField)
	return rows
}

func (site specificationSite) recordIDs(rows []any, field, rule, label string) map[string]bool {
	ids := map[string]bool{}
	for i, raw := range rows {
		row := object(raw)
		if row == nil {
			continue
		}
		id := scientificString(row, field)
		switch {
		case !researchHasID(id):
			site.add(rule, fmt.Sprintf("%s.%s is invalid", dslIndex(label, i), field))
		case ids[id]:
			site.add(rule, "duplicate "+label+" id "+pythonRepr(id))
		default:
			ids[id] = true
		}
	}
	return ids
}

func (site specificationSite) protocolSource(row *mapping) {
	b := site.bundle
	if !b.ids["coverage_strata"][scientificString(row, "stratum_id")] {
		site.add(researchSourcesField, "source has unknown stratum")
	}
	if !specificationLocator(row.get("locator")) {
		site.add("source-locator", "source "+pythonRepr(row.get("source_id"))+" has an unsafe or secret-bearing locator")
	}
	pin := scientificString(row, "content_sha256")
	validPin := relatedWorkSHA.MatchString(pin)
	if !validPin {
		site.add(researchSourcesField, "source digest is invalid")
	}
	if row.get("artifact_path") == nil {
		return
	}
	path := scientificString(row, "artifact_path")
	resolved, exists := researchRegularPath(b.repo, path)
	if !exists {
		site.add(researchSourcePathRule, "source path is unsafe or missing")
	} else if validPin {
		raw, err := researchBytes(b.repo, resolved)
		if err != nil || researchDigest(raw) != pin {
			(specificationSite{b, path}).add("source-digest", "source digest is stale")
		}
	}
}

func specificationLocator(raw any) bool {
	text, typed := raw.(string)
	if !typed {
		return false
	}
	parsed, err := url.Parse(text)
	if err != nil || parsed.Scheme != researchHTTPS || parsed.Host == "" || parsed.User != nil {
		return false
	}
	fold := cases.Fold()
	for name := range parsed.Query() {
		if dslOptions(fold.String(name), specificationSensitiveQueryKeys) {
			return false
		}
	}
	return true
}

func (site specificationSite) stratumFloors(strata, sources []any) {
	counts := map[string]int{}
	for _, raw := range sources {
		if row := object(raw); row != nil {
			counts[scientificString(row, "stratum_id")]++
		}
	}
	for _, raw := range strata {
		row := object(raw)
		if row == nil {
			continue
		}
		minimum, valid := pythonInteger(row.get("minimum_sources"), true)
		if id := scientificString(row, "stratum_id"); !valid || minimum.Sign() < 1 || minimum.Cmp(big.NewInt(int64(counts[id]))) > 0 {
			site.add("strata", "stratum "+pythonRepr(row.get("stratum_id"))+" does not meet its source floor")
		}
	}
}

func (site specificationSite) protocolRequest(row *mapping) {
	b := site.bundle
	refs, valid := dslNonemptyStrings(row.get(researchSourceRefs))
	if !valid || len(sdlCatalogDifference(sdlCatalogSet(refs), b.ids[researchSourcesField])) > 0 {
		site.add("requests", "request source refs are invalid")
	}
	stratum := row.get("stratum_id")
	if !b.ids["coverage_strata"][scientificString(row, "stratum_id")] {
		site.add("requests", "request has unknown stratum")
	}
	for _, raw := range dslRows(row.get(researchSourceRefs)) {
		if id, typed := raw.(string); typed {
			if source := b.catalogs[researchSourcesField][id]; source != nil && !dslSame(source.get("stratum_id"), stratum) {
				site.add("requests", "request/source stratum mismatch")
			}
		}
	}
}

func (site specificationSite) protocolConcept(row *mapping) {
	b := site.bundle
	id := pythonRepr(row.get("concept_id"))
	if row.get("atomic") != true {
		site.add("concept-atomicity", specificationConceptLabel+id+" must be explicitly atomic")
	}
	if !b.ids["requests"][scientificString(row, "request_id")] {
		site.add("concepts", "concept has unknown request")
	}
	carrierID := scientificString(row, "expected_carrier_id")
	if !b.ids["carriers"][carrierID] {
		site.add("concepts", "concept has unknown carrier")
	}
	site.protocolClassification(row, b.catalogs["carriers"][carrierID], id)
	if !dslIDSubset(row.get(researchArtifactStageIDs), b.ids["artifact_stages"]) {
		site.add("concepts", "concept stages are invalid")
	}
	if _, valid := row.get("load_bearing").(bool); !valid {
		site.add("concepts", "load_bearing must be boolean")
	}
}

func (site specificationSite) protocolClassification(row, carrier *mapping, id string) {
	const rule = "classification-boundary"
	classification := row.get("expected_classification")
	allowed := map[string]string{
		"sdl": specificationDirectClassification, "contract": "directly-expressible profile-or-manifest-constraint",
		"profile": "profile-or-manifest-constraint deliberately-backend-specific", researchMissing: researchMissing,
	}
	switch {
	case !dslOptions(classification, specificationExpectedClassifications):
		site.add(rule, specificationConceptLabel+id+" has an invalid expected classification")
	case !dslOptions(classification, allowed[scientificString(carrier, researchKindField)]):
		site.add(rule, specificationConceptLabel+id+" classification is incompatible with its carrier")
	case classification == "deliberately-backend-specific" && carrier.get("portable") != false:
		site.add(rule, specificationConceptLabel+id+" marks a portable carrier as backend-specific")
	}
	if row.get("load_bearing") == true && !dslOptions(classification, "directly-expressible profile-or-manifest-constraint") {
		site.add(rule, "load-bearing concept "+id+" must preregister typed coverage")
	}
}

func (site specificationSite) requestConcepts(requests []any) {
	b := site.bundle
	references := map[string]bool{}
	invalid := false
	for _, raw := range requests {
		row := object(raw)
		for _, ref := range dslRows(row.get("concept_ids")) {
			id, typed := ref.(string)
			invalid = invalid || !typed || references[id]
			references[id] = true
			concept := b.catalogs["concepts"][id]
			if concept == nil || !dslSame(concept.get("request_id"), row.get("request_id")) {
				site.add("concepts", "request/concept join is invalid")
			}
		}
	}
	if invalid || !maps.Equal(references, b.ids["concepts"]) {
		site.add("concepts", "request concept coverage is not exact")
	}
}
