package processor

// participantHistoryAuthority holds the compiled facts that a behavior
// history check uses. A nil map means that the caller supplied no such
// facts: the checks that need them do not run. A nil scope skips the
// matching address check.
type participantHistoryAuthority struct {
	actions       map[string]participantAction
	outcomes      map[string]participantOutcomeRule
	boundaries    map[string]participantBoundary
	boundaryOrder []string
	actionScope   map[string]bool
	boundaryScope map[string]bool
}

// compiledHistoryAuthority returns every compiled participant fact of a
// model, with address scopes that equal the compiled addresses.
func compiledHistoryAuthority(model *runtimeModel) participantHistoryAuthority {
	authority := participantHistoryAuthority{
		actions: model.participants.actions, outcomes: model.participants.outcomes, boundaries: model.participants.boundaries,
		actionScope: map[string]bool{}, boundaryScope: map[string]bool{},
	}
	for address := range model.participants.actions {
		authority.actionScope[address] = true
	}
	for address := range model.participants.boundaries {
		authority.boundaryScope[address] = true
	}
	for _, resource := range model.view.ParticipantResources {
		if resource.Kind == termObservationBoundary {
			authority.boundaryOrder = append(authority.boundaryOrder, resource.Address)
		}
	}
	return authority
}
