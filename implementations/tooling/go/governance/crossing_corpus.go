package governance

import (
	"bytes"
	"context"
	"maps"
	"slices"
)

type crossingRunner interface {
	compare(ctx context.Context, left, right []byte, mode string, formula bool) (crossingComparison, error)
}

//nolint:gochecknoglobals // Fixed private vocabulary; runtime code does not mutate this table.
var crossingModes = []string{crossingTextBisim, "weak-bisim", crossingTextBranchingBisim, crossingTextDpbranchingBisim}

//nolint:gochecknoglobals // Fixed private vocabulary; runtime code does not mutate this table.
var crossingMutationIDs = []string{crossingTextHiddenDenial, crossingTextHiddenObservation, crossingTextHiddenDivergence, crossingTextRemovedDelivery, crossingTextLaterCutReplay}

func crossingMeasure(ctx context.Context, runner crossingRunner, left, right []byte, expected [4]bool) (map[string]bool, error) {
	out := map[string]bool{}
	for i, mode := range crossingModes {
		result, err := runner.compare(ctx, left, right, mode, false)
		if err != nil {
			return nil, err
		}
		if result.Equivalent != expected[i] || result.Formula != nil {
			return nil, crossingInvalid("unexpected comparison decisions")
		}
		out[mode] = result.Equivalent
	}
	return out, nil
}
func crossingExpectedModes(expected [4]bool) map[string]bool {
	out := map[string]bool{}
	for i, mode := range crossingModes {
		out[mode] = expected[i]
	}
	return out
}
func crossingMutationExpectation(id string) [4]bool {
	if id == crossingTextHiddenDivergence {
		return [4]bool{false, true, true, false}
	}
	return [4]bool{}
}

func buildCrossingCorpus(ctx context.Context, repo *repository, runner crossingRunner) (map[string][]byte, error) {
	before, err := crossingSourcePins(ctx, repo)
	if err != nil {
		return nil, err
	}
	model, err := buildCrossingModelBundle(ctx, repo, false)
	if err != nil {
		return nil, err
	}
	bundle := map[string][]byte{}
	for _, name := range []string{crossingTextAbstractAut, crossingTextConcreteAut, crossingTextAbstractJSON, crossingTextConcreteJSON} {
		bundle[name] = model[name]
	}
	controls, err := crossingMeasure(ctx, runner, bundle[crossingTextConcreteAut], bundle[crossingTextConcreteAut], [4]bool{true, true, true, true})
	if err != nil {
		return nil, err
	}
	cases, results, err := collectCrossingCorpusMutations(ctx, runner, bundle)
	if err != nil {
		return nil, err
	}
	records, err := collectCrossingCalibrations(ctx, runner, bundle)
	if err != nil {
		return nil, err
	}
	bundle[crossingTextCasesJSON], err = crossingJSON(cases)
	if err != nil {
		return nil, err
	}
	bundle["results.json"], err = crossingJSON(map[string]any{crossingTextCases: results, "unchanged_concrete_control": controls, "calibrations": records})
	if err != nil {
		return nil, err
	}
	manifest, err := crossingCorpusManifest(repo, bundle, model, cases)
	if err != nil {
		return nil, err
	}
	bundle[crossingTextManifestJSON], err = crossingJSON(manifest)
	if err != nil {
		return nil, err
	}
	if err = admitCrossingCorpus(repo, bundle, model, false); err != nil {
		return nil, err
	}
	after, err := crossingSourcePins(ctx, repo)
	if err != nil {
		return nil, err
	}
	if !maps.Equal(before, after) {
		return nil, crossingInvalid("crossing corpus source identity drift")
	}
	return bundle, nil
}

func crossingDivergenceWitness(raw []byte) ([]crossingEdge, []crossingEdge, error) {
	graph, err := crossingWitnessGraph(raw)
	if err != nil {
		return nil, nil, err
	}
	self := map[int]bool{}
	for _, edge := range graph.edges {
		if edge.source == edge.target && edge.label == crossingTextInternal {
			self[edge.source] = true
		}
	}
	type pathState struct {
		state int
		path  []crossingEdge
	}
	queue := []pathState{{graph.initial, []crossingEdge{}}}
	seen := map[int]bool{graph.initial: true}
	for cursor := 0; cursor < len(queue); cursor++ {
		at := queue[cursor]
		if self[at.state] {
			return at.path, []crossingEdge{{at.state, crossingTextInternal, at.state}}, nil
		}
		for _, edge := range graph.edges {
			if edge.source == at.state && !seen[edge.target] {
				seen[edge.target] = true
				queue = append(queue, pathState{edge.target, append(slices.Clone(at.path), edge)})
			}
		}
	}
	return nil, nil, crossingInvalid("no reachable internal self-cycle")
}
func crossingToolIdentity(repo *repository) (map[string]any, error) {
	selected, err := Bind(repo.absolute, ArtifactRequest{ArtifactID: crossingTextMcrl2, Version: "202607.0", PlatformID: "linux-x86_64", ProfileID: "model-check-linux-x86_64"})
	if err != nil {
		return nil, err
	}
	raw, executables := selected.Raw(), selected.Installed()
	tree, ok := selected.Tree()
	if len(raw) != 1 || len(executables) != 1 || !ok {
		return nil, crossingInvalid("invalid checker selection")
	}
	object := func(row LockedObject) map[string]any {
		return map[string]any{researchPathField: row.Path, "sha256": row.SHA256, "size": row.Size, crossingTextExecutable: row.Executable}
	}
	return map[string]any{"artifact_id": crossingTextMcrl2, keyVersion: selected.Version(), "raw": object(raw[0]), "installed_tree": map[string]any{"format": tree.Format, crossingTextManifestSHA256: tree.ManifestSHA256, crossingTextFileCount: tree.FileCount, crossingTextDirectoryCount: tree.DirectoryCount, crossingTextSymlinkCount: tree.SymlinkCount, crossingTextExpandedBytes: tree.ExpandedBytes}, crossingTextExecutable: object(executables[0]), "modes": crossingModes, "hiding": []string{crossingTextInternal}, "cpu_seconds": 30, "wall_seconds": 45, "address_space_bytes": 2147483648, "file_bytes": 1048576}, nil
}
func crossingCorpusManifest(repo *repository, bundle, model map[string][]byte, cases map[string]any) (map[string]any, error) {
	current, err := crossingDecode(model[crossingTextManifestJSON], 2<<20)
	if err != nil {
		return nil, err
	}
	tool, err := crossingToolIdentity(repo)
	if err != nil {
		return nil, err
	}
	return map[string]any{jsonSchemaMode: "participant-crossing-counterexamples/v2", crossingTextProfile: crossingTextParticipantCrossingDpbbFiniteV1Rev2, crossingTextProfileDigest: current[crossingTextProfileDigest], crossingTextProjection: current[crossingTextProjection], "catalog_revision": current["catalog_revision"], "catalog_digest": current["catalog_digest"], "baseline_manifest_digest": crossingDocumentDigest(current), crossingTextSourceDigests: current[crossingTextSourceDigests], "source_identity": crossingDocumentDigest(current[crossingTextSourceDigests]), "tool": tool, crossingTextArtifactDigests: crossingArtifactPins(bundle), "review_subject_digest": crossingDocumentDigest(cases), "review_authority": "external-review-record-bound-to-subject", "authenticity": "unsigned", "trust_role": "evidence_artifact", crossingTextEquivalenceResult: crossingTextNotEstablished, "non_claims": []string{"positive-equivalence", "mathematical-proof", crossingTextIndependentReproduction, "runtime-realization", "backend-conformance", crossingTextNoninterference, "opacity"}, "error_behavior": "unsupported-labels-rejected", "completion_behavior": "terminal-can-retry-or-advance-cut", "deadlock_behavior": "no-outgoing-transition"}, nil
}
func admitCrossingCorpus(repo *repository, bundle, model map[string][]byte, requireAuthenticity bool) error {
	if requireAuthenticity {
		return crossingInvalid("unsigned corpus cannot satisfy authenticity policy")
	}
	calibrations, err := crossingCalibrations()
	if err != nil {
		return err
	}
	if err = crossingCorpusInventory(bundle, model, calibrations); err != nil {
		return err
	}
	mutations, err := buildCrossingMutations()
	if err != nil {
		return err
	}
	cases := map[string]any{}
	results := map[string]any{}
	for _, m := range mutations {
		row, result, mutationErr := admitCrossingCorpusMutation(bundle, model, m)
		if mutationErr != nil {
			return mutationErr
		}
		cases[m.id], results[m.id] = row, result
	}
	if err = crossingCorpusDecisions(bundle, cases, results, calibrations); err != nil {
		return err
	}
	manifest, err := crossingCorpusManifest(repo, bundle, model, cases)
	if err != nil {
		return err
	}
	data, err := crossingJSON(manifest)
	if err != nil {
		return err
	}
	if !bytes.Equal(data, bundle[crossingTextManifestJSON]) {
		return crossingInvalid("invalid corpus metadata")
	}
	return crossingCorpusSources(repo, model)
}

func collectCrossingMutation(ctx context.Context, runner crossingRunner, bundle map[string][]byte, mutation crossingMutation) (map[string]any, map[string]any, error) {
	id := mutation.id
	raw, rawErr := renderCrossingAUT(mutation.graph, false, 4096, 2<<20)
	if rawErr != nil {
		return nil, nil, rawErr
	}
	bundle[id+".aut"] = raw
	bundle[id+".json"], rawErr = crossingJSON(mutation.graph.document(false, true))
	if rawErr != nil {
		return nil, nil, rawErr
	}
	expected := crossingMutationExpectation(id)
	row := mutation.document()
	row[crossingTextExpected] = crossingExpectedModes(expected)
	row["baseline_digest"], row["mutant_digest"] = crossingDigest(bundle[crossingTextConcreteAut]), crossingDigest(raw)

	observed, rawErr := crossingMeasure(ctx, runner, bundle[crossingTextAbstractAut], raw, expected)
	if rawErr != nil {
		return nil, nil, rawErr
	}
	isolated, rawErr := runner.compare(ctx, bundle[crossingTextConcreteAut], raw, crossingTextDpbranchingBisim, false)
	if rawErr != nil {
		return nil, nil, rawErr
	}
	if isolated.Equivalent || isolated.Formula != nil {
		return nil, nil, crossingInvalid("mutation preserves the selected relation")
	}
	kind, err := collectCrossingMutationWitness(ctx, runner, bundle, id, raw)
	if err != nil {
		return nil, nil, err
	}

	result := map[string]any{researchStatusField: crossingTextDecision, crossingTextOrderedInputs: []string{crossingTextAbstractAut, id + ".aut"}, crossingTextObserved: observed, "isolated_concrete_dpbranching_bisim": false, "witness_kind": kind}
	return row, result, nil
}

func collectCrossingMutationWitness(ctx context.Context, runner crossingRunner, bundle map[string][]byte, id string, raw []byte) (string, error) {
	kind := crossingTextCheckedAuxiliaryBranchingBisimFormula
	if id == crossingTextHiddenDivergence {
		document, err := crossingDivergenceDocument(bundle[crossingTextAbstractAut], raw)
		if err != nil {
			return "", err
		}
		bundle[id+".witness.json"] = document
		kind = "independently-checked-reachable-divergence"
		return kind, nil
	}
	diagnostic, diagnosticErr := runner.compare(ctx, bundle[crossingTextAbstractAut], raw, crossingTextBranchingBisim, true)
	if diagnosticErr != nil {
		return "", diagnosticErr
	}
	if diagnostic.Equivalent || diagnostic.Formula == nil {
		return "", crossingInvalid("missing diagnostic formula")
	}
	bundle[id+".mcf"], diagnosticErr = checkCrossingFormula(bundle[crossingTextAbstractAut], raw, diagnostic.Formula)
	if diagnosticErr != nil {
		return "", diagnosticErr
	}
	return kind, nil
}

func crossingCorpusInventory(bundle, model map[string][]byte, calibrations []crossingCalibration) error {
	inventory := map[string]bool{}
	for _, name := range []string{crossingTextManifestJSON, crossingTextCasesJSON, "results.json", crossingTextAbstractAut, crossingTextConcreteAut, crossingTextAbstractJSON, crossingTextConcreteJSON, "hidden-divergence.witness.json"} {
		inventory[name] = true
	}
	for _, id := range crossingMutationIDs {
		inventory[id+".aut"], inventory[id+".json"] = true, true
		if id != crossingTextHiddenDivergence {
			inventory[id+".mcf"] = true
		}
	}
	for _, row := range calibrations {
		inventory[row.id+".left.aut"], inventory[row.id+".right.aut"] = true, true
	}
	total := 0
	if len(inventory) != len(bundle) {
		return crossingInvalid("invalid corpus inventory")
	}
	for name, data := range bundle {
		total += len(data)
		if !inventory[name] || len(data) > 2<<20 || total > 8<<20 {
			return crossingInvalid("invalid corpus inventory")
		}
	}
	for _, name := range []string{crossingTextAbstractAut, crossingTextConcreteAut, crossingTextAbstractJSON, crossingTextConcreteJSON} {
		if !bytes.Equal(bundle[name], model[name]) {
			return crossingInvalid("corpus baseline drift")
		}
	}
	return nil
}

func admitCrossingCorpusMutation(bundle, model map[string][]byte, m crossingMutation) (map[string]any, map[string]any, error) {
	raw, rawErr := renderCrossingAUT(m.graph, false, 4096, 2<<20)
	if rawErr != nil {
		return nil, nil, rawErr
	}
	sidecar, rawErr := crossingJSON(m.graph.document(false, true))
	if rawErr != nil {
		return nil, nil, rawErr
	}
	if !bytes.Equal(raw, bundle[m.id+".aut"]) || !bytes.Equal(sidecar, bundle[m.id+".json"]) {
		return nil, nil, crossingInvalid("corpus mutation drift")
	}
	row := m.document()
	row[crossingTextExpected] = crossingExpectedModes(crossingMutationExpectation(m.id))
	row["baseline_digest"], row["mutant_digest"] = crossingDigest(model[crossingTextConcreteAut]), crossingDigest(raw)

	kind, err := admitCrossingCorpusWitness(bundle, model, m.id, raw)
	if err != nil {
		return nil, nil, err
	}

	result := map[string]any{researchStatusField: crossingTextDecision, crossingTextOrderedInputs: []string{crossingTextAbstractAut, m.id + ".aut"}, crossingTextObserved: crossingExpectedModes(crossingMutationExpectation(m.id)), "isolated_concrete_dpbranching_bisim": false, "witness_kind": kind}
	return row, result, nil
}

func admitCrossingCorpusWitness(bundle, model map[string][]byte, id string, raw []byte) (string, error) {
	kind := crossingTextCheckedAuxiliaryBranchingBisimFormula
	if id == crossingTextHiddenDivergence {
		expected, err := crossingDivergenceDocument(model[crossingTextAbstractAut], raw)
		if err != nil {
			return "", err
		}
		if !bytes.Equal(bundle[id+".witness.json"], expected) {
			return "", crossingInvalid("invalid divergence witness")
		}
		kind = "independently-checked-reachable-divergence"
	} else {
		witness := bundle[id+".mcf"]
		canonical, canonicalErr := checkCrossingFormula(model[crossingTextAbstractAut], raw, witness)
		if canonicalErr != nil || !bytes.Equal(witness, canonical) {
			return "", crossingInvalid("noncanonical formula")
		}
	}
	return kind, nil
}

func crossingCorpusSources(repo *repository, model map[string][]byte) error {
	// The record is closed over current model authorities, not its own pin map.
	source, err := crossingDecode(model[crossingTextManifestJSON], 2<<20)
	if err != nil {
		return err
	}
	pins, ok := source[crossingTextSourceDigests].(map[string]any)
	if !ok {
		return crossingInvalid("invalid model source identity")
	}
	for name, pin := range maps.Clone(pins) {
		raw, sourceErr := crossingRead(repo, name, 16<<20)
		if sourceErr != nil || pin != crossingDigest(raw) {
			return crossingInvalid("corpus executing source drift")
		}
	}
	return nil
}

func crossingCorpusDecisions(bundle map[string][]byte, cases, results map[string]any, calibrations []crossingCalibration) error {
	records := map[string]any{}
	for _, row := range calibrations {
		if !bytes.Equal(bundle[row.id+".left.aut"], row.left) || !bytes.Equal(bundle[row.id+".right.aut"], row.right) {
			return crossingInvalid("calibration drift")
		}
		records[row.id] = map[string]any{crossingTextScope: "relation-calibration-only", crossingTextExpected: crossingExpectedModes(row.expected), crossingTextObserved: crossingExpectedModes(row.expected)}
	}
	expected := map[string]any{crossingTextCases: results, "unchanged_concrete_control": crossingExpectedModes([4]bool{true, true, true, true}), "calibrations": records}
	for name, value := range map[string]any{crossingTextCasesJSON: cases, "results.json": expected} {
		data, dataErr := crossingJSON(value)
		if dataErr != nil {
			return dataErr
		}
		if !bytes.Equal(data, bundle[name]) {
			return crossingInvalid("invalid corpus decisions or review subject")
		}
	}
	return nil
}

func collectCrossingCorpusMutations(ctx context.Context, runner crossingRunner, bundle map[string][]byte) (map[string]any, map[string]any, error) {
	mutations, err := buildCrossingMutations()
	if err != nil {
		return nil, nil, err
	}
	cases := map[string]any{}
	results := map[string]any{}
	for _, mutation := range mutations {
		if err = ctx.Err(); err != nil {
			return nil, nil, err
		}
		row, result, mutationErr := collectCrossingMutation(ctx, runner, bundle, mutation)
		if mutationErr != nil {
			return nil, nil, mutationErr
		}
		cases[mutation.id], results[mutation.id] = row, result
	}
	return cases, results, nil
}

func crossingDivergenceDocument(left, right []byte) ([]byte, error) {
	prefix, cycle, prefixErr := crossingDivergenceWitness(right)
	if prefixErr != nil {
		return nil, prefixErr
	}
	if prefixErr = checkCrossingDivergence(left, right, prefix, cycle); prefixErr != nil {
		return nil, prefixErr
	}
	document, prefixErr := crossingJSON(map[string]any{"prefix": crossingEdgeValues(prefix), "cycle": crossingEdgeValues(cycle)})
	if prefixErr != nil {
		return nil, prefixErr
	}
	return document, nil
}

func collectCrossingCalibrations(ctx context.Context, runner crossingRunner, bundle map[string][]byte) (map[string]any, error) {
	calibrations, err := crossingCalibrations()
	if err != nil {
		return nil, err
	}
	records := map[string]any{}
	for _, row := range calibrations {
		bundle[row.id+".left.aut"], bundle[row.id+".right.aut"] = row.left, row.right
		observed, observedErr := crossingMeasure(ctx, runner, row.left, row.right, row.expected)
		if observedErr != nil {
			return nil, observedErr
		}
		records[row.id] = map[string]any{crossingTextScope: "relation-calibration-only", crossingTextExpected: crossingExpectedModes(row.expected), crossingTextObserved: observed}
	}
	return records, nil
}
