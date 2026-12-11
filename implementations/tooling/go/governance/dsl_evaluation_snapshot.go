package governance

import (
	"maps"
	"slices"
)

func dslSnapshotRecords() [][2]string {
	return [][2]string{
		{researchSubjectsField, dslSubjectKeys}, {researchAttemptsField, dslAttemptKeys}, {researchObservationsField, dslObservationKeys},
		{researchReviewsField, dslReviewKeys}, {"deviations", dslDeviationKeys}, {researchWithdrawalsField, dslWithdrawalKeys}, {"disagreements", dslDisagreementKeys},
	}
}

type dslExecution struct {
	subjects, attempts         map[string]*mapping
	subjectOrder, attemptOrder []string
	withdrawn                  map[string]bool
	observed                   map[dslOpportunity]*mapping
	children                   map[string]map[string]bool
}

type dslOpportunity struct{ attempt, measure, stage string }

func (s *dslStudy) validateSnapshot() {
	const rule = researchSnapshotShapeRule
	site := dslFindingSite{s, s.snapshotPath}
	if !site.shape(s.snapshot, dslSnapshotKeys, rule, researchSnapshotField) {
		return
	}
	if !relatedWorkEqual(s.snapshot.get("protocol_revision"), s.protocol.get("revision")) {
		site.add("snapshot-join", "protocol revision mismatch")
	}
	if !relatedWorkGitRevision.MatchString(scientificString(s.snapshot, dslHistoricalRevision)) {
		site.add("snapshot-pin", "RAES revision must be full Git SHA")
	}
	if !dslOptions(s.snapshot.get("execution_status"), "not_started in_progress complete") {
		site.add("snapshot-status", "invalid execution status")
	}
	site.validatePublicSurfaces()
	for _, record := range dslSnapshotRecords() {
		s.execution[record[0]] = site.list(s.snapshot.get(record[0]), dslExecutionLimit, rule, record[0])
		for index, row := range s.execution[record[0]] {
			site.shape(row, record[1], rule, dslIndex(record[0], index))
		}
	}
	if s.snapshot.get("execution_status") == researchNotStarted {
		site.validateNoExecution()
		return
	}
	site.validateExecution()
}

func (site dslFindingSite) validatePublicSurfaces() {
	const rule = researchSnapshotShapeRule
	snapshot := site.study.snapshot
	rows := site.list(snapshot.get("public_surface"), dslCatalogLimit, rule, "public_surface")
	site.ids(rows, "surface_id", "snapshot-id", "public surface")
	for i, raw := range rows {
		if !site.shape(raw, dslSurfaceKeys, rule, dslIndex("public_surface", i)) {
			continue
		}
		row := object(raw)
		if artifact, valid := row.get("artifact").(string); !valid || !site.study.artifact(artifact, false) {
			site.add("public-surface-path", pythonStr(row.get("surface_id"))+": unsafe or missing artifact")
		}
	}
	site.shape(snapshot.get("ethics_review"), dslEthicsReviewKeys, rule, "ethics_review")
}

func (site dslFindingSite) validateNoExecution() {
	s := site.study
	var populated []string
	for field, rows := range s.execution {
		if len(rows) > 0 {
			populated = append(populated, field)
		}
	}
	slices.Sort(populated)
	if len(populated) > 0 {
		site.add("not-started-observations", "not-started snapshot contains execution records: "+pythonRepr(populated))
	}
	if ethics := object(s.snapshot.get("ethics_review")); ethics != nil && !dslOptions(ethics.get(researchStatusField), "pending not_required") {
		site.add("ethics-state", "not-started snapshot must remain pending or explicitly not-required")
	}
}

func (site dslFindingSite) validateExecution() {
	s := site.study
	spec := [][4]string{
		{researchSubjectsField, researchSubjectID, "subject", "subject_ids"}, {researchAttemptsField, "attempt_id", "attempt", "attempt_ids"},
		{researchObservationsField, "observation_id", "observation", "observation_ids"}, {researchReviewsField, "review_id", "review", "review_ids"},
		{researchWithdrawalsField, researchSubjectID, "withdrawal", "withdrawal_subject_ids"},
	}
	for _, entry := range spec {
		s.executionIDs[entry[3]] = site.ids(s.execution[entry[0]], entry[1], "snapshot-id", entry[2])
	}
	exec := dslExecution{withdrawn: s.executionIDs["withdrawal_subject_ids"],
		observed: map[dslOpportunity]*mapping{}, children: map[string]map[string]bool{},
	}
	exec.subjects, exec.subjectOrder = dslClosedByID(s.execution[researchSubjectsField], dslSubjectKeys, researchSubjectID)
	exec.attempts, exec.attemptOrder = dslClosedByID(s.execution[researchAttemptsField], dslAttemptKeys, "attempt_id")
	site.validateSubjects(exec)
	site.validateAttempts(exec)
	site.validateObservations(exec)
	site.validateOpportunities(exec)
	reviews := site.validateReviews(exec)
	site.validateDisagreements()
	if s.snapshot.get("execution_status") == researchExecutionComplete {
		site.validateCompletion(exec, reviews)
	}
}

func dslClosedByID(rows []any, keys, identity string) (map[string]*mapping, []string) {
	result := map[string]*mapping{}
	var order []string
	for _, raw := range rows {
		row := object(raw)
		if !researchFields(row, keys) {
			continue
		}
		if id, typed := row.get(identity).(string); typed {
			if result[id] == nil {
				order = append(order, id)
			}
			result[id] = row
		}
	}
	return result, order
}

func (site dslFindingSite) validateSubjects(exec dslExecution) {
	s := site.study
	bands := dslValueSet(object(s.protocol.get("sampling_plan")), "experience_bands")
	withdrawn := map[string]bool{}
	for _, id := range exec.subjectOrder {
		row := exec.subjects[id]
		if !s.catalogIDs[researchPersonaIDs][scientificString(row, researchPersonaID)] {
			site.add("subject-join", id+": unknown persona")
		}
		if !dslOptions(row.get("consent_status"), "consented withdrawn") {
			site.add("consent-status", id+": invalid consent status")
		}
		if !researchBoundedText(row.get("experience_band"), 200) || !bands[scientificString(row, "experience_band")] {
			site.add("subject-shape", id+": invalid experience band")
		}
		if row.get("consent_status") == researchWithdrawn {
			withdrawn[id] = true
		}
	}
	if !maps.Equal(withdrawn, exec.withdrawn) {
		site.add("withdrawal-join", "withdrawal records must exactly match subjects with withdrawn consent")
	}
	site.validateWithdrawalRows(s.execution[researchWithdrawalsField])
}

func (site dslFindingSite) validateWithdrawalRows(rows []any) {
	for _, raw := range rows {
		row := object(raw)
		if researchFields(row, dslWithdrawalKeys) && (!researchBoundedText(row.get("recorded_at"), 100) || row.get("retained_aggregate_only") != true) {
			site.add("withdrawal-shape", pythonStr(row.get(researchSubjectID))+": withdrawal must retain aggregate counts only")
		}
	}
}
