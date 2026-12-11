package governance

import (
	"slices"
)

func (b *specificationBundle) validateAnalysis() {
	const rule = dslAnalysisShapeRule
	site := specificationSite{b, b.analysisPath}
	if !site.shape(b.analysis, specificationAnalysisKeys, rule, researchAnalysisField) {
		return
	}
	analysis, snapshot := b.analysis, b.snapshot
	if !dslSame(analysis.get("protocol_revision"), b.protocol.get("revision")) || !dslSame(analysis.get("snapshot_id"), snapshot.get("snapshot_id")) {
		site.add("analysis-join", "analysis joins are stale")
	}
	digest := researchValueDigest(snapshot)
	if digest == "" || analysis.get("snapshot_sha256") != digest {
		site.add("analysis-join", "analysis is not bound to the complete execution snapshot")
	}
	site.analysisShape()
	expected := b.analysisOutcomes(digest)
	for field, value := range expected {
		if !dslMatches(analysis.get(field), value) {
			site.add("analysis-stale", "analysis outcome fields do not match the protocol-derived snapshot result")
			return
		}
	}
}

func (site specificationSite) analysisShape() {
	const rule = dslAnalysisShapeRule
	b := site.bundle
	for _, field := range []struct{ name, keys string }{
		{"classification_counts", specificationExpectedClassifications},
		{"load_bearing_results", "failed missing passed total"},
	} {
		if !researchFields(object(b.analysis.get(field.name)), field.keys) {
			site.add(rule, field.name+" is invalid")
		}
	}
	if requests, ok := b.analysis.get("request_results").([]any); ok {
		for index, raw := range requests {
			site.shape(raw, specificationRequestResultKeys, rule, dslIndex("request_results", index))
		}
	} else {
		site.add(rule, "request_results must be a list")
	}
	site.shape(b.analysis.get("claim"), specificationClaimKeys, rule, "claim")
}

func (b *specificationBundle) analysisOutcomes(digest string) map[string]any {
	concepts := dslByID(dslRows(b.protocol.get("concepts")), "concept_id")
	results := dslByID(dslRows(b.snapshot.get("concept_results")), "concept_id")
	counts, leakage := specificationObservedClasses(dslRows(b.snapshot.get("concept_results")))
	summary := specificationLoadBearing(concepts, results)
	requests := []map[string]any{}
	partial := false
	for _, raw := range dslRows(b.protocol.get("requests")) {
		if request := object(raw); request != nil {
			result, failed := specificationRequestResult(request, concepts, results)
			partial = partial || failed
			requests = append(requests, result)
		}
	}
	status := researchDemonstrated
	if summary[researchMissing] > 0 || summary[researchFailed] > 0 || len(leakage) > 0 {
		status = researchRefuted
	} else if partial {
		status = researchPartial
	}
	return map[string]any{
		"snapshot_sha256": digest, "classification_counts": counts, "load_bearing_results": summary,
		"request_results": requests, "backend_leakage": leakage, "execution_status": b.snapshot.get("execution_status"), researchEvidenceStatusField: status,
	}
}

func specificationObservedClasses(rows []any) (map[string]int, []map[string]any) {
	counts := map[string]int{
		specificationDirectClassification: 0, "profile-or-manifest-constraint": 0, "deliberately-backend-specific": 0, researchMissing: 0,
	}
	leakage := []map[string]any{}
	for _, raw := range rows {
		row := object(raw)
		classification := scientificString(row, "classification")
		if _, known := counts[classification]; known {
			counts[classification]++
		}
		for _, entry := range dslRows(row.get("backend_vocabulary_occurrences")) {
			occurrence := object(entry)
			if occurrence == nil || occurrence.get("allowed") == true {
				continue
			}
			value := map[string]any{"concept_id": row.get("concept_id")}
			for _, key := range sortedMappingKeys(occurrence) {
				value[key] = occurrence.get(key)
			}
			leakage = append(leakage, value)
		}
	}
	return counts, leakage
}

func specificationLoadBearing(concepts, results map[string]*mapping) map[string]int {
	out := map[string]int{"total": 0, researchPassed: 0, researchFailed: 0, researchMissing: 0}
	for id, concept := range concepts {
		if concept.get("load_bearing") != true {
			continue
		}
		out["total"]++
		observed := results[id]
		switch {
		case observed.get("classification") == researchMissing:
			out[researchMissing]++
		case specificationResultFailed(concept, observed):
			out[researchFailed]++
		default:
			out[researchPassed]++
		}
	}
	return out
}

func specificationResultFailed(concept, observed *mapping) bool {
	return !dslSame(concept.get("expected_classification"), observed.get("classification")) ||
		slices.ContainsFunc(dslRows(observed.get("stage_results")), func(raw any) bool {
			stage := object(raw)
			return stage != nil && stage.get("outcome") != researchPassed
		})
}

func specificationRequestResult(request *mapping, concepts, results map[string]*mapping) (map[string]any, bool) {
	ids := dslRows(request.get("concept_ids"))
	missing, failed := 0, 0
	critical := false
	for _, raw := range ids {
		id, _ := raw.(string)
		result := results[id]
		concept := concepts[scientificString(result, "concept_id")]
		if result.get("classification") == researchMissing {
			missing++
		}
		for _, rawStage := range dslRows(result.get("stage_results")) {
			if dslOptions(object(rawStage).get("outcome"), "failed not_run tool_failed") {
				failed++
			}
		}
		critical = critical || concept.get("load_bearing") == true && (result.get("classification") == researchMissing || specificationResultFailed(concept, result))
	}
	status := researchDemonstrated
	if critical {
		status = researchRefuted
	} else if missing+failed > 0 {
		status = researchPartial
	}
	return map[string]any{"request_id": request.get("request_id"), researchStatusField: status, "concept_count": len(ids), "missing_count": missing, "failed_stage_count": failed}, missing+failed > 0
}
