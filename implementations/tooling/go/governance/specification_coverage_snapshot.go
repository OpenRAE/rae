package governance

import (
	"fmt"
	"maps"
	"strings"
)

func (b *specificationBundle) validateSnapshot() {
	const rule = researchSnapshotShapeRule
	site := specificationSite{b, b.snapshotPath}
	fields := specificationSnapshotKeys
	if b.snapshot.has("source_state") {
		fields = strings.Replace(fields, dslHistoricalRevision, "raes_revision source_state baseline", 1)
	}
	if !site.shape(b.snapshot, fields, rule, researchSnapshotField) {
		return
	}
	site.snapshotHeader()
	site.surfacePins()
	artifacts, paths := site.archiveArtifacts()
	for _, raw := range dslRows(b.protocol.get("carriers")) {
		row := object(raw)
		if row.get("artifact_id") != nil && !artifacts[scientificString(row, "artifact_id")] {
			site.add("carriers", "carrier artifact is absent from snapshot")
			break
		}
	}
	site.conceptResults(paths)
}

func (site specificationSite) snapshotHeader() {
	const rule = "snapshot-join"
	b := site.bundle
	if !dslSame(b.snapshot.get("protocol_revision"), b.protocol.get("revision")) {
		site.add(rule, "snapshot protocol revision is stale")
	}
	digest := scientificString(b.manifest, "protocol_sha256")
	if b.protocolPath != specificationCoverageProtocol {
		raw, err := researchReadPinnedArtifact(b.repo, specificationCoverageProtocol, researchBundleMaxBytes)
		if err != nil {
			digest = ""
		} else {
			digest = researchDigest(raw)
		}
	}
	if digest == "" || b.snapshot.get("protocol_sha256") != digest {
		site.add(rule, "snapshot protocol digest is stale")
	}
	if b.snapshot.get("execution_status") != researchExecutionComplete {
		site.add("snapshot-status", "execution snapshot must be complete")
	}
	revisionField := dslHistoricalRevision
	if b.snapshot.has("source_state") {
		revisionField = "raes_revision"
	}
	if !relatedWorkGitRevision.MatchString(scientificString(b.snapshot, revisionField)) {
		site.add(researchSnapshotShapeRule, "historical revision is invalid")
	}
}

func (site specificationSite) conceptResults(paths map[string]bool) {
	const rule = "concept-results"
	b := site.bundle
	rows := site.list(b.snapshot.get("concept_results"), rule, "concept_results")
	ids := site.recordIDs(rows, "concept_id", rule, "concept_results")
	if !maps.Equal(ids, b.ids["concepts"]) {
		site.add(rule, "concept results must join every protocol concept exactly once")
	}
	for i, raw := range rows {
		label := dslIndex("concept_results", i)
		if !site.shape(raw, specificationConceptResultKeys, rule, label) {
			continue
		}
		row := object(raw)
		if concept := b.catalogs["concepts"][scientificString(row, "concept_id")]; concept != nil {
			site.resultClassification(row, concept)
			site.resultStages(row, concept, label, paths)
			site.backendOccurrences(row, label)
		}
	}
}

func (site specificationSite) resultClassification(row, concept *mapping) {
	id := pythonRepr(row.get("concept_id"))
	classification := row.get("classification")
	if !dslOptions(classification, specificationExpectedClassifications) {
		site.add("classifications", "result classification is invalid")
	}
	if !dslSame(classification, concept.get("expected_classification")) {
		site.add("classification-boundary", id+" observed classification differs from the preregistered boundary")
	}
	if dslOptions(classification, "directly-expressible profile-or-manifest-constraint") && !strings.HasPrefix(scientificString(row, "typed_pointer"), "/") {
		site.add("typed-evidence", id+" claims typed coverage without a typed pointer")
	}
	if classification == researchMissing && row.get("typed_pointer") != nil {
		site.add("typed-evidence", "missing concept has a typed pointer")
	}
}

func (site specificationSite) resultStages(row, concept *mapping, label string, paths map[string]bool) {
	const rule = "stage-coverage"
	id := pythonRepr(row.get("concept_id"))
	label += ".stage_results"
	stages := site.list(row.get("stage_results"), rule, label)
	declared := map[string]bool{}
	invalid := false
	for i, raw := range stages {
		if !site.shape(raw, specificationStageResultKeys, rule, dslIndex(label, i)) {
			continue
		}
		stage := object(raw)
		stageID, typed := stage.get("stage_id").(string)
		invalid = invalid || !typed || declared[stageID]
		declared[stageID] = true
		site.resultStage(stage, concept, row.get("classification"), id, paths)
	}
	if invalid || !maps.Equal(declared, dslValueSet(concept, researchArtifactStageIDs)) {
		site.add(rule, id+" does not have rectangular preregistered stage coverage")
	}
}

func (site specificationSite) resultStage(stage, concept *mapping, classification any, id string, paths map[string]bool) {
	const rule = "stage-coverage"
	rules := object(site.bundle.protocol.get("execution_rules"))
	outcome := stage.get("outcome")
	if !dslValueSet(rules, "stage_outcomes")[scientificString(stage, "outcome")] {
		site.add(rule, "stage outcome is invalid")
	}
	if !dslValueSet(rules, "validation_strength_values")[scientificString(stage, "validation_strength")] {
		site.add(rule, "validation strength is invalid")
	}
	if !paths[scientificString(stage, "artifact_path")] {
		site.add("artifact-path", "stage result for "+id+" references an unknown artifact")
	}
	stageID := pythonRepr(stage.get("stage_id"))
	if dslOptions(classification, "directly-expressible profile-or-manifest-constraint") && outcome != researchPassed {
		site.add(rule, "typed concept "+id+" has non-passing stage "+stageID)
	}
	if classification == researchMissing && !dslOptions(outcome, "unsupported not_run") {
		site.add(rule, "missing concept outcome is dishonest")
	}
	if concept.get("load_bearing") == true && outcome != researchPassed {
		site.add("load-bearing-stages", "load-bearing concept "+id+" has non-passing stage "+stageID)
	}
}

func (site specificationSite) backendOccurrences(row *mapping, label string) {
	const rule = "backend-leakage"
	rows := site.list(row.get("backend_vocabulary_occurrences"), rule, label+".backend_vocabulary_occurrences")
	for i, raw := range rows {
		if !site.shape(raw, specificationBackendOccurrenceKeys, rule, fmt.Sprintf("backend occurrence %d", i)) {
			continue
		}
		occurrence := object(raw)
		if occurrence.get("allowed") != true || row.get("classification") == specificationDirectClassification {
			site.add(rule, pythonRepr(row.get("concept_id"))+" contains unallowed backend vocabulary")
		}
		path, typed := occurrence.get("artifact_path").(string)
		if typed && !strings.HasPrefix(path, "source:") && !dslSafePath(site.bundle.repo, path) {
			site.add("artifact-path", "backend occurrence path is unsafe")
		}
	}
}
