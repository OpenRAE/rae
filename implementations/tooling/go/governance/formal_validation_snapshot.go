package governance

import (
	"maps"
	"strings"
)

const formalParticipantObligationLabel = "participant obligation "

func (r *formalRelease) validateSnapshot(cases map[string]*mapping) {
	snapshot, site := r.document(researchSnapshotField)
	protocol, _ := r.document(researchProtocolField)
	corpus, _ := r.document(formalCorpusField)
	if protocol.get("revision") == formalRetestRevision {
		r.validateRetest(snapshot, protocol, corpus, cases, site)
		return
	}
	if !site.shape(snapshot, formalSnapshotKeys, researchSnapshotShapeRule, researchSnapshotField) {
		return
	}
	if !dslSame(snapshot.get("protocol_revision"), protocol.get("revision")) || !dslSame(snapshot.get("corpus_revision"), corpus.get("revision")) {
		site.add("snapshot-revision", "snapshot must bind the selected protocol and corpus revisions")
	}
	if snapshot.get("execution_status") != researchExecutionComplete {
		site.add("execution-status", "snapshot must preserve a complete execution")
	}
	if !relatedWorkGitRevision.MatchString(scientificString(snapshot, dslHistoricalRevision)) {
		site.add("revision-pin", "historical revision must be a full immutable Git commit")
	}
	site.snapshotCommands(snapshot, protocol)
	site.snapshotObservations(snapshot, cases)
	site.snapshotParticipants(snapshot, protocol)
}

func (site formalFindingSite) snapshotCommands(snapshot, protocol *mapping) {
	rows := dslRows(snapshot.get("commands"))
	if len(rows) == 0 {
		site.add("commands", "snapshot must record fixed-argv reproduction commands")
		return
	}
	ids, unique := formalStableIDs(rows, "command_id")
	if len(ids) == 0 || !unique {
		site.add("commands", "command ids must be unique stable ids")
	}
	var commands []*mapping
	for _, raw := range rows {
		row := object(raw)
		if row.get("command_id") == "participant-fixtures" {
			commands = append(commands, row)
		}
		if site.shape(raw, formalCommandKeys, "command-shape", "command") &&
			(!formalStringList(row.get("argv")) || row.get("network") != formalNetworkDisabled) {
			site.add("commands", "command "+pythonRepr(row.get("command_id"))+" must use non-empty argv and disabled network")
		}
	}
	expected := formalParticipantCommand(protocol)
	if len(commands) != 1 || !dslMatches(commands[0].get("argv"), expected) {
		site.add("participant-command", "snapshot must bind the participant replay command to every declared positive and negative test ref")
	}
}

func formalParticipantCommand(protocol *mapping) []string {
	expected := []string{"implementations/python/.venv/bin/pytest", "-q"}
	for _, raw := range dslRows(protocol.get("participant_obligations")) {
		row := object(raw)
		for _, field := range []string{"positive_test_ref", "negative_test_ref"} {
			if value := scientificString(row, field); strings.TrimFunc(value, pythonWhitespace) != "" {
				expected = append(expected, value)
			}
		}
	}
	return expected
}

func (site formalFindingSite) snapshotObservations(snapshot *mapping, cases map[string]*mapping) {
	rows, valid := snapshot.get(researchObservationsField).([]any)
	if !valid {
		site.add(researchObservationsField, "snapshot observations must be a list")
	}
	observed := map[string]bool{}
	invalid := false
	for _, raw := range rows {
		if !site.shape(raw, formalObservationKeys, "observation-shape", "observation") {
			continue
		}
		row := object(raw)
		id, typed := row.get("case_id").(string)
		invalid = invalid || !typed || observed[id]
		observed[id] = true
		site.snapshotObservation(row, snapshot, cases[id])
	}
	if invalid || !maps.Equal(observed, sdlCatalogMapKeys(cases)) {
		site.add("observation-coverage", "snapshot must contain exactly one observation per corpus case")
	}
}

func (site formalFindingSite) snapshotObservation(row, snapshot, declared *mapping) {
	id := pythonRepr(row.get("case_id"))
	if declared == nil {
		site.add("observation-case", "observation references unknown case "+id)
		return
	}
	if !dslSame(row.get("execution_id"), snapshot.get("execution_id")) || !dslSame(row.get("configuration_id"), snapshot.get("configuration_id")) {
		site.add("observation-join", researchObservationLabel+id+" must bind the snapshot execution and configuration")
	}
	replayable := declared.get("replay_mode") != researchUnsupported
	if row.get("replayable") != replayable {
		site.add("observation-replayable", researchObservationLabel+id+" misstates replayability")
	}
	if !formalStringList(row.get("evidence_refs")) || !formalStringList(row.get("limitations")) {
		site.add("observation-evidence", researchObservationLabel+id+" needs evidence refs and limitations")
	}
	if !replayable && (row.get("actual_outcome") != researchUnsupported || row.get("diagnostic_kind") != nil || row.get("result_digest") != nil) {
		site.add("unsupported-observation", "unsupported observation "+id+" must not synthesize diagnostics or results")
	}
}

func (site formalFindingSite) snapshotParticipants(snapshot, protocol *mapping) {
	rows, valid := snapshot.get("participant_observations").([]any)
	if !valid {
		site.add("participant-observations", "participant observations must be a list")
	}
	obligations := dslByID(dslRows(protocol.get("participant_obligations")), "obligation_id")
	observed := map[string]bool{}
	invalid := false
	for _, raw := range rows {
		if !site.shape(raw, formalParticipantObservationKeys, "participant-observation-shape", "participant observation") {
			continue
		}
		row := object(raw)
		id, typed := row.get("obligation_id").(string)
		invalid = invalid || !typed || observed[id]
		observed[id] = true
		site.snapshotParticipant(row, snapshot, obligations[id])
	}
	if invalid || !maps.Equal(observed, sdlCatalogMapKeys(obligations)) {
		site.add("participant-observation-coverage", "snapshot must contain exactly one observation per participant obligation")
	}
}

func (site formalFindingSite) snapshotParticipant(row, snapshot, obligation *mapping) {
	const rule = "participant-observation-evidence"
	id := pythonRepr(row.get("obligation_id"))
	expected := []any{}
	if obligation == nil {
		site.add("participant-observation-join", "unknown participant obligation "+id)
	} else {
		expected = append(expected, obligation.get("positive_test_ref"), obligation.get("negative_test_ref"))
	}
	if !dslSame(row.get("execution_id"), snapshot.get("execution_id")) {
		site.add("participant-observation-join", "participant observation must bind the snapshot execution")
	}
	if !dslMatches(row.get("evidence_refs"), expected) {
		site.add(rule, formalParticipantObligationLabel+id+" must bind its declared positive and negative refs")
	}
	if row.get("positive_outcome") != researchPassed || row.get("negative_outcome") != researchPassed {
		site.add("participant-result", formalParticipantObligationLabel+id+" did not preserve passing fixtures")
	}
	if !formalStringList(row.get("evidence_refs")) || len(dslRows(row.get("evidence_refs"))) != 2 || !formalStringList(row.get("limitations")) {
		site.add(rule, formalParticipantObligationLabel+id+" needs two evidence refs and limitations")
	}
}
