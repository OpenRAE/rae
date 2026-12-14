package governance

import (
	"fmt"
	"maps"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
)

const formalProductionReplay = "production-replay"

const formalCorpusInput = "corpus-input"
const formalProductionEvidence = "production-evidence"
const formalProductionJoin = "production-evidence-join"
const formalProductionCommand = "production-command"
const formalOutcomeField = "actual_outcome"
const formalDiagnosticField = "diagnostic_kind"
const formalResultDigestField = "result_digest"
const formalEvidencePathField = "evidence_artifact_path"
const formalEvidenceDigestField = "evidence_digest"

type formalArchive struct {
	site     formalFindingSite
	pins     map[string]*mapping
	selected map[string]bool
}

func (a formalArchive) checkObservations(snapshot *mapping, cases, commands map[string]*mapping) {
	const coverageRule = "observation-coverage"
	rows, typed := snapshot.get(researchObservationsField).([]any)
	ids, unique := formalStableIDs(rows, "case_id")
	if !typed || !unique {
		a.site.add(coverageRule, "retest observations must have unique case ids")
	} else {
		for _, raw := range rows {
			if a.site.shape(raw, formalObservationV2Keys, "observation-shape", "retest observation") {
				row := object(raw)
				id := scientificString(row, "case_id")
				a.checkObservation(snapshot, row, cases[id], commands[id])
			}
		}
	}
	if !maps.Equal(ids, sdlCatalogMapKeys(cases)) {
		a.site.add(coverageRule, "retest snapshot must contain exactly one observation per v2 corpus case")
	}
}

func (a formalArchive) checkObservation(snapshot, row, declared, command *mapping) {
	id := pythonRepr(row.get("case_id"))
	if declared == nil {
		a.site.add("observation-case", "observation references unknown case "+id)
		return
	}
	if !dslSame(row.get("execution_id"), snapshot.get("execution_id")) || !dslSame(row.get("configuration_id"), snapshot.get("configuration_id")) {
		a.site.add("observation-join", researchObservationLabel+id+" must bind the retest execution and configuration")
	}
	if row.get("replayable") != (declared.get("replay_mode") != researchUnsupported) {
		a.site.add("observation-replayable", researchObservationLabel+id+" misstates replayability")
	}
	if !formalStringList(row.get("evidence_refs")) || !formalStringList(row.get("limitations")) {
		a.site.add("observation-evidence", researchObservationLabel+id+" needs evidence refs and explicit limitations")
	}
	if dslOptions(declared.get("replay_mode"), formalProductionEvidenceReplayModes) {
		a.checkProductionObservation(row, declared, command)
	} else {
		a.site.retestHistoricalObservation(row, declared, id)
	}
}

func (site formalFindingSite) retestHistoricalObservation(row, declared *mapping, id string) {
	for _, key := range []string{"evidence_profile", "analysis_profile", "configuration_digest", formalEvidenceDigestField,
		formalEvidencePathField, "evidence_artifact_sha256", "source_digest"} {
		if row.get(key) != nil {
			site.add(formalProductionJoin, "retained case "+id+" must not synthesize a production envelope")
			break
		}
	}
	outcome, diagnostic, digest := row.get(formalOutcomeField), row.get(formalDiagnosticField), row.get(formalResultDigestField)
	if declared.get("replay_mode") == researchUnsupported {
		if outcome != researchUnsupported || diagnostic != nil || digest != nil {
			site.add("unsupported-observation", "historical unsupported case "+id+" must remain unsupported")
		}
		return
	}
	_, diagnosticString := diagnostic.(string)
	if !dslSame(outcome, declared.get("expected_outcome")) || diagnostic != nil && !diagnosticString ||
		digest != nil && !relatedWorkSHA.MatchString(scientificString(row, formalResultDigestField)) {
		site.add("replay-drift", "historical outcome differs from its control")
	}
}

func (a formalArchive) checkSelection(cases, commands map[string]*mapping, sourceBound bool) {
	missingCommand := false
	for id, declared := range cases {
		if dslOptions(declared.get("replay_mode"), formalProductionEvidenceReplayModes) && commands[id] == nil {
			missingCommand = true
		}
		if sourceBound {
			a.selectPath(declared, "fixture_path")
			a.selectPath(declared, "comparison_fixture_path")
		}
	}
	if missingCommand {
		a.site.add(formalProductionCommand, "every production evidence case needs one fixed command")
	}
	pinned := map[string]bool{}
	for path, pin := range a.pins {
		if dslOptions(pin.get(researchKindField), formalCorpusInput+" "+formalProductionEvidence) {
			pinned[path] = true
		}
	}
	if !maps.Equal(a.selected, pinned) {
		site := formalFindingSite{a.site.release, a.site.release.path}
		site.add(formalProductionJoin, "the atomic release must select exactly every production input and evidence artifact")
	}
}

func (a formalArchive) selectPath(record *mapping, key string) string {
	name, typed := record.get(key).(string)
	if typed {
		a.selected[name] = true
	}
	return name
}

func (a formalArchive) checkProductionObservation(row, declared, command *mapping) {
	id := pythonRepr(row.get("case_id"))
	fixture := a.selectPath(declared, "fixture_path")
	evidence := a.selectPath(row, formalEvidencePathField)
	_, fixturePresent := researchRegularPath(a.site.release.repo, fixture)
	_, evidencePresent := researchRegularPath(a.site.release.repo, evidence)
	pin := a.pins[evidence]
	if !fixturePresent || !evidencePresent ||
		a.pins[fixture].get(researchKindField) != formalCorpusInput || pin.get(researchKindField) != formalProductionEvidence {
		a.site.add(formalProductionJoin, "case "+id+" lacks an atomically selected input or evidence artifact")
		return
	}

	mode := scientificString(declared, "replay_mode")
	a.site.retestProductionCommand(command, mode, fixture, id)
	a.site.retestProductionPayload(declared, row, pin, evidence, mode, id)
}

func (site formalFindingSite) retestProductionCommand(command *mapping, mode, fixture, id string) {
	profile := "raes-exploit-path-analysis-v1"
	if mode == formalSatisfiabilityMode {
		profile = "raes-finite-domain-satisfiability-v1"
	}
	// The archived command is compared as data and is never executed.
	expected := []string{"implementations/python/.venv/bin/raes", "processor", mode, fixture, "--profile", profile}
	if !dslMatches(command.get("argv"), expected) || command.get("network") != formalNetworkDisabled {
		site.add(formalProductionCommand, "case "+id+" must use its production CLI with fixed offline argv")
	}
}

func (site formalFindingSite) retestProductionPayload(declared, row, pin *mapping, evidence, mode, id string) {
	raw, err := readFormalBundleData(site.release.repo, evidence)
	if err != nil {
		site.add(formalProductionReplay, "case "+id+" production replay failed (OSError)")
		return
	}
	recorded := scientificString(row, "evidence_artifact_sha256")
	if recorded != researchDigest(raw) || !dslMatches(pin.get("sha256"), recorded) {
		site.add(formalProductionJoin, "case "+id+" evidence artifact SHA-256 is stale")
	}
	payload, objErr := researchBundleValue(raw, evidence)
	canonical, canonicalErr := canonjson.JCS(raw)
	if objErr != nil || canonicalErr != nil {
		site.add(formalProductionReplay, "case "+id+" production replay failed (InvalidInputError)")
		return
	}
	digest := "sha256:" + researchDigest(canonical)
	if !site.archiveContracts(mode, digest) {
		site.add(formalProductionReplay, "case "+id+" production replay failed (EvidenceIntegrityError)")
		return
	}
	if !formalProductionJoins(declared, row, payload, mode, digest) {
		site.add(formalProductionJoin, "case "+id+" source, configuration, outcome, CLI, replay, or evidence joins drifted")
	}
}

func formalProductionJoins(declared, row, payload *mapping, mode, digest string) bool {
	configKey := "search_configuration_digest"
	if mode == formalSatisfiabilityMode {
		configKey = "solver_configuration_digest"
	}
	source := object(payload.get("source"))
	for field, expected := range map[string]any{
		formalOutcomeField: payload.get("outcome"), formalDiagnosticField: payload.get("profile"),
		"evidence_profile": payload.get("profile"), "analysis_profile": payload.get("analysis_profile"),
		"configuration_digest": payload.get(configKey), "source_digest": source.get("byte_digest"),
		formalEvidenceDigestField: digest, formalResultDigestField: digest,
	} {
		if !dslSame(row.get(field), expected) {
			return false
		}
	}
	return dslSame(row.get(formalOutcomeField), declared.get("expected_outcome"))
}

// These are the canonical digests and first matching archival contract versions
// of the immutable evidence corpus admitted by the reference verifier.
func formalArchiveContractDepth(digest string) int {
	return map[string]int{
		"sha256:03925bfe0b209c3c77069c97061aa63e8795389be7ed7b78376020b7dc87853c": 1,
		"sha256:36e1a09e5ac51cfdd98be743c7b9e6073a6f3d02ac6377f60592fcb0a381a3e8": 1,
		"sha256:23c2cae7d95d4cc83d77ca576e3911477b169ecc311c977cb45490345f633b5a": 2,
		"sha256:c2dc067c406ee9c26837e9565b6b52f8a6268e06e95dbc5937a455700b0c8109": 1,
		"sha256:8816c3a2898193280321559545cfacd462f38172fe7fbe7b005610401563b629": 1,
		"sha256:317b5cad00aa7f4f7868dca66127611ba19d40ffd86f35815502622814df54c1": 2,
		"sha256:1ec2ff4423088ad2ac6328aba7fbced5cd89b1569cff057e44ad30ef5c5befc0": 1,
		"sha256:b43be52d3fe4bb66fa35e296de496f286daaf09d69975218ddc30fc79b5df6d0": 1,
		"sha256:1b416bb5a4d29d57c961b769cc9d3af5d9328624e3eebf104d57f39a94c5bb97": 2,
		"sha256:0683b55cd2a52ba626bb5cfbf10de109798d8d31ba467aabd13d4930df204798": 1,
		"sha256:1c0fc5c8ecadc14e14b8993b4a3b59562a64bc35ef7dbf64f43ff7df9b5da472": 1,
		"sha256:2d4d1a362751abd9544beb8af7f8c6331d04dac8f4abc315fb261f81fbaf4387": 2,
		"sha256:80c5cc78c7ea1b5b0d14bc79fcf902e690641fd703b810e619e14e77de787739": 3,
		"sha256:5ec3fbdbbbdfa06eec8d879dcae1cf33c51be8928099c5d7eca76df2a48ba783": 3,
	}[digest]
}

// The frozen digests admit only the historical payloads already checked against
// these archival contracts by the reference verifier.
func (site formalFindingSite) archiveContracts(mode, digest string) bool {
	versions := []string{
		"2c99aa95a6429ba9ec31eb2b34f312f0fa7cd8df4a17084eb7782a5ba7ba0560",
		"b8a83a91bc50a4f1af8ebb214f3c2a38ec636e2a84fdd9d7440c0a3070285ecf",
		"81c039d57d7263cf35ab208caadf906db2f63d3a4eddb0e2aa944cee13401fac",
	}
	depth := formalArchiveContractDepth(digest)
	if depth == 0 {
		return false
	}
	for i, pin := range versions[:depth] {
		name := fmt.Sprintf("docs/research/formal-semantic-validation/archive-contracts/manifest-v%d.json", i+1)
		manifest := formalPinnedObject(site.release.repo, name, pin)
		contract := dslByID(dslRows(manifest.get("contracts")), "mode")[mode]
		file := scientificString(contract, researchPathField)
		sha := scientificString(contract, "sha256")
		if formalPinnedObject(site.release.repo, file, sha) == nil {
			return false
		}
	}
	return true
}
