package admission

import (
	"cmp"
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/concept"
)

// concept classifies one concept of the pinned snapshot.
func (p projectionInput) concept(id string, outcomes map[string]string) (map[string]any, error) {
	var bindings, observations []any
	resolved := map[string]bool{}
	documents := object(p.bindings[termBindings])
	for _, bindingID := range slices.Sorted(maps.Keys(documents)) {
		binding := documents[bindingID]
		if stringAt(binding, "scheme", fieldConceptID) != id {
			continue
		}
		bindings = append(bindings, binding)
		observations = append(observations, bindingObservation(bindingID, outcomes[bindingID], binding))
		resolved[outcomes[bindingID]] = true
	}
	row := func(class string, reasons ...string) map[string]any {
		return map[string]any{fieldConceptID: id, fieldClassification: class, termBindings: jsonArray(observations), "witnesses": []any{}, fieldReasonCodes: jsonStrings(reasons)}
	}
	switch {
	case !set(at(p.frame, "scheme", "included_concept_ids"))[id]:
		return row(classificationExcluded, "outside-explicit-inclusion-set"), nil
	case resolved[concept.Ambiguous]:
		return row(classificationAmbiguous, "ambiguous-binding"), nil
	case len(observations) == 0:
		return row(statusUnknown, "binding-missing"), nil
	case !resolved[concept.ResolvedCurrent]:
		return row(statusUnknown, stringAt(observations[0], "resolution_outcome")), nil
	}
	eligible, limitations := p.eligible(bindings, outcomes)
	if len(eligible) == 0 {
		return row(statusUnknown, limitations...), nil
	}
	class, err := p.quantify(bindings, eligible)
	if err != nil {
		return nil, err
	}
	switch class {
	case classificationAmbiguous:
		return row(class, "ambiguous-native-result-join"), nil
	case classificationGap:
		return row(class, "decisive-native-negative"), nil
	case statusUnknown:
		return row(class, "native-result-undecidable"), nil
	}
	witnessed := row(class)
	witnessed["witnesses"] = p.witnesses(eligible)
	return witnessed, nil
}

func bindingObservation(id, outcome string, binding any) map[string]any {
	return map[string]any{
		termBindingID: id, "resolution_outcome": outcome,
		"relationship_kind": at(binding, "assertion", "relationship_kind"), "semantic_effect": at(binding, "assertion", "semantic_effect"),
		"confidence_posture": at(binding, "confidence", fieldPosture), "approximation_posture": at(binding, "approximation", fieldPosture),
		"loss_details": sortedStrings(at(binding, "approximation", "loss_details")), fieldLimits: sortedStrings(at(binding, "limitations")),
		"review_status": at(binding, "review", fieldStatus),
	}
}

func sortedStrings(v any) []any {
	return jsonStrings(slices.Sorted(slices.Values(stringsOf(v))))
}

// eligible keeps the active bindings that the predicate profile admits. It
// returns the sorted reasons of the refused bindings.
func (p projectionInput) eligible(bindings []any, outcomes map[string]string) (eligible []any, limitations []string) {
	profile, reasons := p.frame[fieldPredicateProfile], map[string]bool{}
	for _, binding := range bindings {
		if outcomes[stringAt(binding, termBindingID)] != concept.ResolvedCurrent {
			continue
		}
		posture, review := stringAt(binding, "approximation", fieldPosture), stringAt(binding, "review", fieldStatus)
		switch {
		case posture == "approximate" && !boolean(at(profile, "allow_approximate_bindings")):
			reasons["approximate-binding-not-admitted"] = true
		case posture == "lossy" && !boolean(at(profile, "allow_lossy_bindings")):
			reasons["lossy-binding-not-admitted"] = true
		case review == "rejected" || review == concept.Superseded:
			reasons["binding-review-not-admitted"] = true
		default:
			eligible = append(eligible, binding)
		}
	}
	return eligible, slices.Sorted(maps.Keys(reasons))
}

// projectionUnit identifies one member of the quantified population. The
// binding is empty when the unit is a distinct native subject.
type projectionUnit struct {
	binding string
	subject concept.Subject
}

// quantify counts the outcome of every unit in the finite population. A unit
// without a native result stays in the population as unknown.
func (p projectionInput) quantify(bindings, eligible []any) (string, error) {
	quantifier := p.frame["quantifier"]
	bySubject := stringAt(quantifier, "quantified_unit") == "distinct-native-subjects"
	units := map[projectionUnit]map[string]bool{}
	unit := func(binding any) projectionUnit {
		if bySubject {
			return projectionUnit{subject: documentSubject(at(binding, fieldSubject))}
		}
		return projectionUnit{binding: stringAt(binding, termBindingID), subject: documentSubject(at(binding, fieldSubject))}
	}
	if bySubject {
		for _, subject := range p.request.Subjects {
			units[projectionUnit{subject: subject}] = map[string]bool{}
		}
	} else {
		for _, binding := range bindings {
			units[unit(binding)] = map[string]bool{}
		}
	}
	for _, binding := range eligible {
		key := unit(binding)
		for _, fact := range p.facts {
			if fact.subject == key.subject {
				units[key][fact.outcome] = true
			}
		}
	}
	return p.classify(units)
}

func (p projectionInput) classify(units map[projectionUnit]map[string]bool) (string, error) {
	quantifier := p.frame["quantifier"]
	threshold, _ := integer(at(quantifier, fieldThreshold))
	if threshold > len(units) {
		return "", invalid()
	}
	satisfied, refuted := 0, 0
	for _, outcomes := range units {
		switch {
		case len(outcomes) > 1:
			return classificationAmbiguous, nil
		case outcomes[factSatisfied]:
			satisfied++
		case outcomes[factNotSatisfied]:
			refuted++
		}
	}
	var holds, fails bool
	switch stringAt(quantifier, termKind) {
	case "existential":
		holds, fails = satisfied > 0, refuted == len(units)
	case "universal":
		holds, fails = satisfied == len(units), refuted > 0
	default:
		holds, fails = satisfied >= threshold, len(units)-refuted < threshold
	}
	switch {
	case len(units) > 0 && holds:
		return classificationWitness, nil
	case len(units) > 0 && fails && boolean(at(p.frame, fieldSubjectScope, "complete")):
		return classificationGap, nil
	}
	return statusUnknown, nil
}

func (p projectionInput) witnesses(eligible []any) []any {
	subjects := map[concept.Subject]bool{}
	for _, binding := range eligible {
		subjects[documentSubject(at(binding, fieldSubject))] = true
	}
	var facts []SemanticFact
	for _, fact := range p.facts {
		if fact.outcome == factSatisfied && subjects[fact.subject] {
			facts = append(facts, fact)
		}
	}
	slices.SortStableFunc(facts, func(x, y SemanticFact) int {
		return cmp.Or(cmp.Compare(x.subject.CanonicalRef, y.subject.CanonicalRef), cmp.Compare(x.subject.ArtifactDigest, y.subject.ArtifactDigest), cmp.Compare(x.resultID, y.resultID), cmp.Compare(x.resultDigest, y.resultDigest))
	})
	rows := make([]any, 0, len(facts))
	for _, fact := range facts {
		rows = append(rows, map[string]any{
			fieldSubject: subjectDocument(fact.subject), "native_result_id": fact.resultID, "native_result_digest": fact.resultDigest,
			fieldProducerContract: fact.producer, fieldPredicateDigest: at(p.frame, fieldPredicateProfile, termProfileDigest), "evidence_digests": jsonStrings(fact.evidence),
		})
	}
	return rows
}
