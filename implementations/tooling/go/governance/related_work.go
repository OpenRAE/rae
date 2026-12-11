package governance

import (
	"context"
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strings"
)

const (
	relatedWorkTool           = "related-work-comparison"
	relatedWorkMode           = "render-publication"
	relatedWorkProtocol       = "docs/research/related-work-comparison/protocol-v1.json"
	relatedWorkSnapshot       = "docs/research/related-work-comparison/extraction-snapshot-2026-07-13.json"
	relatedWorkAnalysis       = "docs/research/related-work-comparison/analysis-v1.json"
	relatedWorkPublication    = "docs/explain/sdl/related-work-comparison.md"
	relatedWorkRAES           = "a" + "ces"
	relatedWorkProtocolFields = "protocol_id revision registered_at title purpose inclusion_criteria exclusion_criteria scope_strata systems axes cases analysis_rules amendment_log"
	relatedWorkSnapshotFields = "snapshot_id protocol_revision frozen_at assessor review_status limitations sources observations task_observations"
)

type relatedWorkBundle struct {
	repo                         *repository
	protocol, snapshot, analysis *mapping
	findings                     []Finding
	strata, systems, axes, cases map[string]bool
	systemByID, sourceByID       map[string]*mapping
	scores                       map[relatedWorkPair]*big.Int
}

type relatedWorkPair struct{ first, second string }

func checkRelatedWork(ctx context.Context, repo *repository, request ResearchRequest) (Report, error) {
	documents := make([]*mapping, 0, 3)
	for _, name := range []string{relatedWorkProtocol, relatedWorkSnapshot, relatedWorkAnalysis} {
		value, err := researchBundleObject(repo, name)
		if err != nil {
			return finish([]Finding{finding("related-work-bundle-invalid", err.Error(), "")}), nil
		}
		documents = append(documents, value)
	}
	bundle := relatedWorkBundle{
		repo: repo, protocol: documents[0], snapshot: documents[1], analysis: documents[2],
	}
	if request.Mode == relatedWorkMode {
		text, err := bundle.render()
		if err != nil {
			return Report{}, err
		}
		return Report{Text: text}, ctx.Err()
	}
	if err := bundle.validate(); err != nil {
		return Report{}, err
	}
	return finish(bundle.findings), ctx.Err()
}

func (b *relatedWorkBundle) add(path, rule, message string) {
	b.findings = append(b.findings, finding("related-work-"+rule, message, path))
}

func (b *relatedWorkBundle) shape(value any, fields, path, rule, label string) bool {
	if message := researchShape(value, fields, label); message != "" {
		b.add(path, rule, message)
		return false
	}
	return true
}

func (b *relatedWorkBundle) list(value any, limit int, path, rule, label string) []any {
	rows, ok := value.([]any)
	switch {
	case !ok:
		b.add(path, rule, label+" must be a list")
	case len(rows) > limit:
		b.add(path, rule, fmt.Sprintf("%s exceeds the %d-entry limit", label, limit))
	default:
		return rows
	}
	return nil
}

func (b *relatedWorkBundle) ids(rows []any, field, label string) map[string]bool {
	ids, duplicates := map[string]bool{}, map[string]bool{}
	for _, raw := range rows {
		row := object(raw)
		if row == nil {
			continue
		}
		value := row.get(field)
		if !researchHasID(value) {
			b.add(relatedWorkProtocol, "protocol-id", label+" has invalid "+field+" "+pythonRepr(value))
			continue
		}
		id, _ := value.(string)
		if ids[id] {
			duplicates[id] = true
		}
		ids[id] = true
	}
	if len(duplicates) > 0 {
		b.add(relatedWorkProtocol, "protocol-id", "duplicate "+label+" ids: "+pythonRepr(slices.Sorted(maps.Keys(duplicates))))
	}
	return ids
}

func (b *relatedWorkBundle) validate() error {
	if !b.shape(b.protocol, relatedWorkProtocolFields, relatedWorkProtocol, researchProtocolShapeRule, researchProtocolField) {
		return nil
	}
	b.validateProtocol()
	if !b.shape(b.snapshot, relatedWorkSnapshotFields, relatedWorkSnapshot, researchSnapshotShapeRule, "snapshot") {
		return nil
	}
	if !relatedWorkEqual(b.snapshot.get("protocol_revision"), b.protocol.get("revision")) {
		b.add(relatedWorkSnapshot, "snapshot-join", "snapshot protocol revision mismatch")
	}
	sources := b.list(b.snapshot.get(researchSourcesField), 512, relatedWorkSnapshot, researchSnapshotShapeRule, researchSourcesField)
	observations := b.list(b.snapshot.get(researchObservationsField), 4096, relatedWorkSnapshot, researchSnapshotShapeRule, researchObservationsField)
	tasks := b.list(b.snapshot.get("task_observations"), 4096, relatedWorkSnapshot, researchSnapshotShapeRule, "task_observations")
	b.validateSources(sources)
	b.validateObservations(observations)
	b.validateTasks(tasks)
	b.validateAnalysis()
	// The publication is checked against what the frozen records actually say.
	text, err := b.render()
	var prose string
	if path, exists := researchRegularPath(b.repo, relatedWorkPublication); exists {
		var readErr error
		prose, readErr = researchText(b.repo, path)
		if readErr != nil {
			return readErr
		}
	}
	if err != nil || !strings.Contains(prose, text) {
		b.add(relatedWorkPublication, "publication-drift", "reader-facing matrix and conclusions do not match the frozen bundle")
	}
	return nil
}

func (b *relatedWorkBundle) validateProtocol() {
	const shape = researchProtocolShapeRule
	strata := b.list(b.protocol.get("scope_strata"), 32, relatedWorkProtocol, shape, "scope_strata")
	systems := b.list(b.protocol.get("systems"), 32, relatedWorkProtocol, shape, "systems")
	axes := b.list(b.protocol.get("axes"), 32, relatedWorkProtocol, shape, "axes")
	cases := b.list(b.protocol.get("cases"), 64, relatedWorkProtocol, shape, "cases")
	b.strata = b.ids(strata, "stratum_id", "scope stratum")
	b.systems = b.ids(systems, "system_id", "system")
	b.axes = b.ids(axes, "axis_id", "axis")
	b.cases = b.ids(cases, "case_id", "case")
	expected := strings.Fields("composition-versioning concrete-syntax-soundness experiment-design expressive-breadth formal-analyzability governance-community implementation-maturity interoperability participant-modeling provenance-evidence semantic-precision usability")
	if actual := slices.Sorted(maps.Keys(b.axes)); !slices.Equal(expected, actual) {
		b.add(relatedWorkProtocol, "axis-set", "protocol axes must exactly match "+pythonRepr(expected)+researchActualValueSeparator+pythonRepr(actual))
	}
	for i, row := range strata {
		b.shape(row, "stratum_id label description", relatedWorkProtocol, shape, relatedWorkIndex("scope_strata", i))
	}
	b.validateSystems(systems)
	for i, row := range axes {
		if b.shape(row, "axis_id label construct direction rubric", relatedWorkProtocol, shape, relatedWorkIndex("axes", i)) {
			axis := object(row)
			if axis.get("direction") != "higher-is-stronger-evidence" || !researchFields(object(axis.get("rubric")), "0 1 2 3") {
				b.add(relatedWorkProtocol, "axis-rubric", pythonStr(axis.get("axis_id"))+": invalid ordinal rubric")
			}
		}
	}
	kinds := map[string]bool{}
	for i, row := range cases {
		label := relatedWorkIndex("cases", i)
		if b.shape(row, "case_id kind title authored_requirement unit_of_observation applicability_rule permitted_assistance inputs expected_artifact criteria", relatedWorkProtocol, shape, label) {
			record := object(row)
			kinds[scientificString(record, researchKindField)] = true
			b.shape(record.get("criteria"), "success partial failure", relatedWorkProtocol, shape, label+".criteria")
		}
	}
	if !kinds["authoring-task"] || !kinds["negative-case"] {
		b.add(relatedWorkProtocol, "case-coverage", "protocol requires representative authoring tasks and negative cases")
	}
	b.shape(b.protocol.get("analysis_rules"), "primary_result pareto_scope missing_handling weighting_policy reversal_policy quality_claim_policy claim_evidence_policy", relatedWorkProtocol, shape, "analysis_rules")
	if _, ok := b.protocol.get("amendment_log").([]any); !ok {
		b.add(relatedWorkProtocol, shape, "amendment_log must be a list")
	}
}

func (b *relatedWorkBundle) validateSystems(rows []any) {
	b.systemByID = map[string]*mapping{}
	for i, row := range rows {
		if !b.shape(row, "system_id name version_label scope_stratum inclusion_rationale exclusion_rationale", relatedWorkProtocol, researchProtocolShapeRule, relatedWorkIndex("systems", i)) {
			continue
		}
		system := object(row)
		id := scientificString(system, "system_id")
		b.systemByID[id] = system
		if !b.strata[scientificString(system, "scope_stratum")] {
			b.add(relatedWorkProtocol, "system-stratum", id+": unknown scope stratum")
		}
		name, valid := system.get("name").(string)
		if !valid || strings.ContainsRune(name, '/') || strings.HasSuffix(name, "*") {
			b.add(relatedWorkProtocol, "composite-system", id+": system identities must not be composite")
		}
	}
}

func relatedWorkIndex(label string, i int) string {
	return fmt.Sprintf("%s[%d]", label, i)
}
