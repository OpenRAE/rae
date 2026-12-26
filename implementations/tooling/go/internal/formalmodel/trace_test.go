package formalmodel

import (
	"iter"
	"slices"
	"strconv"
	"testing"
)

const (
	stateShared = "state.shared"
	stateLocal  = "state.local"
	stateOther  = "state.other"
	clockRef    = "clock.logical"
	eventOne    = "evt-0"
	eventTwo    = "evt-1"
)

func revisionWrites() []stateWrite {
	return []stateWrite{
		{state: stateShared, prior: new(0), revision: new(1), digest: "sha256:known", support: supportKnown},
		{state: stateShared, revision: new(1), digest: "sha256:unknown", support: supportUnknown},
		{state: stateShared, support: supportUnsupported, unsupportedUpdate: true},
	}
}

func orderClaims() []orderClaim {
	return []orderClaim{
		{claimDisplay, basisWallClock}, {"causal", basisLogicalClock}, {"simultaneous", "scheduler"},
		{isolationSerial, basisSerialized}, {"time-management", basisLogicalClock},
	}
}

func access(leftWrites, rightReads, rightWrites set) []accessSet {
	return []accessSet{{event: eventOne, writes: leftWrites}, {event: eventTwo, reads: rightReads, writes: rightWrites}}
}

func jointActions() []jointAction {
	members := []string{eventOne, eventTwo}
	shared, contended := refs(stateShared), access(refs(stateShared), nil, refs(stateShared))
	return []jointAction{
		{members: members, access: access(shared, refs(stateOther), refs(stateLocal)), conflict: conflictNone, policy: conflictNone, isolation: conflictNone, scope: scopeSingle},
		{members: members, access: access(shared, shared, refs(stateLocal)), conflict: conflictReadWrite, policy: policySerialize, isolation: isolationSerial, scope: scopeSingle, order: members},
		{members: members, access: contended, conflict: conflictWriteWrite, policy: policySerialize, isolation: isolationSerial, scope: scopeMulti, order: members},
		{members: members, access: contended, conflict: conflictWriteWrite, policy: policyRetry, isolation: conflictNone, scope: scopeSingle, rollback: members[:1], retryLimit: new(1)},
		{members: members, access: contended, conflict: conflictNone, policy: supportUnsupported, isolation: conflictNone, scope: scopeSingle, unsupportedDisclosure: true},
	}
}

func timeContexts() []timeContext {
	return []timeContext{
		{mode: claimDisplay, strength: claimDisplay, basis: basisWallClock},
		{mode: basisSerialized, strength: claimBounded, basis: basisSerialized, clock: clockRef, serialized: true},
		{mode: modeLookahead, strength: claimBounded, basis: basisLogicalClock, clock: clockRef, lookahead: new(1)},
		{mode: "pacing", strength: claimBounded, basis: basisLogicalClock, clock: clockRef, advance: new(1)},
		{mode: modeRollback, strength: claimBounded, basis: basisLogicalClock, clock: clockRef, rollback: []string{eventOne}},
		{mode: "devs", strength: claimExact, basis: basisLogicalClock, clock: clockRef},
		{mode: "fmi", strength: claimExact, basis: basisLogicalClock, clock: clockRef},
		{mode: claimDisplay, strength: claimDisplay, basis: basisLogicalClock, unsupportedDisclosure: true},
	}
}

func newTrace(length int, write stateWrite, claim orderClaim, joint jointAction, managed timeContext) runtimeTrace {
	tr := runtimeTrace{
		initial: map[string][]int{stateShared: {0}, stateLocal: {0}, stateOther: {0}},
		joints:  []jointAction{joint}, times: []timeContext{managed},
	}
	for i := range length {
		tr.events = append(tr.events, traceEvent{id: "evt-" + strconv.Itoa(i), participant: "participants.alpha", episode: "episodes.main", sequence: new(3*i + 1)})
	}
	tr.events[0].writes = []stateWrite{write}
	tr.events[1].writes = []stateWrite{{state: stateLocal, prior: new(0), revision: new(1), digest: "sha256:local", support: supportKnown}}
	tr.events[1].claims = []orderClaim{claim}
	return tr
}

// traces yields each combination of the permitted variants.
func traces() iter.Seq[runtimeTrace] {
	return func(yield func(runtimeTrace) bool) {
		for variant := range 4 * 3 * 5 * 5 * 8 {
			tr := newTrace(2+variant%4, revisionWrites()[variant/4%3], orderClaims()[variant/12%5], jointActions()[variant/60%5], timeContexts()[variant/300])
			if !yield(tr) {
				return
			}
		}
	}
}

func TestEachPermittedTraceVariantIsValid(t *testing.T) {
	count := 0
	for tr := range traces() {
		count++
		if !validTrace(tr) {
			t.Fatalf("a permitted trace is refused: %+v", tr)
		}
	}
	same(t, count, 2400, "trace variants")
}

type traceViolation struct {
	name   string
	target int
	change func(*runtimeTrace)
}

// The target index selects one of these predicates.
func tracePredicates() []func(runtimeTrace) bool {
	return []func(runtimeTrace) bool{monotoneSequence, revisionDiscipline, orderDiscipline, conflictsOK, timeManagementOK}
}

func streamViolations() []traceViolation {
	write := func(w stateWrite) func(*runtimeTrace) {
		return func(tr *runtimeTrace) { tr.events[0].writes = []stateWrite{w} }
	}
	return []traceViolation{
		{"sequence regression", 0, func(tr *runtimeTrace) { tr.events[1].sequence = tr.events[0].sequence }},
		{"stream without a sequence", 0, func(tr *runtimeTrace) { tr.events[1].sequence = nil }},
		{"sequence without a stream", 0, func(tr *runtimeTrace) { tr.events[1].participant, tr.events[1].episode = "", "" }},
		{"unknown prior revision", 1, write(stateWrite{state: stateShared, prior: new(999), revision: new(1), digest: "sha256:bad", support: supportKnown})},
		{"known write without a result", 1, write(stateWrite{state: stateShared, prior: new(0), support: supportKnown})},
		{"unknown support cites a prior revision", 1, write(stateWrite{state: stateShared, prior: new(0), revision: new(1), digest: "sha256:bad", support: supportUnknown})},
		{"unsupported write without disclosure", 1, write(stateWrite{state: stateShared, support: supportUnsupported})},
		{"unsupported write gives a revision", 1, write(stateWrite{state: stateShared, revision: new(1), digest: "sha256:bad", support: supportUnsupported, unsupportedUpdate: true})},
		{"repeated revision", 1, write(stateWrite{state: stateShared, prior: new(0), revision: new(0), support: supportKnown})},
		{"wall-clock causality", 2, func(tr *runtimeTrace) { tr.events[1].claims = []orderClaim{{"causal", basisWallClock}} }},
		{"order claim without a basis", 2, func(tr *runtimeTrace) { tr.events[1].claims = []orderClaim{{claimDisplay, ""}} }},
	}
}

func jointViolations() []traceViolation {
	contended := access(refs(stateShared), nil, refs(stateShared))
	violation := func(name string, variant int, change func(*jointAction)) traceViolation {
		return traceViolation{name, 3, func(tr *runtimeTrace) {
			joint := jointActions()[variant]
			change(&joint)
			tr.joints = []jointAction{joint}
		}}
	}
	return []traceViolation{
		violation("undisclosed write conflict", 0, func(j *jointAction) { j.access, j.exactOverlap = contended, true }),
		violation("order repeats a member", 1, func(j *jointAction) { j.order = append(slices.Clone(j.order), eventTwo) }),
		violation("member without an access set", 0, func(j *jointAction) { j.access = j.access[:1] }),
		violation("member outside the trace", 0, func(j *jointAction) { j.members, j.access = []string{"other"}, []accessSet{{event: "other"}} }),
		violation("no member", 0, func(j *jointAction) { j.members, j.access = nil, nil }),
		violation("retry without a limit", 3, func(j *jointAction) { j.retryLimit = nil }),
		violation("retry rolls back an unknown event", 3, func(j *jointAction) { j.rollback = []string{"other"} }),
		violation("exact claim over unsupported concurrency", 4, func(j *jointAction) { j.exactOverlap = true }),
		violation("serializable without an order", 2, func(j *jointAction) { j.order = nil }),
		violation("no policy for a conflict", 2, func(j *jointAction) { j.policy = conflictNone }),
		violation("multi-object retry without an order or a rollback", 3, func(j *jointAction) { j.scope, j.rollback = scopeMulti, nil }),
	}
}

func timeViolations() []traceViolation {
	violation := func(name string, variant int, change func(*timeContext)) traceViolation {
		return traceViolation{name, 4, func(tr *runtimeTrace) {
			managed := timeContexts()[variant]
			change(&managed)
			tr.times = []timeContext{managed}
		}}
	}
	return []traceViolation{
		violation("exact wall-clock time", 1, func(c *timeContext) {
			c.strength, c.basis, c.clock, c.serialized = claimExact, basisWallClock, "", false
		}),
		violation("time without a basis", 0, func(c *timeContext) { c.basis = "" }),
		violation("bounded time without a clock", 4, func(c *timeContext) { c.clock = "" }),
		violation("serialized mode without a serial backend", 1, func(c *timeContext) { c.serialized = false }),
		violation("lookahead without a value", 2, func(c *timeContext) { c.lookahead = nil }),
		violation("pacing without an advance", 3, func(c *timeContext) { c.advance = new(0) }),
		violation("rollback without lineage", 4, func(c *timeContext) { c.rollback = nil }),
		violation("rollback of an unknown event", 4, func(c *timeContext) { c.rollback = []string{"other"} }),
		violation("exact claim over unsupported time", 7, func(c *timeContext) { c.strength, c.clock = claimExact, clockRef }),
	}
}

func failedPredicates(tr runtimeTrace) []int {
	var failed []int
	for index, holds := range tracePredicates() {
		if !holds(tr) {
			failed = append(failed, index)
		}
	}
	return failed
}

// TestEachTraceViolationFailsOnlyItsPredicate keeps the predicates independent:
// a violation of one predicate leaves the other predicates true.
func TestEachTraceViolationFailsOnlyItsPredicate(t *testing.T) {
	for _, violation := range slices.Concat(streamViolations(), jointViolations(), timeViolations()) {
		t.Run(violation.name, func(t *testing.T) {
			for tr := range traces() {
				violation.change(&tr)
				if failed := failedPredicates(tr); validTrace(tr) || !slices.Equal(failed, []int{violation.target}) {
					t.Fatalf("failed predicates = %v, want only %d: %+v", failed, violation.target, tr)
				}
			}
		})
	}
}

func TestTraceEventsNeedDistinctIdentities(t *testing.T) {
	check(t, !validTrace(runtimeTrace{}), "an empty trace is invalid")
	for _, id := range []string{"", eventOne} {
		tr := newTrace(3, revisionWrites()[0], orderClaims()[0], jointActions()[0], timeContexts()[0])
		tr.events[2].id = id
		check(t, !validTrace(tr), "an empty or repeated event identity is invalid")
	}
}
