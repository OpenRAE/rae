package formalmodel

import (
	"slices"
)

// This file states the trace predicates of
// specs/formal/participant-runtime/README.md on one abstract runtime trace.

const (
	supportKnown       = "known"
	supportUnknown     = "unknown"
	supportUnsupported = "unsupported"
	claimDisplay       = "display"
	claimBounded       = "bounded"
	claimExact         = "exact"
	basisWallClock     = "wall-clock"
	basisLogicalClock  = "logical-clock"
	basisSerialized    = "backend-serialized"
	conflictNone       = "none"
	conflictReadWrite  = "read-write"
	conflictWriteWrite = "write-write"
	policySerialize    = "serialize"
	policyRetry        = "retry"
	isolationSerial    = "serializable"
	scopeSingle        = "single-object"
	scopeMulti         = "multi-object"
	modeLookahead      = "lookahead"
	modeRollback       = "rollback"
)

type stateWrite struct {
	state             string
	prior, revision   *int
	digest, support   string
	unsupportedUpdate bool
}

type orderClaim struct{ strength, basis string }

type traceEvent struct {
	id, participant, episode string
	sequence                 *int
	writes                   []stateWrite
	claims                   []orderClaim
}

type accessSet struct {
	event         string
	reads, writes set
}

type jointAction struct {
	members                             []string
	access                              []accessSet
	conflict, policy, isolation, scope  string
	order, rollback                     []string
	retryLimit                          *int
	unsupportedDisclosure, exactOverlap bool
}

type timeContext struct {
	mode, strength, basis, clock      string
	lookahead, advance                *int
	rollback                          []string
	unsupportedDisclosure, serialized bool
}

type runtimeTrace struct {
	initial map[string][]int
	events  []traceEvent
	joints  []jointAction
	times   []timeContext
}

func (tr runtimeTrace) ids() set {
	ids := set{}
	for _, event := range tr.events {
		ids[event.id] = true
	}
	return ids
}

// orders reports whether values names each expected member exactly one time.
func orders(values []string, expected set) bool {
	return len(values) == len(expected) && refs(values...).equal(expected)
}

func validTrace(tr runtimeTrace) bool {
	ids := tr.ids()
	return len(tr.events) != 0 && !ids[""] && len(ids) == len(tr.events) &&
		monotoneSequence(tr) && revisionDiscipline(tr) && orderDiscipline(tr) && conflictsOK(tr) && timeManagementOK(tr)
}

func monotoneSequence(tr runtimeTrace) bool {
	last := map[[2]string]int{}
	for _, event := range tr.events {
		if event.participant == "" && event.episode == "" && event.sequence == nil {
			continue
		}
		if event.participant == "" || event.episode == "" || event.sequence == nil {
			return false
		}
		stream := [2]string{event.participant, event.episode}
		if previous, found := last[stream]; found && *event.sequence <= previous {
			return false
		}
		last[stream] = *event.sequence
	}
	return true
}

func revisionDiscipline(tr runtimeTrace) bool {
	revisions := map[string][]int{}
	for state, initial := range tr.initial {
		revisions[state] = slices.Clone(initial)
	}
	for _, event := range tr.events {
		for _, write := range event.writes {
			if !write.disclosed(revisions[write.state]) || !write.advances(revisions[write.state]) {
				return false
			}
			if write.revision != nil {
				revisions[write.state] = append(revisions[write.state], *write.revision)
			}
		}
	}
	return true
}

// disclosed compares a write with its stated support for revisions.
func (w stateWrite) disclosed(revisions []int) bool {
	produces := w.revision != nil || w.digest != ""
	switch w.support {
	case supportKnown:
		return produces && w.prior != nil && slices.Contains(revisions, *w.prior)
	case supportUnknown:
		return produces && w.prior == nil
	default:
		return !produces && w.unsupportedUpdate
	}
}

func (w stateWrite) advances(revisions []int) bool {
	return w.revision == nil || (w.prior == nil || *w.revision > *w.prior) && !slices.Contains(revisions, *w.revision)
}

func orderDiscipline(tr runtimeTrace) bool {
	for _, event := range tr.events {
		for _, claim := range event.claims {
			if claim.basis == "" || claim.basis == basisWallClock && claim.strength != claimDisplay {
				return false
			}
		}
	}
	return true
}

func conflictsOK(tr runtimeTrace) bool {
	return !slices.ContainsFunc(tr.joints, func(j jointAction) bool { return !j.ok(tr.ids()) })
}

func (j jointAction) observedConflict() string {
	conflict := conflictNone
	for i, left := range j.access {
		for _, right := range j.access[i+1:] {
			if len(left.writes.minus(right.writes)) != len(left.writes) {
				return conflictWriteWrite
			}
			if len(left.writes.minus(right.reads)) != len(left.writes) || len(left.reads.minus(right.writes)) != len(left.reads) {
				conflict = conflictReadWrite
			}
		}
	}
	return conflict
}

func (j jointAction) ok(events set) bool {
	members, observed := refs(j.members...), j.observedConflict()
	accessed := make([]string, 0, len(j.access))
	for _, access := range j.access {
		accessed = append(accessed, access.event)
	}
	switch {
	case len(j.members) == 0 || !orders(j.members, members) || !members.within(events) || !orders(accessed, members),
		j.unsupportedDisclosure && j.exactOverlap,
		!j.unsupportedDisclosure && j.conflict != observed,
		len(j.order) != 0 && !orders(j.order, members),
		j.isolation == isolationSerial && len(j.order) == 0:
		return false
	}
	return j.policyOK(events, members, observed)
}

func (j jointAction) policyOK(events, members set, observed string) bool {
	switch j.policy {
	case supportUnsupported:
		return j.unsupportedDisclosure && !j.exactOverlap
	case policySerialize:
		if !orders(j.order, members) {
			return false
		}
	case policyRetry:
		if j.retryLimit == nil || *j.retryLimit < 0 || !refs(j.rollback...).within(events) {
			return false
		}
	default:
		if observed != conflictNone {
			return false
		}
	}
	return j.scope != scopeMulti || observed == conflictNone || len(j.order) != 0 || len(j.rollback) != 0
}

func timeManagementOK(tr runtimeTrace) bool {
	return !slices.ContainsFunc(tr.times, func(c timeContext) bool { return !c.ok(tr.ids()) })
}

func (c timeContext) ok(events set) bool {
	switch {
	case c.basis == "",
		c.unsupportedDisclosure && c.strength == claimExact,
		c.basis == basisWallClock && c.strength != claimDisplay,
		c.strength != claimDisplay && c.clock == "":
		return false
	}
	switch c.mode {
	case basisSerialized:
		return c.serialized && c.basis == basisSerialized && c.clock != ""
	case modeLookahead:
		return c.lookahead != nil && *c.lookahead >= 0 && c.clock != ""
	case "pacing":
		return c.advance != nil && *c.advance > 0 && c.clock != ""
	case modeRollback:
		return len(c.rollback) != 0 && refs(c.rollback...).within(events)
	case "devs", "fmi":
		return c.clock != "" && c.basis != basisWallClock
	default:
		return true
	}
}
