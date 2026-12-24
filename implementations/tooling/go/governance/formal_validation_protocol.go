package governance

import (
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const formalCasePathRule = "case-path"

func (r *formalRelease) validateProtocol() {
	protocol, site := r.document(researchProtocolField)
	if !site.shape(protocol, formalProtocolKeys, researchProtocolShapeRule, researchProtocolField) {
		return
	}
	expected := map[string]int{formalBaseRevision: 168, formalRetestRevision: 828}
	issue, found := expected[scientificString(protocol, "revision")]
	if !found || !dslMatches(protocol.get("issue_number"), issue) || protocol.get("requirement_uid") != "ASR-530" {
		site.add("protocol-scope", "protocol must bind a supported revision to its issue and ASR-530")
	}
	if statuses, typed := stringList(protocol.get("evidence_status_values"), true); !typed || !maps.Equal(sdlCatalogSet(statuses), sdlCatalogSet(strings.Fields(formalEvidenceStatuses))) {
		site.add(dslEvidenceStatusRule, "protocol must use the ADR-021 evidence statuses")
	}
	site.shape(protocol.get("analysis_rules"), formalAnalysisRuleKeys, "analysis-rules", "analysis_rules")
	site.protocolClaimClasses(dslRows(protocol.get("claim_classes")))
	site.protocolObligations(dslRows(protocol.get("participant_obligations")))
}

func (site formalFindingSite) protocolClaimClasses(rows []any) {
	ids, unique := formalStableIDs(rows, "claim_class_id")
	if !unique || !maps.Equal(ids, sdlCatalogSet(strings.Fields(formalRequiredClaimClassIDs))) {
		site.add("claim-coverage", "protocol must contain each required claim class exactly once")
	}
	for _, raw := range rows {
		if !site.shape(raw, formalClaimClassKeys, relatedWorkClaimShapeRule, "claim class") {
			continue
		}
		row := object(raw)
		id := pythonRepr(row.get("claim_class_id"))
		if !dslOptions(row.get("expected_evidence_status"), formalEvidenceStatuses) {
			site.add(dslEvidenceStatusRule, "invalid expected status for "+id)
		}
		for _, key := range []string{"allowed_evidence", "disallowed_evidence"} {
			if !formalStringList(row.get(key)) {
				site.add("claim-evidence", id+" needs non-empty "+key)
			}
		}
	}
}

func (site formalFindingSite) protocolObligations(rows []any) {
	ids, unique := formalStableIDs(rows, "obligation_id")
	if !unique || !maps.Equal(ids, sdlCatalogSet(strings.Fields(formalRequiredParticipantObligationIDs))) {
		site.add("participant-coverage", "protocol must contain every participant-semantics obligation exactly once")
	}
	for _, raw := range rows {
		if !site.shape(raw, formalParticipantKeys, "participant-shape", "participant obligation") {
			continue
		}
		row := object(raw)
		positive, negative := scientificString(row, "positive_test_ref"), scientificString(row, "negative_test_ref")
		if positive == negative || !formalTestRef(site.release.repo, positive) || !formalTestRef(site.release.repo, negative) {
			site.add("participant-fixtures", pythonRepr(row.get("obligation_id"))+" needs distinct existing positive and negative test refs")
		}
	}
}

func formalTestRef(repo *repository, ref string) bool {
	path, node, found := strings.Cut(ref, "::")
	if !found || node == "" || strings.ContainsAny(node, "[/") {
		return false
	}
	resolved, present := researchRegularPath(repo, path)
	if !present || filepath.Ext(resolved) != pythonExtension {
		return false
	}
	source, err := researchText(repo, resolved)
	if err != nil {
		return false
	}
	last := strings.LastIndex(node, "::")
	if last >= 0 {
		node = node[last+2:]
	}
	match := regexp.MustCompile(`(?m)^def ` + regexp.QuoteMeta(node) + `\s*\(`)
	return match.MatchString(source)
}

func (r *formalRelease) validateCorpus() map[string]*mapping {
	corpus, site := r.document(formalCorpusField)
	cases := map[string]*mapping{}
	if !site.shape(corpus, formalCorpusKeys, "corpus-shape", formalCorpusField) {
		return cases
	}
	rows := dslRows(corpus.get("cases"))
	if len(rows) == 0 || len(rows) > 128 {
		site.add("case-count", "corpus cases must contain 1..128 entries")
		return cases
	}
	if _, unique := formalStableIDs(rows, "case_id"); !unique {
		site.add("case-ids", "case ids must be unique stable ids")
	}
	protocol, _ := r.document(researchProtocolField)
	polarities := map[string]map[string]bool{}
	for _, claim := range dslRows(protocol.get("claim_classes")) {
		if id, typed := object(claim).get("claim_class_id").(string); typed {
			polarities[id] = map[string]bool{}
		}
	}
	for _, raw := range rows {
		if !site.shape(raw, formalCaseKeys, "case-shape", "case") {
			continue
		}
		row := object(raw)
		if id, typed := row.get("case_id").(string); typed {
			cases[id] = row
		}
		site.caseReferences(row, polarities)
		site.caseFixtures(row)
	}
	for _, claim := range slices.Sorted(maps.Keys(polarities)) {
		if !maps.Equal(polarities[claim], map[string]bool{formalPositiveControl: true, formalNegativeControl: true}) {
			site.add("case-polarity", "claim class "+pythonRepr(claim)+" needs positive and negative cases")
		}
	}
	return cases
}

func (site formalFindingSite) caseReferences(row *mapping, polarities map[string]map[string]bool) {
	id := pythonRepr(row.get("case_id"))
	polarity := scientificString(row, "polarity")
	if set := polarities[scientificString(row, "claim_class_id")]; set != nil {
		set[polarity] = true
	} else {
		site.add("case-claim", "case "+id+" references unknown claim class")
	}
	if !dslOptions(polarity, "positive negative") {
		site.add("case-polarity", "case "+id+" has invalid polarity")
	}
	if !dslOptions(row.get("replay_mode"), formalReplayModes+" "+formalProductionEvidenceReplayModes) {
		site.add("replay-mode", "case "+id+" has invalid replay mode")
	}
}

func (site formalFindingSite) caseFixtures(row *mapping) {
	id := pythonRepr(row.get("case_id"))
	mode := row.get("replay_mode")
	if mode == researchUnsupported {
		if row.get("fixture_path") != nil || row.get("comparison_fixture_path") != nil || row.get("expected_outcome") != researchUnsupported {
			site.add("unsupported-case", "unsupported case "+id+" must have no fixture and outcome unsupported")
		}
	} else {
		site.replayableCaseFixtures(row, id)
	}
	if !researchBoundedText(row.get("limitation"), int(^uint(0)>>1)) {
		site.add("case-limit", "case "+id+" must record a limitation")
	}
}

func (site formalFindingSite) replayableCaseFixtures(row *mapping, id string) {
	repo := site.release.repo
	if _, present := researchRegularPath(repo, scientificString(row, "fixture_path")); !present {
		site.add(formalCasePathRule, "case "+id+" has a missing or unsafe fixture")
	}
	if row.get("replay_mode") == formalCompileDistinguish {
		if _, present := researchRegularPath(repo, scientificString(row, "comparison_fixture_path")); !present {
			site.add(formalCasePathRule, "case "+id+" has a missing or unsafe comparison fixture")
		}
	} else if row.get("comparison_fixture_path") != nil {
		site.add(formalCasePathRule, "case "+id+" has an unexpected comparison fixture")
	}
}
