package governance

import (
	"maps"
	"strconv"
	"strings"
)

func (r *formalRelease) validateRetest(snapshot, protocol, corpus *mapping, cases map[string]*mapping, site formalFindingSite) {
	sourceBound := formalSourceBound(scientificString(r.manifest, "revision"))
	keys := formalSnapshotV2Keys
	if sourceBound {
		keys += " source_state"
	}
	if !site.shape(snapshot, keys, researchSnapshotShapeRule, "retest snapshot") {
		return
	}
	if sourceBound {
		r.validateFormalSourceIdentity(snapshot, site)
	}
	r.validateRetainedCorpus(cases)
	site.retestHeader(snapshot, protocol, corpus)
	commands := site.retestCommands(snapshot, protocol)
	archive := formalArchive{
		site:     site,
		pins:     dslByID(dslRows(r.manifest.get("artifacts")), researchPathField),
		selected: map[string]bool{},
	}
	archive.checkObservations(snapshot, cases, commands)
	archive.checkSelection(cases, commands, sourceBound)
	site.retestParticipants(snapshot, protocol)
	site.retestBaseline(snapshot, cases, sourceBound)
}

func formalSourceBound(revision string) bool {
	major, _, _ := strings.Cut(revision, ".")
	value, err := strconv.ParseUint(major, 10, 64)
	return researchCaptureRevision.MatchString(revision) || err == nil && value >= 4
}

func (site formalFindingSite) retestHeader(snapshot, protocol, corpus *mapping) {
	if !dslSame(snapshot.get("protocol_revision"), protocol.get("revision")) ||
		!dslSame(snapshot.get("corpus_revision"), corpus.get("revision")) ||
		snapshot.get("execution_status") != researchExecutionComplete {
		site.add("snapshot-revision", "retest snapshot must bind the selected revisions and a complete execution")
	}
	if !relatedWorkGitRevision.MatchString(scientificString(snapshot, "raes_revision")) {
		site.add("revision-pin", "retest snapshot must pin a full RAES commit")
	}
	versions := object(snapshot.get("versions"))
	valid := researchFields(versions, formalVersionKeys)
	for field := range strings.FieldsSeq(formalVersionKeys) {
		valid = valid && formalStringList([]any{versions.get(field)})
	}
	if !valid {
		site.add("version-disclosure", "retest snapshot must record the bounded output-affecting versions")
	}
}

func (site formalFindingSite) retestCommands(snapshot, protocol *mapping) map[string]*mapping {
	rows, typed := snapshot.get("commands").([]any)
	_, unique := formalStableIDs(rows, "command_id")
	if !typed || !unique {
		site.add("commands", "retest command ids must be a unique bounded list")
	} else {
		for _, raw := range rows {
			row := object(raw)
			if site.shape(raw, formalCommandKeys, "command-shape", "retest command") &&
				(!formalStringList(row.get("argv")) || row.get("network") != formalNetworkDisabled) {
				site.add("commands", "command "+pythonRepr(row.get("command_id"))+" must use fixed argv with network disabled")
			}
		}
	}
	commands := dslByID(rows, "command_id")
	if !dslMatches(commands["participant-fixtures"].get("argv"), formalParticipantCommand(protocol)) {
		site.add("participant-command", "retest snapshot must retain the complete participant fixture command")
	}
	return commands
}

func (site formalFindingSite) retestParticipants(snapshot, protocol *mapping) {
	obligations := dslByID(dslRows(protocol.get("participant_obligations")), "obligation_id")
	rows, typed := snapshot.get("participant_observations").([]any)
	ids, unique := formalStableIDs(rows, "obligation_id")
	if !typed || !unique || !maps.Equal(ids, sdlCatalogMapKeys(obligations)) {
		site.add("participant-observation-coverage", "retest snapshot must retain every participant obligation exactly once")
		return
	}
	for _, raw := range rows {
		if !site.shape(raw, formalParticipantObservationKeys, "participant-observation-shape", "participant observation") {
			continue
		}
		row := object(raw)
		obligation := obligations[scientificString(row, "obligation_id")]
		refs := []any{obligation.get("positive_test_ref"), obligation.get("negative_test_ref")}
		if !dslSame(row.get("execution_id"), snapshot.get("execution_id")) || !dslMatches(row.get("evidence_refs"), refs) ||
			row.get("positive_outcome") != researchPassed || row.get("negative_outcome") != researchPassed || !formalStringList(row.get("limitations")) {
			site.add("participant-observation-join", "participant observation "+pythonRepr(row.get("obligation_id"))+" is stale")
		}
	}
}
