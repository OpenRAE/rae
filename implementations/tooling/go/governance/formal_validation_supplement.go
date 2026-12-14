package governance

import (
	"maps"
	"strings"
)

type formalSupplementSite formalFindingSite

func (site formalSupplementSite) add(rule, message string) {
	site.release.findings = append(site.release.findings, finding("formal-satisfiability-"+rule, message, site.path))
}

func (site formalSupplementSite) shape(value any, fields, rule, label string) bool {
	return formalClosedRecord(value, fields, label, func(message string) { site.add(rule, message) })
}

func (r *formalRelease) validateScopeSupplement() {
	snapshotPin, analysisPin := r.pins["satisfiability-snapshot"], r.pins["satisfiability-analysis"]
	if snapshotPin == nil && analysisPin == nil {
		return
	}
	if snapshotPin == nil || analysisPin == nil {
		(formalFindingSite{r, r.path}).add("release-artifacts", "historical satisfiability evidence must be selected atomically")
		return
	}
	snapshot, snapshotSite := r.supplementDocument(snapshotPin)
	analysis, analysisSite := r.supplementDocument(analysisPin)
	if !analysisSite.shape(analysis, formalSatisfiabilityAnalysisKeys, dslAnalysisShapeRule, "satisfiability analysis") {
		return
	}
	snapshotValid := snapshotSite.shape(snapshot, formalSatisfiabilitySnapshotKeys, researchSnapshotShapeRule, "satisfiability execution snapshot")
	analysisSite.scope(analysis)
	if !snapshotValid {
		return
	}
	snapshotSite.snapshotJoin(snapshot, analysis)
	cases := analysisSite.cases(analysis)
	if cases == nil {
		return
	}
	snapshotSite.commands(snapshot, analysis, cases)
	observations := snapshotSite.observations(snapshot, cases)
	for _, raw := range dslRows(analysis.get("cases")) {
		if analysisSite.shape(raw, formalSatisfiabilityCaseKeys, "case-shape", "satisfiability case") {
			analysisSite.control(object(raw), observations, snapshotSite)
		}
	}
}

func (r *formalRelease) supplementDocument(pin *mapping) (*mapping, formalSupplementSite) {
	path := scientificString(pin, researchPathField)
	return formalPinnedObject(r.repo, path, scientificString(pin, "sha256")), formalSupplementSite{r, path}
}

func (site formalSupplementSite) scope(analysis *mapping) {
	const project = "a" + "ces-"
	if analysis.get("profile") != project+"formal-satisfiability-analysis/v1" || analysis.get("revision") != formalBaseRevision ||
		!dslMatches(analysis.get("issue_number"), 826) || analysis.get("requirement_uid") != "ASR-530" ||
		analysis.get("analysis_profile") != project+"finite-domain-satisfiability-v1" || analysis.get("claim_class_id") != "constraint-satisfiability" {
		site.add("scope", "the supplement must remain bound to issue 826, ASR-530, and the v1 finite-domain profile")
	}
}

func (site formalSupplementSite) snapshotJoin(snapshot, analysis *mapping) {
	const profile = "a" + "ces-formal-satisfiability-execution/v1"
	if snapshot.get("profile") != profile || snapshot.get("revision") != formalBaseRevision ||
		!dslSame(snapshot.get("execution_id"), analysis.get("execution_id")) ||
		!dslSame(snapshot.get("revision"), analysis.get("snapshot_revision")) ||
		!dslSame(snapshot.get("analysis_profile"), analysis.get("analysis_profile")) ||
		!formalStringList([]any{snapshot.get("captured_at"), snapshot.get("solver_configuration_digest")}) ||
		!dslMatches(snapshot.get("deviations"), []any{}) {
		site.add("snapshot-join", "the execution snapshot must bind the analysis, profile, configuration, and no-deviation run")
	}
	if analysis.get(researchEvidenceStatusField) != researchDemonstrated || !formalStringList([]any{analysis.get("scope")}) || !formalStringList(analysis.get("limitations")) {
		doc := formalSupplementSite{site.release, scientificString(site.release.pins["satisfiability-analysis"], researchPathField)}
		doc.add("disclosure", "the bounded demonstrated result requires a scope and non-empty limitations")
	}
}

func (site formalSupplementSite) cases(analysis *mapping) map[string]*mapping {
	const rule = "control-coverage"
	rows := dslRows(analysis.get("cases"))
	if len(rows) != 3 {
		site.add(rule, "the supplement requires exactly one positive, negative, and unsupported control")
		return nil
	}
	ids, unique := formalStableIDs(rows, "case_id")
	controls := dslByID(rows, "control")
	if !unique || len(ids) != len(rows) || !maps.Equal(sdlCatalogMapKeys(controls), sdlCatalogSet([]string{formalPositiveControl, formalNegativeControl, researchUnsupported})) {
		site.add(rule, "controls and case ids must be complete, unique, and stable")
	}
	return dslByID(rows, "case_id")
}

func (site formalSupplementSite) commands(snapshot, analysis *mapping, cases map[string]*mapping) {
	rows, typed := snapshot.get("commands").([]any)
	ids, unique := formalStableIDs(rows, "command_id")
	if !typed || !unique || !maps.Equal(ids, sdlCatalogMapKeys(cases)) {
		site.add("snapshot-commands", "the snapshot requires one fixed-argv command per satisfiability case")
		return
	}
	for _, raw := range rows {
		if site.shape(raw, formalCommandKeys, "command-shape", "satisfiability command") {
			command := object(raw)
			site.command(command, analysis, cases[scientificString(command, "command_id")])
		}
	}
}

func (site formalSupplementSite) command(command, analysis, control *mapping) {
	argv := []any{"implementations/python/.venv/bin/" + "a" + "ces", "processor", formalSatisfiabilityMode,
		control.get("fixture_path"), "--profile", analysis.get("analysis_profile")}
	if !dslMatches(command.get("argv"), argv) || command.get("network") != formalNetworkDisabled {
		site.add("snapshot-commands", "command "+pythonRepr(command.get("command_id"))+" drifted from its fixed offline invocation")
	}
}

func (site formalSupplementSite) observations(snapshot *mapping, cases map[string]*mapping) map[string]*mapping {
	rows, typed := snapshot.get(researchObservationsField).([]any)
	ids, unique := formalStableIDs(rows, "case_id")
	if !typed || !unique || !maps.Equal(ids, sdlCatalogMapKeys(cases)) {
		site.add("snapshot-coverage", "the snapshot requires one observation per satisfiability case")
		return nil
	}
	out := map[string]*mapping{}
	for _, raw := range rows {
		if site.shape(raw, formalSatisfiabilityObservationKeys, "observation-shape", "satisfiability observation") {
			row := object(raw)
			out[scientificString(row, "case_id")] = row
			if row.get("evidence_profile") != "scenario-satisfiability-evidence/v1" || row.get("replayable") != true ||
				!formalStringList([]any{row.get("limitation")}) {
				site.add("snapshot-disclosure", researchObservationLabel+pythonRepr(row.get("case_id"))+" lacks replay or limitation disclosure")
			}
		}
	}
	return out
}

func (site formalSupplementSite) control(row *mapping, observations map[string]*mapping, snapshotSite formalSupplementSite) {
	id := pythonRepr(row.get("case_id"))
	expected := map[string]string{formalPositiveControl: "satisfiable", formalNegativeControl: "unsatisfiable", researchUnsupported: researchUnsupported}[scientificString(row, "control")]
	if expected == "" || !dslMatches(row.get("expected_outcome"), expected) {
		site.add("replay-drift", "case "+id+" does not preserve its control outcome")
	}
	fixture, err := researchReadPinnedArtifact(site.release.repo, scientificString(row, "fixture_path"), formalFileLimit)
	if err != nil {
		site.add(formalCasePathRule, "case "+id+" has a missing or unsafe fixture")
		return
	}
	if !formalStringList([]any{row.get("limitation")}) {
		site.add("case-limit", "case "+id+" must record a limitation")
	}
	observation := observations[scientificString(row, "case_id")]
	digest, prefixed := strings.CutPrefix(scientificString(row, "expected_normalized_model_digest"), "sha256:")
	if !prefixed || !relatedWorkSHA.MatchString(digest) || !dslSame(observation.get("normalized_model_digest"), row.get("expected_normalized_model_digest")) ||
		!dslMatches(observation.get(formalOutcomeField), expected) || !dslMatches(observation.get("source_byte_digest"), "sha256:"+researchDigest(fixture)) {
		snapshotSite.add("snapshot-drift", "historical control or source digest join is invalid")
	}
}
