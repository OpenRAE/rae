package formalmodel

import (
	"testing"
)

const hostOne = "host:1"

func injectOne(changes ...func(*injectRequest)) injectRequest {
	item := injectRequest{
		key: "k1", occurrence: "o1", actor: "researcher", run: "r1", plan: "p1", inject: "release",
		source: "artifact:resolved-1", input: "input:1", targets: []string{hostOne}, order: 10,
	}
	for _, change := range changes {
		change(&item)
	}
	return item
}

func openCut(changes ...func(*injectCut)) injectCut {
	cut := injectCut{true, true, true, true, true, true, true, refs(hostOne, "host:2"), 3}
	for _, change := range changes {
		change(&cut)
	}
	return cut
}

func applied(item injectRequest) injectEvidence {
	return injectEvidence{item, 1, mapped(item.targets, func(target string) targetEvidence {
		return targetEvidence{target, "applied", "readback"}
	})}
}

func injected(t *testing.T, state injectState, item injectRequest) injectState {
	t.Helper()
	next, result := state.admit(item, openCut(), true)
	same(t, result, "admitted", "admission")
	return next
}

func dispatched(t *testing.T, state injectState, item injectRequest) injectState {
	t.Helper()
	next, calls := injected(t, state, item).dispatch(openCut(), true)
	same(t, calls, 1, "external calls")
	return next
}

func settled(t *testing.T) injectState {
	t.Helper()
	return dispatched(t, injectState{}, injectOne()).settle(applied(injectOne()), true)
}

// repeats needs an exact result and no state change.
func repeats(t *testing.T, state injectState, item injectRequest, cut injectCut, want string) {
	t.Helper()
	next, result := state.admit(item, cut, true)
	same(t, result, want, "admission result")
	same(t, next, state, "state after "+want)
}

func TestInjectNeedsNoParticipantOccurrence(t *testing.T) {
	state := injected(t, injectState{}, injectOne())
	same(t, state.records, []injectRecord{{request: injectOne(), phase: "admitted"}}, "records")
	same(t, state.history, []pair{{"o1", "admitted"}}, "history")
}

func TestUnresolvedFactsPreventAdmission(t *testing.T) {
	for _, item := range []struct {
		change func(*injectCut)
		want   string
	}{
		{func(c *injectCut) { c.authorized = false }, "unauthorized"},
		{func(c *injectCut) { c.supported = false }, "ineligible"},
		{func(c *injectCut) { c.asserted = false }, "ineligible"},
		{func(c *injectCut) { c.clockValid = false }, "ineligible"},
		{func(c *injectCut) { c.inputValid = false }, "ineligible"},
		{func(c *injectCut) { c.ordered = false }, "ineligible"},
		{func(c *injectCut) { c.capacity = 0 }, "capacity"},
		{func(c *injectCut) { c.targets = nil }, "targets"},
	} {
		repeats(t, injectState{}, injectOne(), openCut(item.change), item.want)
	}
	next, result := injectState{}.admit(injectOne(), openCut(), false)
	same(t, result, "commit-failed", "failed store")
	same(t, next, injectState{}, "state after a failed store")
}

func TestUnboundRequestIsNotAdmitted(t *testing.T) {
	for _, item := range []struct {
		change func(*injectRequest)
		want   string
	}{
		{func(r *injectRequest) { r.run = "r2" }, "binding"},
		{func(r *injectRequest) { r.plan = "p2" }, "binding"},
		{func(r *injectRequest) { r.inject = "missing" }, "binding"},
		{func(r *injectRequest) { r.source = "artifact:floating" }, "binding"},
		{func(r *injectRequest) { r.targets = nil }, "targets"},
		{func(r *injectRequest) { r.targets = []string{"host:3"} }, "targets"},
		{func(r *injectRequest) { r.targets = []string{hostOne, hostOne} }, "targets"},
		{func(r *injectRequest) { r.head = 1 }, "stale-or-order"},
		{func(r *injectRequest) { r.order = 0 }, "stale-or-order"},
	} {
		repeats(t, injectState{}, injectOne(item.change), openCut(), item.want)
	}
}

func TestInjectRetryUsesItsFirstClaim(t *testing.T) {
	state := injected(t, injectState{}, injectOne())
	closed := openCut(func(c *injectCut) { c.asserted, c.supported = false, false })
	repeats(t, state, injectOne(), closed, "retry")
	repeats(t, state, injectOne(), openCut(func(c *injectCut) { c.authorized = false }), "unauthorized")
	repeats(t, state, injectOne(func(r *injectRequest) { r.input = "input:2" }), openCut(), "key-conflict")
	repeats(t, state, injectOne(func(r *injectRequest) { r.key = "k2" }), openCut(), "occurrence-conflict")
	repeats(t, state, injectOne(func(r *injectRequest) { r.actor = "other" }), openCut(), "occurrence-conflict")
}

func TestScheduleSlotHasOneOccurrence(t *testing.T) {
	state := injected(t, injectState{}, injectOne(func(r *injectRequest) { r.slot = "schedule:1" }))
	second := injectOne(func(r *injectRequest) { r.key, r.occurrence, r.head, r.order, r.slot = "k2", "o2", 1, 20, "schedule:1" })
	repeats(t, state, second, openCut(), "slot-conflict")
	second.slot = ""
	state = injected(t, state, second)
	same(t, []int{len(state.records), state.lastOrder}, []int{2, 20}, "repeated inject")
	stale := injectOne(func(r *injectRequest) { r.key, r.occurrence, r.order = "k3", "o3", 30 })
	repeats(t, state, stale, openCut(), "stale-or-order")
}

func TestQueuedWorkIsCheckedAgain(t *testing.T) {
	for _, change := range []func(*injectCut){
		func(c *injectCut) { c.authorized = false }, func(c *injectCut) { c.asserted = false },
		func(c *injectCut) { c.supported = false }, func(c *injectCut) { c.willing = false },
		func(c *injectCut) { c.clockValid = false }, func(c *injectCut) { c.inputValid = false },
		func(c *injectCut) { c.targets = nil }, func(c *injectCut) { c.capacity = 0 },
	} {
		state, calls := injected(t, injectState{}, injectOne()).dispatch(openCut(change), true)
		same(t, calls, 0, "external calls")
		same(t, state.records[0].phase, "withdrawn", "phase")
		repeats(t, state, injectOne(), openCut(), "retry")
	}
	state := injected(t, injectState{}, injectOne())
	next, calls := state.dispatch(openCut(), false)
	same(t, calls, 0, "calls before the intent commits")
	same(t, next, state, "state after a failed store")
}

func TestFanoutKeepsEachTargetResult(t *testing.T) {
	both := injectOne(func(r *injectRequest) { r.targets = []string{hostOne, "host:2"} })
	basis := map[string]string{"applied": "readback", noEffect: "cessation", unknownEffect: "unresolved"}
	for _, item := range []struct{ first, second, want string }{
		{"applied", "applied", "effect-applied"}, {noEffect, noEffect, "effect-absent"},
		{"applied", noEffect, "known-partial"}, {"applied", unknownEffect, "indeterminate"},
	} {
		evidence := injectEvidence{both, 1, []targetEvidence{
			{hostOne, item.first, basis[item.first]}, {"host:2", item.second, basis[item.second]},
		}}
		record := dispatched(t, injectState{}, both).settle(evidence, true).records[0]
		same(t, record.phase, item.want, "phase")
		same(t, record.results, []targetResult{{hostOne, item.first}, {"host:2", item.second}}, "target results")
	}
}

func TestIncompleteEvidenceStaysIndeterminate(t *testing.T) {
	for _, evidence := range []injectEvidence{
		{},
		{injectOne(), 2, applied(injectOne()).results},
		{injectOne(func(r *injectRequest) { r.input = "changed" }), 1, applied(injectOne()).results},
		{injectOne(), 1, nil},
		{injectOne(), 1, []targetEvidence{{"host:2", "applied", "readback"}}},
		{injectOne(), 1, []targetEvidence{{hostOne, "applied", "readback"}, {hostOne, "applied", "readback"}}},
		{injectOne(), 1, []targetEvidence{{hostOne, "applied", "queued"}}},
		{injectOne(), 1, []targetEvidence{{hostOne, noEffect, "cancel-ack"}}},
	} {
		state := dispatched(t, injectState{}, injectOne()).settle(evidence, true)
		same(t, state.records[0].phase, "indeterminate", "phase")
		same(t, state.settle(applied(injectOne()), true), state, "late evidence")
		next, calls := state.dispatch(openCut(), true)
		same(t, calls, 0, "repeated call")
		same(t, next, state, "state after a repeated dispatch")
		repeats(t, state, injectOne(), openCut(), "retry")
		_, result := state.reserve(deliveryClaim{"o1", "briefing", ""}, "", true)
		same(t, result, "denied", "delivery of an uncertain effect")
	}
	active := dispatched(t, injectState{}, injectOne())
	same(t, active.settle(applied(injectOne()), false), active, "result with a failed store")
}

func TestDeliveryNeedsTheExactResultAndControl(t *testing.T) {
	state := settled(t)
	for _, item := range []struct {
		claim      deliveryClaim
		expected   string
		authorized bool
	}{
		{deliveryClaim{"o1", "briefing", ""}, "", false}, {deliveryClaim{"other", "briefing", ""}, "", true},
		{deliveryClaim{"o1", "briefing", "edge"}, "", true}, {deliveryClaim{"o1", "briefing", "c2"}, "c1", true},
	} {
		next, result := state.reserve(item.claim, item.expected, item.authorized)
		same(t, result, "denied", "inexact delivery")
		same(t, next, state, "state after an inexact delivery")
	}
	claim := deliveryClaim{"o1", "briefing", "c1"}
	reserved, result := state.reserve(claim, "c1", true)
	same(t, result, "reserved", "exact delivery")
	same(t, reserved.records, state.records, "a delivery does not repeat the inject")
	repeated, result := reserved.reserve(claim, "c1", true)
	same(t, result, "retry", "repeated delivery")
	same(t, repeated, reserved, "state after a repeated delivery")
}

func TestSuccessNeedsTheRequiredDelivery(t *testing.T) {
	state, claim := settled(t), deliveryClaim{"o1", "briefing", ""}
	check(t, state.succeeded(), "the world effect is complete")
	check(t, !state.succeeded(claim), "a missing delivery prevents success")
	state, _ = state.reserve(claim, "", true)
	check(t, !state.succeeded(claim), "a reservation is not a receipt")
	same(t, state.acknowledge(claim, "queued"), state, "queued delivery")
	same(t, state.acknowledge(deliveryClaim{"o2", "briefing", ""}, "sink-ack"), state, "receipt with no claim")
	received := state.acknowledge(claim, "sink-ack")
	check(t, received.succeeded(claim), "the sink receipt completes the delivery")
	same(t, received.records, state.records, "a receipt does not change the world effect")
	check(t, len(received.participantObservation) == 0, "a receipt is not an observation")
}

func TestSecondOccurrenceNeedsItsOwnDelivery(t *testing.T) {
	controlled, open := deliveryClaim{"o1", "briefing", "c1"}, deliveryClaim{"o1", "briefing", ""}
	state, _ := settled(t).reserve(controlled, "c1", true)
	state, _ = state.reserve(open, "", true)
	state = state.acknowledge(open, "sink-ack")
	second := injectOne(func(r *injectRequest) { r.key, r.occurrence, r.head, r.order = "k2", "o2", state.head, 20 })
	state = dispatched(t, state, second).settle(applied(second), true)
	next, result := state.reserve(deliveryClaim{"o2", "briefing", "c1"}, "c1", true)
	same(t, result, "delivery-conflict", "reused control edge")
	same(t, next, state, "state after a reused control edge")
	check(t, state.succeeded(), "the second effect is complete")
	check(t, !state.succeeded(open), "an old receipt does not complete a new occurrence")
}

// TestBoundedSequencesMakeOneCall checks each sequence of four actions.
func TestBoundedSequencesMakeOneCall(t *testing.T) {
	const actions = 4
	for code := range actions * actions * actions * actions {
		state, calls := injected(t, injectState{}, injectOne()), 0
		for step, rest := 0, code; step < 4; step, rest = step+1, rest/actions {
			before, made := state, 0
			switch rest % actions {
			case 0:
				state, _ = state.admit(injectOne(), openCut(), true)
			case 1:
				state, _ = state.admit(injectOne(func(r *injectRequest) { r.key = "k2" }), openCut(), true)
			case 2:
				state, made = state.dispatch(openCut(), true)
			default:
				state = state.settle(injectEvidence{}, true)
			}
			calls += made
			same(t, state.history[:len(before.history)], before.history, "history prefix")
			same(t, state.records[0].request, injectOne(), "first claim")
			check(t, len(state.records) == 1 && calls <= 1, "one claim and one call")
		}
	}
}
