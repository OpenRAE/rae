package main

import (
	"bytes"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/concept"
	"github.com/OpenRAE/rae/implementations/go/contract/profile"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

const contractPathPrefix = "contracts/"

const (
	taxonomyID       = "raes-behavioral-relations"
	taxonomyRevision = "rev9"
	taxonomyFile     = "concept-authority/history/behavioral-relations-v1-rev9.json"
	theoremProfile   = "participant-opacity-theorem-v1"
	profileRevision  = "sem-231-proof/rev1"
	profileFile      = "profiles/behavioral-relation/participant-opacity-theorem-v1.json"
	opacityRelation  = "participant-predicate-opacity"
)

func positiveTheorems() []string {
	return []string{
		"matching_policy_noninterference_implies_participant_opacity", "participant_opacity_kernel",
		"participant_opacity_knowledge_characterization",
	}
}

func verifyClaims(repo *os.Root, manifest proofObject) error {
	if err := verifyAuthorityRefs(manifest); err != nil {
		return err
	}
	schemas, err := validation.New(nil)
	if err != nil {
		return err
	}
	authority, err := concept.Load(schemas)
	if err != nil {
		return err
	}
	profiles, err := profile.Load(schemas)
	if err != nil {
		return err
	}
	selected, err := profiles.RelationProfile(theoremProfile, profileRevision)
	if err != nil {
		return err
	}
	if err := checkAuthorityDocuments(repo, authority, profiles); err != nil {
		return err
	}
	if err := verifyAssumptions(manifest["assumptions"]); err != nil {
		return err
	}
	return verifyPositiveTheorems(manifest["positive_theorems"], profiles, authority, &selected)
}

func verifyAuthorityRefs(manifest proofObject) error {
	expected := proofObject{"taxonomy_id": taxonomyID, "taxonomy_revision": taxonomyRevision, "path": contractPathPrefix + taxonomyFile}
	if !equalProofJSON(expected, manifest["taxonomy"]) {
		return refusal("proof taxonomy authority is not the declared rev9 authority")
	}
	profileRef := proofObject{"profile_id": theoremProfile, "profile_revision": profileRevision, "path": contractPathPrefix + profileFile}
	if !equalProofJSON([]any{profileRef}, manifest["profiles"]) {
		return refusal("proof evidence does not bind the exact theorem profile")
	}
	return nil
}

func checkAuthorityDocuments(repo *os.Root, authority *concept.Authority, profiles *profile.Profiles) error {
	for _, expected := range []struct {
		path string
		docs []concept.Document
	}{{taxonomyFile, authority.Documents()}, {profileFile, profiles.Documents()}} {
		entry := slices.IndexFunc(expected.docs, func(doc concept.Document) bool { return doc.Path == expected.path })
		local, err := proofFile(repo, contractPathPrefix+expected.path)
		if err != nil || entry < 0 || !bytes.Equal(local, expected.docs[entry].JSON) {
			return refusal("proof authority differs from the admitted contract")
		}
	}
	catalog, err := proofJSON(repo, contractPathPrefix+taxonomyFile)
	if err != nil {
		return err
	}
	relation := object(object(catalog["relations"])[opacityRelation])
	if object(relation["assurance"])["proof_status"] != "proved" {
		return refusal("participant-opacity catalog proof axis is not proved")
	}
	return nil
}

func verifyAssumptions(value any) error {
	want := []string{"active-same-strategy", "complete-low-history-support", "eligible-label-preservation",
		"eligible-nonsecret-public-class-variation", "exact-information-cell", "matching-profile-coordinates",
		"reachable-alternative", "retained-memory-no-erasure"}
	rows := items(value)
	if len(rows) != len(want) {
		return refusal("proof assumption set or canonical order is invalid")
	}
	for i, value := range rows {
		row := object(value)
		if !sameKeys(row, "assumption_id", "statement") || row["assumption_id"] != want[i] {
			return refusal("proof assumption set or canonical order is invalid")
		}
		if strings.TrimSpace(text(row["statement"])) == "" {
			return refusal("proof assumption statement is empty")
		}
	}
	return nil
}

func verifyPositiveTheorems(raw any, profiles *profile.Profiles, authority *concept.Authority, selected *profile.RelationProfile) error {
	rows := items(raw)
	if len(rows) != len(positiveTheorems()) {
		return refusal("positive theorem set or canonical order is invalid")
	}
	for i, value := range rows {
		row := object(value)
		id := positiveTheorems()[i]
		if !sameKeys(row, "theorem_id", "statement", "claim") || row["theorem_id"] != id {
			return refusal("positive theorem set or canonical order is invalid")
		}
		claim := object(row["claim"])
		if !validClaimFields(claim) || profiles.CheckBehavioralClaim(authority, claimBindings(claim), selected) != nil {
			return refusal("proof claim does not resolve against its exact authorities")
		}
		if claim["evidence_scope"] != proofFamily || claim["assurance_status"] != "proved" ||
			claim["assurance_axis"] != proofFamily || claim["quantifier_scope"] != "all-strategies" ||
			!equalProofJSON(claim["evidence_refs"], texts(manifestPath, theoryPath, "isabelle-theorem:"+id)) {
			return refusal("proof claim axis, scope, status, or evidence refs are invalid")
		}
	}
	return nil
}

func validClaimFields(claim proofObject) bool {
	required := []string{"taxonomy_id", "taxonomy_revision", "relation_id", "subject", "quantifier_scope", "evidence_scope",
		"assurance_axis", "evidence_boundary", "assurance_status"}
	optional := []string{"left_carrier_ref", "right_carrier_ref", "observation_projection_ref", "observation_projection_revision",
		"relation_parameter_profile_ref", "relation_parameter_profile_revision"}
	lists := []string{"evidence_refs", "limitations", "explicit_non_claims"}
	for _, key := range required {
		if text(claim[key]) == "" {
			return false
		}
	}
	for _, key := range optional {
		if claim[key] != nil && text(claim[key]) == "" {
			return false
		}
	}
	for _, key := range lists {
		values := items(claim[key])
		if len(values) == 0 || slices.ContainsFunc(values, func(value any) bool { return text(value) == "" }) {
			return false
		}
	}
	for key := range claim {
		if !slices.Contains(required, key) && !slices.Contains(optional, key) && !slices.Contains(lists, key) {
			return false
		}
	}
	return true
}

func claimBindings(claim proofObject) profile.BehavioralClaim {
	return profile.BehavioralClaim{
		TaxonomyID: text(claim["taxonomy_id"]), TaxonomyRevision: text(claim["taxonomy_revision"]), RelationID: text(claim["relation_id"]),
		LeftCarrierRef: text(claim["left_carrier_ref"]), RightCarrierRef: text(claim["right_carrier_ref"]),
		ObservationProjectionRef: text(claim["observation_projection_ref"]), ObservationProjectionRevision: text(claim["observation_projection_revision"]),
		ProfileRef: text(claim["relation_parameter_profile_ref"]), ProfileRevision: text(claim["relation_parameter_profile_revision"]),
		AssuranceAxis: text(claim["assurance_axis"]),
	}
}

func verifyTheoremInventory(manifest proofObject, theory []byte) error {
	supporting := []string{"information_cell_reflexive", "participant_knowledge_is_factive"}
	negative := []string{
		"behavioral_relations_without_preservation_do_not_imply_opacity",
		"declassification_can_change_information_and_knowledge",
		"one_equal_history_pair_is_insufficient",
		"opacity_does_not_imply_policy_noninterference",
		"possibilistic_opacity_does_not_imply_a_probability_bound",
		"revocation_does_not_erase_retained_observation",
		"untimed_individual_observation_does_not_imply_stronger_observation_opacity",
	}
	mutations := []string{"RELATION-SUBSTITUTION", "DECLASSIFICATION", "ONE-PAIR", "OPACITY-TO-NONINTERFERENCE",
		"PROBABILITY-PROMOTION", "REVOCATION-MEMORY", "STRONGER-OBSERVATION"}
	if err := compareTheorems(items(manifest["supporting_theorems"]), supporting, nil); err != nil {
		return err
	}
	if err := compareTheorems(items(manifest["negative_theorems"]), negative, mutations); err != nil {
		return err
	}
	for _, id := range slices.Concat(positiveTheorems(), supporting, negative) {
		if !regexp.MustCompile(`\b(?:lemma|theorem)\s+` + id + `\s*:`).Match(theory) {
			return refusal("proof manifest names a theorem absent from the checked theory")
		}
	}
	if regexp.MustCompile(`(?i)\b(?:` + strings.Join(forbiddenFeatures(), "|") + `)\b`).Match(theory) {
		return refusal("checked theory contains an unfinished or undeclared proof feature")
	}
	return nil
}

func compareTheorems(rows []any, expected, mutations []string) error {
	if len(rows) != len(expected) {
		return refusal("theorem set or canonical order is invalid")
	}
	keys := []string{"theorem_id", "statement"}
	if mutations != nil {
		keys = append(keys, "mutation_id")
	}
	for i, value := range rows {
		row := object(value)
		if !sameKeys(row, keys...) || row["theorem_id"] != expected[i] {
			return refusal("theorem set or canonical order is invalid")
		}
		if mutations != nil && row["mutation_id"] != "SEM231-MUT-"+mutations[i] {
			return refusal("negative theorem mutation binding is invalid")
		}
	}
	return nil
}
