package formalmodel

import (
	"errors"
	"slices"
)

// This file is the bounded model of SEM-230 information flow. See
// specs/formal/participant-semantics/information-flow-control.md.

const (
	disclosure     = "disclosure"
	concealment    = "concealment"
	revocation     = "revocation"
	transformation = "transformation"

	resetMemory      = "episode_local_reset"
	persistentMemory = "persistent_across_episodes"
)

var (
	errAmbiguousDecision = errors.New("policy authority returned two decisions for one exact state cut")
	errResetAuthority    = errors.New("a memory reset requires authority over each visible memory channel")
	errFalseReset        = errors.New("persistent memory must not claim a reset authority")
)

type projectionDecision struct {
	policy, revision, ref, cut string
	visible, declassified      set
}

type crossing struct {
	participant, audience                 string
	order                                 int
	kind, source, value                   string
	revision, decision, cut               string
	authorized, admitted, visible, marked bool
	declassification, supported, valid    bool
}

type delivered struct {
	order         int
	source, value string
}

func exactDecision(item crossing, decisions []projectionDecision) (projectionDecision, bool, error) {
	var found []projectionDecision
	for _, decision := range decisions {
		if decision.cut == item.cut && decision.ref == item.decision && decision.revision == item.revision {
			found = append(found, decision)
		}
	}
	if len(found) > 1 {
		return projectionDecision{}, false, errAmbiguousDecision
	}
	if len(found) == 0 {
		return projectionDecision{}, false, nil
	}
	return found[0], true, nil
}

// disclosed applies the independent gates. Each gate can deny the crossing.
func disclosed(item crossing, decisions []projectionDecision) (bool, error) {
	policy, found, err := exactDecision(item, decisions)
	if err != nil || !found || item.kind == concealment || item.kind == revocation {
		return false, err
	}
	gates := []bool{item.authorized, item.admitted, item.visible, item.marked, item.supported, item.valid}
	if slices.Contains(gates, false) {
		return false, nil
	}
	return policy.visible[item.source] || item.declassification && policy.declassified[item.source], nil
}

// projectHistory keeps the visible occurrences in their declared order.
func projectHistory(items []crossing, decisions []projectionDecision, participant, audience string) ([]delivered, error) {
	ordered := slices.Clone(items)
	slices.SortStableFunc(ordered, func(left, right crossing) int { return left.order - right.order })
	var history []delivered
	for _, item := range ordered {
		if item.participant != participant || item.audience != audience {
			continue
		}
		visible, err := disclosed(item, decisions)
		if err != nil {
			return nil, err
		}
		if visible {
			history = append(history, delivered{item.order, item.source, item.value})
		}
	}
	return history, nil
}

type memory struct {
	prior          []delivered
	scope          string
	resetAuthority string
}

// informationState applies the memory scope. A reset is not equal to forgetting.
func informationState(current []delivered, channel memory) ([]delivered, error) {
	if channel.scope == resetMemory {
		if channel.resetAuthority == "" {
			return nil, errResetAuthority
		}
		return current, nil
	}
	if channel.resetAuthority != "" {
		return nil, errFalseReset
	}
	return slices.Concat(channel.prior, current), nil
}

type strategy func([]delivered) string

type outcome struct {
	history []delivered
	choice  string
}

type flowComparison struct {
	decisions             []projectionDecision
	participant, audience string
	strategies            []strategy
	channel               memory
}

func (c flowComparison) support(runs [][]crossing, choose strategy) ([]outcome, error) {
	var outcomes []outcome
	for _, run := range runs {
		history, err := projectHistory(run, c.decisions, c.participant, c.audience)
		if err != nil {
			return nil, err
		}
		if history, err = informationState(history, c.channel); err != nil {
			return nil, err
		}
		outcomes = append(outcomes, outcome{history, choose(history)})
	}
	return outcomes, nil
}

func covers(left, right []outcome) bool {
	return !slices.ContainsFunc(left, func(item outcome) bool {
		return !slices.ContainsFunc(right, func(other outcome) bool { return equalValues(item, other) })
	})
}

// noninterference compares the finite support sets of two low-equivalent run
// sets. It makes no claim about other runs or strategies.
func (c flowComparison) noninterference(left, right [][]crossing) (bool, error) {
	strategies := c.strategies
	if len(strategies) == 0 {
		strategies = []strategy{func([]delivered) string { return "" }}
	}
	for _, choose := range strategies {
		first, err := c.support(left, choose)
		if err != nil {
			return false, err
		}
		second, err := c.support(right, choose)
		if err != nil {
			return false, err
		}
		if !covers(first, second) || !covers(second, first) {
			return false, nil
		}
	}
	return true, nil
}
