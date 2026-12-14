package governance

import (
	"maps"
)

func (r *formalRelease) validateAnalysis() {
	analysis, site := r.document(researchAnalysisField)
	if !site.shape(analysis, formalAnalysisKeys, dslAnalysisShapeRule, researchAnalysisField) {
		return
	}
	protocol, _ := r.document(researchProtocolField)
	corpus, _ := r.document(formalCorpusField)
	snapshot, _ := r.document(researchSnapshotField)
	if !dslSame(analysis.get("protocol_revision"), protocol.get("revision")) ||
		!dslSame(analysis.get("corpus_revision"), corpus.get("revision")) || !dslSame(analysis.get("execution_id"), snapshot.get("execution_id")) {
		site.add("analysis-join", "analysis must bind the selected protocol, corpus, and execution")
	}
	expected := formalClaimResults(protocol, corpus, snapshot)
	site.analysisClaims(analysis, expected)
	site.analysisStatus(analysis, expected)
	site.analysisClaimRecord(analysis)
}

func formalClaimResults(protocol, corpus, snapshot *mapping) map[string]map[string]any {
	results := map[string]map[string]any{}
	for _, slice := range []struct {
		row   *mapping
		field string
	}{
		{protocol, "claim_classes"}, {corpus, "cases"}, {snapshot, researchObservationsField}, {snapshot, "participant_observations"},
	} {
		if _, ok := slice.row.get(slice.field).([]any); !ok && slice.row.has(slice.field) {
			return results
		}
	}
	observations := dslByID(dslRows(snapshot.get(researchObservationsField)), "case_id")
	for _, raw := range dslRows(protocol.get("claim_classes")) {
		row := object(raw)
		if id, typed := row.get("claim_class_id").(string); typed {
			results[id] = formalClaim(row, id, dslRows(corpus.get("cases")), observations, snapshot, protocol.get("revision") == formalRetestRevision)
		}
	}
	return results
}

func formalClaim(declaration *mapping, id string, cases []any, observations map[string]*mapping, snapshot *mapping, retest bool) map[string]any {
	total, matching, replayable, unsupported, supportedMatching := formalClaimCounts(id, cases, observations)
	status := declaration.get("expected_evidence_status")
	switch {
	case matching != total || !retest && total == 0 || retest && supportedMatching != replayable:
		status = researchRefuted
	case retest && replayable == 0:
		status = researchUntested
	}
	participants := 0
	if id == "semantic-consistency" {
		participants = len(dslRows(snapshot.get("participant_observations")))
	}
	return map[string]any{researchEvidenceStatusField: status, "case_count": total, "matching_case_count": matching,
		"replayable_case_count": replayable, "unsupported_case_count": unsupported, "participant_obligation_count": participants}
}

func formalClaimCounts(id string, cases []any, observations map[string]*mapping) (int, int, int, int, int) {
	total, matching, replayable, unsupported, supportedMatching := 0, 0, 0, 0, 0
	for _, raw := range cases {
		row := object(raw)
		if row.get("claim_class_id") != id {
			continue
		}
		total++
		observation := observations[scientificString(row, "case_id")]
		matches := observation != nil && dslSame(observation.get("actual_outcome"), row.get("expected_outcome"))
		if matches {
			matching++
		}
		if row.get("replay_mode") == researchUnsupported {
			unsupported++
		} else {
			replayable++
			if matches {
				supportedMatching++
			}
		}
	}
	return total, matching, replayable, unsupported, supportedMatching
}

func (site formalFindingSite) analysisClaims(analysis *mapping, expected map[string]map[string]any) {
	rows, valid := analysis.get("claim_results").([]any)
	if !valid {
		site.add("analysis-results", "claim_results must be a list")
	}
	observed := map[string]bool{}
	invalid := false
	for _, raw := range rows {
		if !site.shape(raw, formalClaimResultKeys, "claim-result-shape", "claim result") {
			continue
		}
		row := object(raw)
		claim, typed := row.get("claim_class_id").(string)
		invalid = invalid || !typed || observed[claim]
		observed[claim] = true
		site.analysisClaim(row, expected[claim])
	}
	if invalid || !maps.Equal(observed, sdlCatalogMapKeys(expected)) {
		site.add("analysis-result-coverage", "analysis must contain exactly one result per claim class")
	}
}

func (site formalFindingSite) analysisClaim(row *mapping, expected map[string]any) {
	id := pythonRepr(row.get("claim_class_id"))
	if expected == nil {
		site.add("analysis-result-join", "unknown claim result "+id)
		return
	}
	for _, key := range []string{researchEvidenceStatusField, "case_count", "matching_case_count", "replayable_case_count", "unsupported_case_count", "participant_obligation_count"} {
		if !dslMatches(row.get(key), expected[key]) {
			site.add("analysis-drift", "claim result "+id+" field "+key+" does not match frozen observations")
			break
		}
	}
	if dslOptions(expected[researchEvidenceStatusField], "untested refuted") && dslOptions(row.get(researchEvidenceStatusField), "partial demonstrated") {
		site.add("unsupported-overclaim", "unproven or refuted class "+id+" cannot be promoted")
	}
	if !formalStringList(row.get("limitations")) {
		site.add("claim-limitations", "claim result "+id+" needs limitations")
	}
}

func (site formalFindingSite) analysisStatus(analysis *mapping, expected map[string]map[string]any) {
	overall := researchUntested
	for _, result := range expected {
		if result[researchEvidenceStatusField] == researchRefuted {
			overall = researchRefuted
			break
		}
		if dslOptions(result[researchEvidenceStatusField], "demonstrated partial") {
			overall = researchPartial
		}
	}
	if analysis.get(researchEvidenceStatusField) != overall {
		site.add("analysis-drift", "overall evidence status does not match claim results")
	}
}

func (site formalFindingSite) analysisClaimRecord(analysis *mapping) {
	const rule = "claim-record"
	raw := analysis.get("claim")
	if !site.shape(raw, formalClaimKeys, rule, "claim") {
		return
	}
	row := object(raw)
	for _, key := range []string{"threats_to_validity", "allowed_evidence", "disallowed_evidence", "evidence_artifacts"} {
		if !formalStringList(row.get(key)) {
			site.add(rule, "claim needs non-empty "+key)
		}
	}
	for _, artifact := range dslRows(row.get("evidence_artifacts")) {
		name, typed := artifact.(string)
		if name == "@snapshot" {
			name = *site.release.documents[researchSnapshotField].path
		}
		if _, present := researchRegularPath(site.release.repo, name); !typed || !present {
			site.add("claim-artifact", "claim references missing or unsafe artifact "+pythonRepr(artifact))
		}
	}
	if !formalStringList(analysis.get("limitations")) || !researchBoundedText(analysis.get("plain_language_outcome"), int(^uint(0)>>1)) {
		site.add("analysis-disclosure", "analysis needs a plain-language outcome and limitations")
	}
}
