package governance

import (
	"bytes"
	"context"
	"maps"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

//nolint:gochecknoglobals // Fixed private vocabulary; runtime code does not mutate this table.
var crossingMachineNonclaims = []string{"unbounded-proof", "proof-certificate", crossingTextIndependentReproduction, "runtime-realization", "backend-conformance", crossingTextNoninterference, "opacity", "other-profiles-carriers-orders-times-probabilities-concurrency-controllers-policy-cuts-backends"}

type crossingClaimContext struct{ claim, catalog []byte }

func (c crossingClaimContext) BehavioralClaim() []byte   { return c.claim }
func (c crossingClaimContext) BehavioralCatalog() []byte { return c.catalog }

func crossingMachineResult(repo *repository, equivalent bool, model map[string][]byte, witnessDigest string) (map[string]any, error) {
	if equivalent && witnessDigest != "" {
		return nil, crossingInvalid("positive decision cannot carry a counterexample")
	}
	if !equivalent && witnessDigest == "" {
		return nil, crossingInvalid("negative decision requires a checked counterexample")
	}
	p, catalog, err := crossingAuthorities(repo, false)
	if err != nil {
		return nil, err
	}
	identity, err := crossingDecode(model[crossingTextManifestJSON], 2<<20)
	if err != nil {
		return nil, err
	}
	var claim any
	if equivalent {
		claim, err = crossingValidatedClaim(p, catalog, model)
		if err != nil {
			return nil, err
		}
	}
	models, err := crossingMachineModels(p, identity, model)
	if err != nil {
		return nil, err
	}
	var counterexample any
	if witnessDigest != "" {
		counterexample = map[string]any{"kind": crossingTextCheckedAuxiliaryBranchingBisimFormula, "digest": witnessDigest}
	}
	return map[string]any{jsonSchemaMode: "participant-crossing-finite-decision/v1", "equivalent": equivalent, "relation": p["relation_id"], crossingTextProfile: crossingTextParticipantCrossingDpbbFiniteV1Rev2, crossingTextProfileDigest: crossingDocumentDigest(p), crossingTextProjection: crossingTextParticipantCrossingProjectionRev1, "complete_reachable_fixed_point": true, "domain_counts": identity["domain_counts"], crossingTextModels: models, "claim": claim, "counterexample": counterexample, "non_claims": crossingMachineNonclaims}, nil
}

func buildCrossingMachine(ctx context.Context, repo *repository, request ResearchRequest) (map[string][]byte, error) {
	machine, _, err := buildCrossingMachineArtifacts(ctx, repo, request)
	return machine, err
}
func buildCrossingMachineArtifacts(ctx context.Context, repo *repository, request ResearchRequest) (map[string][]byte, map[string][]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 2160*time.Second)
	defer cancel()
	pins, err := crossingSourcePins(ctx, repo)
	if err != nil {
		return nil, nil, err
	}
	checker, err := openCrossingChecker(ctx, repo, request)
	if err != nil {
		return nil, nil, err
	}
	defer checker.close()
	model, err := buildCrossingModelBundle(ctx, repo, false)
	if err != nil {
		return nil, nil, err
	}
	corpus, err := buildCrossingCorpus(ctx, repo, checker)
	if err != nil {
		return nil, nil, err
	}
	if err = admitCrossingCorpus(repo, corpus, model, false); err != nil {
		return nil, nil, err
	}
	decision, err := checker.compare(ctx, model[crossingTextAbstractAut], model[crossingTextConcreteAut], crossingTextDpbranchingBisim, false)
	if err != nil {
		return nil, nil, err
	}
	bundle := map[string][]byte{}
	for _, name := range []string{crossingTextAbstractAut, crossingTextConcreteAut, crossingTextAbstractJSON, crossingTextConcreteJSON} {
		bundle[name] = model[name]
	}
	bundle["model-manifest.json"], bundle["corpus-manifest.json"], bundle["mutation-results.json"] = model[crossingTextManifestJSON], corpus[crossingTextManifestJSON], corpus["results.json"]
	witnessDigest, err := crossingBaselineWitness(ctx, checker, decision, model, bundle)
	if err != nil {
		return nil, nil, err
	}
	result, err := crossingMachineResult(repo, decision.Equivalent, model, witnessDigest)
	if err != nil {
		return nil, nil, err
	}
	bundle["result.json"], err = crossingJSON(result)
	if err != nil {
		return nil, nil, err
	}
	metadata, err := crossingMachineManifest(repo, bundle, model, corpus)
	if err != nil {
		return nil, nil, err
	}
	bundle[crossingTextManifestJSON], err = crossingJSON(metadata)
	if err != nil {
		return nil, nil, err
	}
	current, err := crossingSourcePins(ctx, repo)
	if err != nil {
		return nil, nil, err
	}
	if !maps.Equal(pins, current) {
		return nil, nil, crossingInvalid("machine-check executing source drift")
	}
	if err = admitCrossingMachine(repo, bundle, model, corpus, false); err != nil {
		return nil, nil, err
	}
	return bundle, corpus, nil
}
func crossingMachineManifest(_ *repository, bundle, model, corpus map[string][]byte) (map[string]any, error) {
	source, err := crossingDecode(model[crossingTextManifestJSON], 2<<20)
	if err != nil {
		return nil, err
	}
	negative, err := crossingDecode(corpus[crossingTextManifestJSON], 2<<20)
	if err != nil {
		return nil, err
	}
	return map[string]any{jsonSchemaMode: "participant-crossing-machine-check/v2", crossingTextSourceDigests: source[crossingTextSourceDigests], "source_identity": crossingDocumentDigest(source[crossingTextSourceDigests]), "model_manifest_digest": crossingDigest(model[crossingTextManifestJSON]), "baseline_model_manifest_digest": negative["baseline_manifest_digest"], "corpus_manifest_digest": crossingDigest(corpus[crossingTextManifestJSON]), "mutation_review_subject_digest": negative["review_subject_digest"], "tool": negative["tool"], "verification": map[string]any{"mode": crossingTextDpbranchingBisim, crossingTextTau: []string{crossingTextInternal}, "arguments": []string{"--equivalence=dpbranching-bisim", "--tau=internal", "--in1=aut", "--in2=aut"}, crossingTextOrderedInputs: []string{crossingTextAbstractAut, crossingTextConcreteAut}, "native_argv": []string{"/opt/mcrl2/usr/bin/ltscompare", "--equivalence=dpbranching-bisim", "--tau=internal", "--in1=aut", "--in2=aut", "/input/left.aut", "/input/right.aut"}, "offline": true, "shell": false, "max_comparisons": 47, "producer_wall_seconds": 2160}, crossingTextArtifactDigests: crossingArtifactPins(bundle), "authenticity": "unsigned", "trust_role": "evidence_artifact"}, nil
}
func admitCrossingMachine(repo *repository, bundle, model, corpus map[string][]byte, requireAuthenticity bool) error {
	if requireAuthenticity {
		return crossingInvalid("unsigned result cannot satisfy authenticity policy")
	}
	if err := crossingMachineInputs(bundle, model, corpus); err != nil {
		return err
	}
	witness, negative := bundle["baseline.mcf"]
	result, err := crossingDecode(bundle["result.json"], 2<<20)
	if err != nil {
		return err
	}
	decision, ok := result["equivalent"].(bool)
	if !ok {
		return crossingInvalid("invalid machine-check decision type")
	}
	witnessDigest, err := crossingAdmitBaselineWitness(model, witness, negative, decision)
	if err != nil {
		return err
	}
	closed, err := crossingMachineResult(repo, decision, model, witnessDigest)
	if err != nil {
		return err
	}
	raw, err := crossingJSON(closed)
	if err != nil {
		return err
	}
	if !bytes.Equal(raw, bundle["result.json"]) {
		return crossingInvalid("invalid machine-check result or claim")
	}
	metadata, err := crossingMachineManifest(repo, bundle, model, corpus)
	if err != nil {
		return err
	}
	raw, err = crossingJSON(metadata)
	if err != nil {
		return err
	}
	if !bytes.Equal(raw, bundle[crossingTextManifestJSON]) {
		return crossingInvalid("invalid machine-check metadata")
	}
	return nil
}

func crossingValidatedClaim(p, catalog map[string]any, model map[string][]byte) (any, error) {
	parameters, _ := p["parameters"].(map[string]any)
	left, _ := parameters["left"].(map[string]any)
	right, _ := parameters["right"].(map[string]any)
	claim := map[string]any{"taxonomy_id": p["taxonomy_id"], "taxonomy_revision": p["taxonomy_revision"], "relation_id": p["relation_id"], "subject": "Declared initial states of the complete single-operation rev2 finite carrier", "left_carrier_ref": left["model_id"], "right_carrier_ref": right["model_id"], "observation_projection_ref": p["observation_projection_ref"], "observation_projection_revision": p["observation_projection_revision"], "relation_parameter_profile_ref": p["profile_id"], "relation_parameter_profile_revision": p["profile_revision"], "quantifier_scope": "all-admitted-inputs", "evidence_scope": "model-check", "assurance_axis": "model-check", "assurance_status": "model-checked", "evidence_boundary": "Only the complete reachable carrier of participant-crossing-dpbb-finite-v1@rev2.", "evidence_refs": []string{crossingDigest(model[crossingTextAbstractAut]), crossingDigest(model[crossingTextConcreteAut]), crossingDigest(model[crossingTextManifestJSON])}, crossingTextLimitations: []string{"One fresh operation with retries, sequential total order, untimed and nonprobabilistic.", "Singleton participant, audience, controller, episode and request; exact policy cuts p0 and p1.", "Native finite decision with no positive certificate or checked relation witness."}, "explicit_non_claims": crossingMachineNonclaims}
	claimRaw, claimRawErr := crossingJSON(claim)
	if claimRawErr != nil {
		return nil, claimRawErr
	}
	catalogRaw, claimRawErr := crossingJSON(catalog)
	if claimRawErr != nil {
		return nil, claimRawErr
	}
	profileRaw, claimRawErr := crossingJSON(p)
	if claimRawErr != nil {
		return nil, claimRawErr
	}
	validator, claimRawErr := admission.New()
	if claimRawErr != nil {
		return nil, claimRawErr
	}
	if _, claimRawErr = validator.Validate("behavioral-relation-profile-v1", profileRaw, ingress.Limits{MaxBytes: 256 << 10, MaxDepth: 32}, crossingClaimContext{claimRaw, catalogRaw}); claimRawErr != nil {
		return nil, claimRawErr
	}
	return claim, nil
}

func crossingMachineModels(p, identity map[string]any, model map[string][]byte) (map[string]any, error) {
	parameters, _ := p["parameters"].(map[string]any)
	models := map[string]any{}
	modelInfo, _ := identity[crossingTextModels].(map[string]any)
	for i, name := range []string{"abstract", crossingTextConcrete} {
		graph, graphErr := parseCrossingAUT(model[name+".aut"], false, 4096, 2<<20)
		if graphErr != nil {
			return nil, graphErr
		}
		side := "left"
		if i == 1 {
			side = "right"
		}
		carrier, _ := parameters[side].(map[string]any)
		info, _ := modelInfo[name].(map[string]any)
		models[name] = map[string]any{crossingTextInitial: graph.initial, crossingTextStates: len(graph.states), "aut_transitions": len(graph.edges), "semantic_transitions": info["transitions"], "model_id": carrier["model_id"], "model_revision": crossingTextRev2, "input_digest": crossingDigest(model[name+".aut"]), "sidecar_digest": crossingDigest(model[name+".json"])}
	}
	return models, nil
}

func crossingBaselineWitness(ctx context.Context, checker crossingRunner, decision crossingComparison, model, bundle map[string][]byte) (string, error) {
	witnessDigest := ""
	if !decision.Equivalent {
		diagnostic, diagnosticErr := checker.compare(ctx, model[crossingTextAbstractAut], model[crossingTextConcreteAut], crossingTextBranchingBisim, true)
		if diagnosticErr != nil {
			return "", diagnosticErr
		}
		if diagnostic.Equivalent || diagnostic.Formula == nil {
			return "", crossingInvalid("unsupported baseline counterexample")
		}
		bundle["baseline.mcf"], diagnosticErr = checkCrossingFormula(model[crossingTextAbstractAut], model[crossingTextConcreteAut], diagnostic.Formula)
		if diagnosticErr != nil {
			return "", diagnosticErr
		}
		witnessDigest = crossingDigest(bundle["baseline.mcf"])
	}
	return witnessDigest, nil
}

func crossingMachineInputs(bundle, model, corpus map[string][]byte) error {
	expected := map[string][]byte{}
	for _, name := range []string{crossingTextAbstractAut, crossingTextConcreteAut, crossingTextAbstractJSON, crossingTextConcreteJSON} {
		expected[name] = model[name]
	}
	expected["model-manifest.json"], expected["corpus-manifest.json"], expected["mutation-results.json"] = model[crossingTextManifestJSON], corpus[crossingTextManifestJSON], corpus["results.json"]
	names := map[string]bool{crossingTextManifestJSON: true, "result.json": true}
	for name := range expected {
		names[name] = true
	}
	_, negative := bundle["baseline.mcf"]
	if negative {
		names["baseline.mcf"] = true
	}
	if len(names) != len(bundle) {
		return crossingInvalid("invalid machine-check inventory")
	}
	total := 0
	for name, raw := range bundle {
		total += len(raw)
		if !names[name] || len(raw) > 2<<20 || total > 8<<20 {
			return crossingInvalid("invalid machine-check inventory")
		}
	}
	for name, raw := range expected {
		if !bytes.Equal(raw, bundle[name]) {
			return crossingInvalid("machine-check input or mutation drift")
		}
	}
	return nil
}

func crossingAdmitBaselineWitness(model map[string][]byte, witness []byte, negative, decision bool) (string, error) {
	witnessDigest := ""
	if negative {
		if decision {
			return "", crossingInvalid("invalid baseline counterexample")
		}
		canonical, canonicalErr := checkCrossingFormula(model[crossingTextAbstractAut], model[crossingTextConcreteAut], witness)
		if canonicalErr != nil || !bytes.Equal(canonical, witness) {
			return "", crossingInvalid("invalid baseline counterexample")
		}
		witnessDigest = crossingDigest(witness)
	}
	return witnessDigest, nil
}
