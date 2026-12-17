package main

import (
	"bytes"
	"context"
	"maps"
	"os"
)

type nativeDecision struct {
	Equivalent *bool  `json:"equivalent"`
	Formula    []byte `json:"formula"`
}
type comparisonJob struct {
	ID, Left, Right, Mode string
	Formula, Expected     bool
}

func comparisonJobs(negative bool) []comparisonJob {
	jobs := []comparisonJob{}
	for _, mode := range modes() {
		jobs = append(jobs, comparisonJob{"control." + mode, termConcreteAut, termConcreteAut, mode, false, true})
	}
	for _, id := range caseIDs() {
		expected := expectedModes(id)
		for _, mode := range modes() {
			jobs = append(jobs, comparisonJob{id + "." + mode, termAbstractAut, id + termAut, mode, false, expected[mode]})
		}
		jobs = append(jobs, comparisonJob{id + ".isolated", termConcreteAut, id + termAut, termDpbranchingBisim, false, false})
		if id != termHiddenDivergence {
			jobs = append(jobs, comparisonJob{id + ".diagnostic", termAbstractAut, id + termAut, termBranchingBisim, true, false})
		}
	}
	for _, c := range calibrations() {
		for index, mode := range modes() {
			jobs = append(jobs, comparisonJob{c.ID + "." + mode, c.ID + ".left.aut", c.ID + ".right.aut", mode, false, c.Expected[index]})
		}
	}
	jobs = append(jobs, comparisonJob{termBaseline, termAbstractAut, termConcreteAut, termDpbranchingBisim, false, true})
	if negative {
		jobs = append(jobs, comparisonJob{"baseline.diagnostic", termAbstractAut, termConcreteAut, termBranchingBisim, true, false})
	}
	return jobs
}

func checkDecisions(files map[string][]byte, decisions map[string]nativeDecision) (bool, error) {
	baseline, ok := decisions[termBaseline]
	if !ok || baseline.Equivalent == nil {
		return false, invalid("invalid machine-check decision")
	}
	negative := !*baseline.Equivalent
	jobs := comparisonJobs(negative)
	if len(decisions) != len(jobs) {
		return false, invalid(errorInvalidComparisonInventory)
	}
	for _, job := range jobs {
		if err := checkDecision(files, decisions, job); err != nil {
			return false, err
		}
	}
	return !negative, nil
}

func admitMachine(ctx context.Context, root *os.Root, inputs map[string][]byte, decisions map[string]nativeDecision, authenticity bool) (map[string][]byte, map[string][]byte, error) {
	if authenticity {
		return nil, nil, invalid("unsigned result cannot satisfy authenticity policy")
	}
	expected, err := generateBundle(ctx, root, false)
	if err != nil {
		return nil, nil, err
	}
	if err = checkMachineInputs(expected, inputs); err != nil {
		return nil, nil, err
	}
	working := maps.Clone(inputs)
	equivalent, err := checkDecisions(working, decisions)
	if err != nil {
		return nil, nil, err
	}
	corpus, err := corpusBundle(root, inputs, working)
	if err != nil {
		return nil, nil, err
	}
	machine, err := machineArtifacts(root, inputs, working, corpus, equivalent)
	if err != nil {
		return nil, nil, err
	}
	model, err := decodeObject(inputs[termManifestJSON], 2<<20)
	if err != nil {
		return nil, nil, err
	}
	corpusManifest, err := decodeObject(corpus[termManifestJSON], 2<<20)
	if err != nil {
		return nil, nil, err
	}
	pins, err := sourcePins(root)
	if err != nil {
		return nil, nil, err
	}
	identity, err := jsonDigest(pins)
	if err != nil {
		return nil, nil, err
	}
	baseDigest, err := jsonDigest(model)
	if err != nil {
		return nil, nil, err
	}
	manifest := map[string]any{termSchema: "participant-crossing-machine-check/v2", termSourceDigests: pins, "source_identity": identity, "model_manifest_digest": digest(inputs[termManifestJSON]), "baseline_model_manifest_digest": baseDigest, "corpus_manifest_digest": digest(corpus[termManifestJSON]), "mutation_review_subject_digest": corpusManifest["review_subject_digest"], termTool: corpusManifest[termTool], "verification": map[string]any{"mode": termDpbranchingBisim, termTau: []string{termInternal}, "arguments": []string{"--equivalence=dpbranching-bisim", "--tau=internal", "--in1=aut", "--in2=aut"}, "ordered_inputs": []string{termAbstractAut, termConcreteAut}, "native_argv": []string{"/opt/mcrl2/usr/bin/ltscompare", "--equivalence=dpbranching-bisim", "--tau=internal", "--in1=aut", "--in2=aut", "/input/left.aut", "/input/right.aut"}, "offline": true, "shell": false, "max_comparisons": 47, "producer_wall_seconds": 2160}, termArtifactDigests: artifactPins(machine), "authenticity": "unsigned", "trust_role": "evidence_artifact"}
	machine[termManifestJSON], err = encoded(manifest)
	if err != nil {
		return nil, nil, err
	}
	if err = boundedBundle(machine, 2<<20, 8<<20); err != nil {
		return nil, nil, err
	}
	return machine, corpus, nil
}

func corpusBundle(root *os.Root, inputs, working map[string][]byte) (map[string][]byte, error) {
	corpus := maps.Clone(inputs)
	delete(corpus, termManifestJSON)
	results := map[string]any{}
	controls := map[string]bool{}
	for _, mode := range modes() {
		controls[mode] = true
	}
	for _, id := range caseIDs() {
		row, caseErr := corpusCase(inputs, working, corpus, id)
		if caseErr != nil {
			return nil, caseErr
		}
		results[id] = row
	}
	calibrationRows := calibrationResults()
	var err error
	corpus["results.json"], err = encoded(map[string]any{"cases": results, "unchanged_concrete_control": controls, "calibrations": calibrationRows})
	if err != nil {
		return nil, err
	}
	cases, err := decodeObject(inputs[termCasesJSON], 2<<20)
	if err != nil {
		return nil, err
	}
	model, err := decodeObject(inputs[termManifestJSON], 2<<20)
	if err != nil {
		return nil, err
	}
	pins, err := sourcePins(root)
	if err != nil {
		return nil, err
	}
	identity, err := jsonDigest(pins)
	if err != nil {
		return nil, err
	}
	baseDigest, err := jsonDigest(model)
	if err != nil {
		return nil, err
	}
	reviewDigest, err := jsonDigest(cases)
	if err != nil {
		return nil, err
	}
	tool, err := toolIdentity(root.Name())
	if err != nil {
		return nil, err
	}
	manifest := map[string]any{termSchema: "participant-crossing-counterexamples/v2", termProfile: "participant-crossing-dpbb-finite-v1@rev2", termProfileDigest: model[termProfileDigest], termProjection: model[termProjection], termCatalogRevision: model[termCatalogRevision], termCatalogDigest: model[termCatalogDigest], "baseline_manifest_digest": baseDigest, termSourceDigests: pins, "source_identity": identity, termTool: tool, termArtifactDigests: artifactPins(corpus), "review_subject_digest": reviewDigest, "review_authority": "external-review-record-bound-to-subject", "authenticity": "unsigned", "trust_role": "evidence_artifact", termEquivalenceResult: termNotEstablished, "non_claims": []string{"positive-equivalence", "mathematical-proof", termIndependentReproduction, "runtime-realization", "backend-conformance", "noninterference", "opacity"}, "error_behavior": "unsupported-labels-rejected", "completion_behavior": "terminal-can-retry-or-advance-cut", "deadlock_behavior": "no-outgoing-transition"}
	corpus[termManifestJSON], err = encoded(manifest)
	if err != nil {
		return nil, err
	}
	if err = boundedBundle(corpus, 2<<20, 8<<20); err != nil {
		return nil, err
	}
	return corpus, nil
}

func nonclaims() []string {
	return []string{"unbounded-proof", "proof-certificate", termIndependentReproduction, "runtime-realization", "backend-conformance", "noninterference", "opacity", "other-profiles-carriers-orders-times-probabilities-concurrency-controllers-policy-cuts-backends"}
}

func checkDecision(files map[string][]byte, decisions map[string]nativeDecision, job comparisonJob) error {
	decision, ok := decisions[job.ID]
	if !ok || decision.Equivalent == nil {
		return invalid("missing comparison decision")
	}
	if job.ID != termBaseline && *decision.Equivalent != job.Expected {
		return invalid("unexpected comparison decisions")
	}
	if job.Formula {
		if *decision.Equivalent || len(decision.Formula) == 0 {
			return invalid("missing diagnostic formula")
		}
		witness, err := checkFormula(files[job.Left], files[job.Right], decision.Formula)
		if err != nil {
			return err
		}
		files[job.ID+".mcf"] = witness
	} else if decision.Formula != nil {
		return invalid("unexpected checker output")
	}
	return nil
}

func checkMachineInputs(expected, inputs map[string][]byte) error {
	if len(expected) != len(inputs) {
		return invalid("invalid corpus inventory")
	}
	for name, raw := range expected {
		if !bytes.Equal(raw, inputs[name]) {
			return invalid("machine-check input or mutation drift")
		}
	}
	return nil
}

func machineArtifacts(root *os.Root, inputs, working, corpus map[string][]byte, equivalent bool) (map[string][]byte, error) {
	var err error
	machine := map[string][]byte{}
	for _, name := range []string{termAbstractAut, termConcreteAut, "abstract.json", "concrete.json"} {
		machine[name] = inputs[name]
	}
	machine["model-manifest.json"] = inputs[termManifestJSON]
	machine["corpus-manifest.json"] = corpus[termManifestJSON]
	machine["mutation-results.json"] = corpus["results.json"]
	var witnessDigest any
	if !equivalent {
		witness := working["baseline.diagnostic.mcf"]
		if len(witness) == 0 {
			return nil, invalid("unsupported baseline counterexample")
		}
		machine["baseline.mcf"] = witness
		witnessDigest = digest(witness)
	}
	result, err := machineResult(root, inputs, equivalent, witnessDigest)
	if err != nil {
		return nil, err
	}
	machine["result.json"], err = encoded(result)
	if err != nil {
		return nil, err
	}
	return machine, nil
}

func corpusCase(inputs, working, corpus map[string][]byte, id string) (map[string]any, error) {
	kind := "checked-auxiliary-branching-bisim-formula"
	if id == termHiddenDivergence {
		w, err := divergenceWitness(inputs[id+termAut])
		if err != nil {
			return nil, err
		}
		if err = checkDivergence(inputs[termAbstractAut], inputs[id+termAut], w); err != nil {
			return nil, err
		}
		corpus[id+".witness.json"], err = encoded(map[string]any{"prefix": edgeRows(w.Prefix), "cycle": edgeRows(w.Cycle)})
		if err != nil {
			return nil, err
		}
		kind = "independently-checked-reachable-divergence"
	} else {
		corpus[id+".mcf"] = working[id+".diagnostic.mcf"]
	}
	row := map[string]any{"status": termDecision, "ordered_inputs": []string{termAbstractAut, id + termAut}, "observed": expectedModes(id), "isolated_concrete_dpbranching_bisim": false, "witness_kind": kind}
	return row, nil
}

func calibrationResults() map[string]any {
	calibrationRows := map[string]any{}
	for _, c := range calibrations() {
		m := map[string]bool{}
		for i, mode := range modes() {
			m[mode] = c.Expected[i]
		}
		calibrationRows[c.ID] = map[string]any{"scope": "relation-calibration-only", "expected": m, "observed": m}
	}
	return calibrationRows
}
