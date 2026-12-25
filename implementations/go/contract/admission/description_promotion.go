package admission

import (
	"maps"
	"slices"
	"strings"
)

// DescriptionPromotionDecision names the actor, the decision and the new
// authored artifact of a promotion.
type DescriptionPromotionDecision struct {
	Actor, DecisionID, DecidedAt, TargetID, TargetVersion string
}

// DescriptionArtifact is an exact reference to one artifact of a promotion.
type DescriptionArtifact struct{ Kind, ID, Version, Digest string }

// DescriptionPromotion holds the new constraint and the record of its origin.
type DescriptionPromotion struct {
	Constraints    Fragment
	FactIDs        []string
	Source, Target DescriptionArtifact
	Decision       DescriptionPromotionDecision
	Transformation Fragment
}

// PromoteDescription conjoins selected known scalar facts with the original
// authored constraint. It returns a new constraint and a transformation
// record. It grants no storage, authoring or execution permission.
func PromoteDescription(description, authored Fragment, factIDs []string, decision DescriptionPromotionDecision) (DescriptionPromotion, error) {
	facts, err := readDescription(description)
	if err != nil {
		return DescriptionPromotion{}, err
	}
	original, err := readRelationDocument(authored)
	if err != nil {
		return DescriptionPromotion{}, err
	}
	if err = decision.check(facts, factIDs); err != nil {
		return DescriptionPromotion{}, err
	}
	if refused, bindErr := bindAuthor(facts, original.document); refused != nil || bindErr != nil {
		return DescriptionPromotion{}, fragmentInvalid()
	}
	selected, subjects, err := promotedFacts(facts, factIDs)
	if err != nil {
		return DescriptionPromotion{}, err
	}
	if err = competingFacts(facts, original.document, subjects); err != nil {
		return DescriptionPromotion{}, err
	}
	target, err := promotedConstraint(selected, original)
	if err != nil {
		return DescriptionPromotion{}, err
	}
	result := DescriptionPromotion{Constraints: target, FactIDs: slices.Sorted(slices.Values(factIDs)), Decision: decision}
	return result, result.record(facts, subjects)
}

func (d DescriptionPromotionDecision) check(description map[string]any, factIDs []string) error {
	bounded, err := ValidateRealizationDocument(d.document(factIDs), DefaultConstraintLimits())
	if err != nil || stringAt(bounded.Document(), "status") != assuranceConformant {
		return fragmentInvalid()
	}
	for _, identity := range []string{d.Actor, d.DecisionID, d.TargetID, d.TargetVersion} {
		if strings.TrimSpace(identity) == "" {
			return fragmentInvalid()
		}
	}
	if timestamps(map[string]any{fieldDecidedAt: d.DecidedAt}, "decided_at") != nil {
		return fragmentInvalid()
	}
	if d.TargetID == stringAt(description, "authored_ref", fieldRefID) && d.TargetVersion == stringAt(description, "authored_ref", fieldRefVersion) {
		return fragmentInvalid()
	}
	return nil
}

func (d DescriptionPromotionDecision) document(factIDs []string) map[string]any {
	return map[string]any{"actor": d.Actor, "decision_id": d.DecisionID, "decided_at": d.DecidedAt, fieldTargetID: d.TargetID, "target_version": d.TargetVersion, fieldFactIDs: jsonStrings(factIDs)}
}

// promotedFacts selects each named fact. Only a known scalar fact without a
// limitation or a private profile can gain authority.
func promotedFacts(description map[string]any, factIDs []string) ([]any, []string, error) {
	if len(factIDs) == 0 || !unique(factIDs) {
		return nil, nil, fragmentInvalid()
	}
	var selected []any
	subjects := map[string]bool{}
	for _, fact := range array(description[fieldFacts]) {
		if !slices.Contains(factIDs, stringAt(fact, "fact_id")) {
			continue
		}
		if stringAt(fact, termState) != stateKnown || stringAt(fact, termValue, termKind) != kindLiteral || len(array(at(fact, "profile_bindings"))) > 0 || len(array(at(fact, fieldLimits))) > 0 {
			return nil, nil, fragmentInvalid()
		}
		selected = append(selected, fact)
		subjects[stringAt(fact, fieldSubject)] = true
	}
	if len(selected) != len(factIDs) {
		return nil, nil, fragmentInvalid()
	}
	return selected, slices.Sorted(maps.Keys(subjects)), nil
}

// competingFacts refuses a promotion when an overlapping fact disagrees with
// the selection or with the authored constraint.
func competingFacts(description, authored map[string]any, subjects []string) error {
	var facts []any
	for _, fact := range array(description[fieldFacts]) {
		subject := stringAt(fact, fieldSubject)
		if slices.ContainsFunc(subjects, func(selected string) bool {
			return semanticContains(selected, subject) || semanticContains(subject, selected)
		}) {
			facts = append(facts, fact)
		}
	}
	conflict, err := assertionConflict(map[string]any{fieldFacts: facts, fieldProvenance: description[fieldProvenance]})
	if err != nil || conflict != "" {
		return fragmentInvalid()
	}
	if violation, err := knownFactViolation(facts, authored); violation != nil || err != nil {
		return fragmentInvalid()
	}
	return nil
}

func promotedConstraint(selected []any, original relationDocument) (Fragment, error) { //nolint:ireturn // The promoted constraint stays sealed.
	values, err := descriptionValues(selected)
	if err != nil {
		return nil, fragmentInvalid()
	}
	owner, err := packagedAdmission()
	if err != nil {
		return nil, err
	}
	input, err := AdmitFragment(owner, RealizationValue, values, relationLimits())
	if err != nil {
		return nil, err
	}
	limits := DefaultConstraintLimits()
	normalized, err := NormalizeRealizationLiteral(input, stringAt(original.document, termSemanticProfile), RealizationClosure{}, RealizationNormalizationMetadata{}, limits)
	if err != nil || normalized.Document == nil {
		return nil, fragmentInvalid()
	}
	additional, err := readRelationDocument(normalized.Document)
	if err != nil {
		return nil, err
	}
	for _, field := range []string{termDefaultClosure, termScopes, fieldDefinitions} {
		additional.document[field] = original.document[field]
	}
	composed, err := composeDocuments(original, additional, limits)
	if err != nil || composed.Document == nil {
		return nil, fragmentInvalid()
	}
	refined, err := RealizationConstraintRefines(composed.Document, original.source, limits)
	if err != nil || stringAt(refined.Document(), "status") != assuranceConformant {
		return nil, fragmentInvalid()
	}
	return composed.Document, nil
}

// record binds the source, the target and the decision in one report.
func (p *DescriptionPromotion) record(description map[string]any, subjects []string) error {
	source, sourceErr := jsonDigest(description)
	target, targetErr := jsonDigest(p.Constraints.Document())
	policy, policyErr := jsonDigest(p.Decision.document(p.FactIDs))
	if sourceErr != nil || targetErr != nil || policyErr != nil {
		return fragmentInvalid()
	}
	derivation, err := jsonDigest(map[string]any{"source": source, termTarget: target, "decision": policy})
	if err != nil {
		return err
	}
	evidence := slices.Compact(slices.Sorted(slices.Values([]string{stringAt(description, "authored_ref", "ref_digest"), target})))
	passed := func(check string) []any {
		return []any{map[string]any{"check_id": check, "outcome": statusPassed, "diagnostic_codes": []any{}}}
	}
	owner, err := packagedAdmission()
	if err != nil {
		return err
	}
	p.Transformation, err = AdmitFragment(owner, ArtifactTransformationReport, map[string]any{
		"schema_version": "artifact-transformation-report/v1", "identity_map": []any{}, "losses": []any{},
		"operation_profile": "description-promotion/v1", fieldStatus: outcomeSuccess, "artifact_kind": "portable-contract",
		"source_profile": description["schema_version"], "target_profile": termRecursiveRealizationConstraintV1, "canonicalization_profile": "rfc8785-jcs-sha256/v1",
		"source_digest": source, "target_digest": target, fieldPolicyDigest: policy, "derivation_digest": derivation,
		"preconditions": passed("selected-facts-admitted"), "postconditions": passed("author-refinement"),
		"affected_identities": jsonStrings(subjects), fieldDiagnostics: []any{},
		"preservation": map[string]any{termProfile: "author-constraint-refinement/v1", "outcome": "verified", "evidence_digests": jsonStrings(evidence),
			fieldLimits: []any{"Only selected scalar facts gain authority; coverage does not close collections."}},
	}, relationLimits())
	if err != nil {
		return err
	}
	p.Source = DescriptionArtifact{Kind: termOther, ID: stringAt(description, "description_id"), Version: stringAt(description, "description_version"), Digest: source}
	p.Target = DescriptionArtifact{Kind: "authoring-input", ID: p.Decision.TargetID, Version: p.Decision.TargetVersion, Digest: target}
	return nil
}
