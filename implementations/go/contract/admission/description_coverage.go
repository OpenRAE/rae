package admission

import "slices"

// coverageScope is the boundary of a requested report or of an author scope.
type coverageScope struct {
	scope, kind, profile, universe string
	exclusions                     []string
}

func (s coverageScope) contains(coverage any) bool {
	subject := stringAt(coverage, fieldSubject)
	if !semanticContains(s.scope, subject) || stringAt(coverage, termKind) != s.kind {
		return false
	}
	if s.profile != "" && stringAt(coverage, termProfile) != s.profile || s.universe != "" && stringAt(coverage, "universe") != s.universe {
		return false
	}
	return !slices.ContainsFunc(s.exclusions, func(excluded string) bool {
		return semanticContains(excluded, subject) || semanticContains(subject, excluded)
	})
}

// complete accepts a complete claim only for the exact scope, and only when
// each fact is known, unlimited and from the same window.
func (s coverageScope) complete(description, coverage any) (bool, error) {
	if !s.contains(coverage) || stringAt(coverage, fieldSubject) != s.scope || stringAt(coverage, "status") != "complete" || at(coverage, "recursive") != true ||
		len(array(at(coverage, fieldLimits))) > 0 || len(array(at(description, fieldLimits))) > 0 {
		return false, nil
	}
	facts := array(at(description, fieldFacts))
	if len(facts) == 0 || !equalSet(set(at(coverage, fieldFactIDs)), rowSet(facts, "fact_id")) {
		return false, nil
	}
	source := effectiveProvenance(description, coverage)
	for _, fact := range facts {
		state := stringAt(fact, termState)
		if state != stateKnown && state != stateKnownAbsent || len(array(at(fact, fieldLimits))) > 0 ||
			!matchingFields(effectiveProvenance(description, fact), source, "recorded_at", "window_ref", "operation_ref", "configuration_ref", fieldBasis) {
			return false, nil
		}
	}
	conflict, err := assertionConflict(description)
	return conflict == "" && err == nil, err
}

func (s coverageScope) completeIn(description any) (bool, error) {
	for _, coverage := range array(at(description, fieldCoverage)) {
		if matched, err := s.complete(description, coverage); matched || err != nil {
			return matched, err
		}
	}
	return false, nil
}
