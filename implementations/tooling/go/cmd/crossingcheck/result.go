package main

import (
	"os"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/profile"
)

type claimContext struct{ claim, catalog []byte }

func (c claimContext) BehavioralClaim() []byte   { return c.claim }
func (c claimContext) BehavioralCatalog() []byte { return c.catalog }

func machineResult(root *os.Root, model map[string][]byte, equivalent bool, witness any) (map[string]any, error) {
	a, err := readProfile(root, false)
	if err != nil {
		return nil, err
	}
	identity, err := decodeObject(model[termManifestJSON], 2<<20)
	if err != nil {
		return nil, err
	}
	if equivalent && witness != nil || !equivalent && witness == nil {
		return nil, invalid("invalid machine-check decision or witness")
	}
	var claim any
	if equivalent {
		claim, err = positiveClaim(root, a, model)
		if err != nil {
			return nil, err
		}
	}
	counts, err := machineCounts(identity, model, a)
	if err != nil {
		return nil, err
	}
	var counterexample any
	if witness != nil {
		counterexample = map[string]any{"kind": "checked-auxiliary-branching-bisim-formula", "digest": witness}
	}
	return map[string]any{termSchema: "participant-crossing-finite-decision/v1", "equivalent": equivalent, "relation": a.selected.RelationID, termProfile: a.selected.ID + "@" + a.selected.Revision, termProfileDigest: a.digest, termProjection: "participant-crossing-projection@rev1", "complete_reachable_fixed_point": true, termDomainCounts: identity[termDomainCounts], termModels: counts, "claim": claim, "counterexample": counterexample, "non_claims": nonclaims()}, nil
}

func positiveClaim(root *os.Root, a *profileAuthority, model map[string][]byte) (map[string]any, error) {
	p := a.selected
	claim := map[string]any{"taxonomy_id": p.TaxonomyID, "taxonomy_revision": p.TaxonomyRevision, "relation_id": p.RelationID, "subject": "Declared initial states of the complete single-operation rev2 finite carrier", "left_carrier_ref": p.LeftCarrierRef, "right_carrier_ref": p.RightCarrierRef, "observation_projection_ref": p.ObservationProjectionRef, "observation_projection_revision": p.ObservationProjectionRevision, "relation_parameter_profile_ref": p.ID, "relation_parameter_profile_revision": p.Revision, "quantifier_scope": "all-admitted-inputs", "evidence_scope": termModelCheck, "assurance_axis": termModelCheck, "assurance_status": "model-checked", "evidence_boundary": "Only the complete reachable carrier of participant-crossing-dpbb-finite-v1@rev2.", "evidence_refs": []string{digest(model[termAbstractAut]), digest(model[termConcreteAut]), digest(model[termManifestJSON])}, termLimitations: []string{"One fresh operation with retries, sequential total order, untimed and nonprobabilistic.", "Singleton participant, audience, controller, episode and request; exact policy cuts p0 and p1.", "Native finite decision with no positive certificate or checked relation witness."}, termExplicitNonClaims: nonclaims()}
	raw, err := encoded(claim)
	if err != nil {
		return nil, err
	}
	limits := ingress.Limits{MaxBytes: 2 << 20, MaxDepth: 32}
	if err = a.validator.CheckModelFragment("experiment-study-v1", "#/$defs/BehavioralClaimBindingModel", raw, limits); err != nil {
		return nil, err
	}
	join := profile.BehavioralClaim{TaxonomyID: p.TaxonomyID, TaxonomyRevision: p.TaxonomyRevision, RelationID: p.RelationID, LeftCarrierRef: p.LeftCarrierRef, RightCarrierRef: p.RightCarrierRef, ObservationProjectionRef: p.ObservationProjectionRef, ObservationProjectionRevision: p.ObservationProjectionRevision, ProfileRef: p.ID, ProfileRevision: p.Revision, AssuranceAxis: termModelCheck}
	if err = a.profiles.CheckBehavioralClaimInCatalog(a.catalog, join, &p); err != nil {
		return nil, err
	}
	catalog, err := readFile(root, "contracts/concept-authority/history/behavioral-relations-v1-rev8.json", 2<<20)
	if err != nil {
		return nil, err
	}
	if _, err = a.validator.Validate(termBehavioralRelationProfileV1, a.raw, limits, claimContext{raw, catalog}); err != nil {
		return nil, err
	}
	return claim, nil
}

func machineCounts(identity map[string]any, model map[string][]byte, a *profileAuthority) (map[string]any, error) {
	counts := map[string]any{}
	for _, side := range []string{termAbstract, termConcrete} {
		g, err := parseAUT(model[side+termAut], singleVisible(), 4096, 2<<20)
		if err != nil {
			return nil, err
		}
		modelID := a.selected.LeftCarrierRef
		if side == termConcrete {
			modelID = a.selected.RightCarrierRef
		}
		models, ok := identity[termModels].(map[string]any)
		if !ok {
			return nil, invalid("invalid model manifest")
		}
		info, ok := models[side].(map[string]any)
		if !ok {
			return nil, invalid("invalid model counts")
		}
		counts[side] = map[string]any{"initial": g.Initial, termStates: g.States, "aut_transitions": len(g.Edges), "semantic_transitions": info[termTransitions], "model_id": modelID, "model_revision": "rev2", "input_digest": digest(model[side+termAut]), "sidecar_digest": digest(model[side+termJSON])}
	}
	return counts, nil
}
