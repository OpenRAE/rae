package formalmodel

import (
	"slices"
	"testing"
)

func request(state occurrenceState, key, edge string, changes ...func(*controlRequest)) controlRequest {
	item := controlRequest{
		key: key, edge: edge, actor: controllerOf(state.current), state: state.current, revision: state.revision,
		head: len(state.history), order: state.lastOrder + 10, episode: state.episode, policy: state.policy,
		scope: []string{"node"}, evidence: "evidence", completion: "handoff-completion",
	}
	for _, change := range changes {
		change(&item)
	}
	return item
}

func apply(state occurrenceState, item controlRequest) (occurrenceState, string) {
	return state.apply(item, operator(), true)
}

func accept(t *testing.T, state occurrenceState, key, edge string, changes ...func(*controlRequest)) occurrenceState {
	t.Helper()
	next, result := apply(state, request(state, key, edge, changes...))
	same(t, result, "accepted", edge)
	return next
}

// rejects needs an exact reason and no change of the controller state.
func rejects(t *testing.T, state occurrenceState, reason, edge string, changes ...func(*controlRequest)) {
	t.Helper()
	next, result := apply(state, request(state, "candidate", edge, changes...))
	same(t, result, reason, "rejection")
	same(t, []any{next.current, next.revision, next.lastOrder, next.cursor},
		[]any{state.current, state.revision, state.lastOrder, state.cursor}, "controller state after "+reason)
	same(t, next.targets, state.targets, "targets after "+reason)
}

func aimed(target controlTarget) func(*controlRequest) {
	return func(r *controlRequest) { r.target = target }
}

func proposing(name string) func(*controlRequest) {
	return func(r *controlRequest) { r.proposal = name }
}

func TestSameEdgesCompleteTwoCycles(t *testing.T) {
	state := newOccurrenceState()
	for index, edge := range []string{"take", "return", "take", "return"} {
		state = accept(t, state, "h"+decimal(index), edge)
		same(t, state.revision, index+1, "revision")
	}
	at := must(replayControl(state.history, "e1", "p1"))
	same(t, []any{at.current, at.revision}, []any{"A", 4}, "replayed state")
}

func TestReturnDoesNotReviveAStaleRequest(t *testing.T) {
	initial := newOccurrenceState()
	stale := request(initial, "late", "take")
	state := accept(t, accept(t, initial, "h1", "take"), "h2", "return")
	next, result := apply(state, stale)
	same(t, result, "stale-state", "stale request")
	same(t, []any{next.current, next.revision, next.lastOrder}, []any{"A", 2, state.lastOrder}, "state")
	same(t, next.history[:2], state.history, "history prefix")
	same(t, len(next.history), 3, "the rejection is recorded")
}

func TestRetryGivesItsOriginalReceipt(t *testing.T) {
	initial := newOccurrenceState()
	first := request(initial, "key", "take")
	state, _ := apply(initial, first)
	state = accept(t, state, "return", "return")
	changed := first
	changed.order = 99
	restarted := state
	restarted.episode, restarted.policy, restarted.revision, restarted.lastOrder = "e2", "p2", 0, -1
	for _, item := range []struct {
		state   occurrenceState
		request controlRequest
		want    string
	}{
		{state, first, "accepted"}, {state, changed, "identity-conflict"}, {restarted, first, "accepted"},
		{restarted, request(restarted, "key", "take"), "identity-conflict"},
	} {
		next, result := apply(item.state, item.request)
		same(t, result, item.want, "retry")
		same(t, next, item.state, "state after the retry")
	}
	next, result := state.apply(first, controlCaller{"operator", nil}, true)
	same(t, result, "unauthorized", "retry without authority")
	same(t, next, state, "state after an unauthorized retry")
}

func TestAdmittedOrderSelectsTheWinner(t *testing.T) {
	at := func(order int) func(*controlRequest) { return func(r *controlRequest) { r.order = order } }
	initial := newOccurrenceState()
	first := request(initial, "first", "take", at(10))
	for arrival := range permutations([]controlRequest{first, request(initial, "second", "take", at(20))}) {
		state, results := initial.applyBatch(arrival)
		same(t, results, map[string]string{"first": "accepted", "second": "stale-state"}, "ordered group")
		same(t, state.revision, 1, "revision")
	}
	for arrival := range permutations([]controlRequest{first, request(initial, "second", "take", at(10))}) {
		state, results := initial.applyBatch(arrival)
		same(t, results, map[string]string{"first": "ambiguous-order", "second": "ambiguous-order"}, "equal orders")
		same(t, state, initial, "state after equal orders")
	}
}

func TestInvalidOccurrenceKeepsTheController(t *testing.T) {
	for _, item := range []struct {
		change func(*controlRequest)
		want   string
	}{
		{func(r *controlRequest) { r.actor = "supervisor" }, "controller"},
		{func(r *controlRequest) { r.scope = []string{"other-node"} }, "scope"},
		{func(r *controlRequest) { r.scope = nil }, "scope"},
		{func(r *controlRequest) { r.policy = "p2" }, "policy"},
		{func(r *controlRequest) { r.episode = "e2" }, "episode"},
		{func(r *controlRequest) { r.evidence = "" }, "evidence"},
		{func(r *controlRequest) { r.completion = "" }, "completion"},
		{func(r *controlRequest) { r.revision = 9 }, "stale-state"},
		{func(r *controlRequest) { r.head = 9 }, "stale-head"},
		{func(r *controlRequest) { r.order = 2000 }, "validity"},
		{func(r *controlRequest) { r.order = -1 }, "order"},
		{func(r *controlRequest) { r.edge = "undeclared" }, "edge"},
	} {
		rejects(t, newOccurrenceState(), item.want, "take", item.change)
	}
}

func TestTrustedCutControlsEligibility(t *testing.T) {
	for _, item := range []struct {
		change func(*occurrenceState)
		want   string
	}{
		{func(s *occurrenceState) { s.phase = "initializing" }, "episode-state"},
		{func(s *occurrenceState) { s.phase = "terminated" }, "episode-state"},
		{func(s *occurrenceState) { s.revoked = true }, "revoked"},
		{func(s *occurrenceState) { s.tick = 111 }, "validity"},
		{func(s *occurrenceState) { s.clock.epoch = 1 }, "validity"},
		{func(s *occurrenceState) { s.clock.name = "other" }, "validity"},
		{func(s *occurrenceState) { s.historyLimit = 0 }, "exhausted"},
		{func(s *occurrenceState) { s.revision = revisionLimit }, "exhausted"},
	} {
		state := newOccurrenceState()
		item.change(&state)
		rejects(t, state, item.want, "take")
	}
	for _, tick := range []int{90, 110} {
		for _, order := range []int{0, 1000} {
			state := newOccurrenceState()
			state.tick = tick
			accept(t, state, "valid", "take", func(r *controlRequest) { r.order = order })
		}
	}
	broad := newOccurrenceState()
	broad.grant = refs("node", "other-node")
	accept(t, broad, "narrow", "take")
}

func TestScriptIsFiniteAndOrdered(t *testing.T) {
	state := newOccurrenceState()
	state.scripted, state.script = true, []string{"propose", "take"}
	rejects(t, state, "script-step", "take")
	state = accept(t, state, "proposal", "propose", proposing("p"))
	same(t, state.cursor, 1, "cursor")
	state = accept(t, state, "h1", "take")
	rejects(t, state, "script-exhausted", "return")
	free := accept(t, newOccurrenceState(), "proposal", "propose", proposing("p"))
	rejects(t, free, "proposal-identity", "propose", proposing("p"))
	rejects(t, free, "proposal-identity", "propose")
}

func TestProposalHasOneDecision(t *testing.T) {
	state := accept(t, newOccurrenceState(), "p1", "propose", proposing("proposal-1"))
	same(t, []any{state.current, state.revision}, []any{"A", 1}, "a proposal keeps the controller")
	proposal := state.targets[0]
	state = accept(t, state, "h1", "take")
	rejects(t, state, "target", "approve", aimed(controlTarget{actionKind, "proposal-1", 1, "e1", 1}))
	other := proposal
	other.episode = "e2"
	rejects(t, state, "target", "approve", aimed(other))
	state = accept(t, state, "a1", "approve", aimed(proposal))
	same(t, []any{state.current, state.revision, proposal.revision}, []any{"B", 3, 1}, "independent revisions")
	state = accept(t, state, "h2", "return")
	state = accept(t, state, "p2", "propose", proposing("proposal-2"))
	state = accept(t, state, "h3", "take")
	rejects(t, state, "decided-proposal", "approve", aimed(proposal))
	rejects(t, state, "decided-proposal", "deny", aimed(proposal))
	rejects(t, state, "target", "approve", aimed(controlTarget{proposalKind, "future", 1, "e1", 0}))
}

func TestFailedStoreGivesNoReceipt(t *testing.T) {
	state := newOccurrenceState()
	candidate := request(state, "h1", "take")
	unchanged, result := state.apply(candidate, operator(), false)
	same(t, result, "commit-failed", "failed store")
	same(t, unchanged, state, "state after a failed store")
	committed, _ := apply(state, candidate)
	repeated, result := apply(committed, candidate)
	same(t, result, "accepted", "retry after the commit")
	same(t, repeated, committed, "state after the retry")
}

func TestDeliveryJoinsTheExactOccurrence(t *testing.T) {
	state := accept(t, newOccurrenceState(), "p1", "propose", proposing("proposal-1"))
	target := state.targets[0]
	state = accept(t, accept(t, state, "h1", "take"), "d1", "direct", aimed(target))
	first := state.history[len(state.history)-1]
	state = accept(t, accept(t, state, "h2", "return"), "h3", "take")
	state = accept(t, state, "d2", "direct", aimed(target))
	second := state.history[len(state.history)-1]
	check(t, state.joins(second, second.position, "supervisor", "e1"), "exact join")
	check(t, !state.joins(first, second.position, "supervisor", "e1"), "other position")
	check(t, !state.joins(second, second.position, "self", "e1"), "other actor")
	check(t, !state.joins(second, second.position, "supervisor", "e2"), "other episode")
	check(t, !state.joins(state.history[1], 2, "self", "e1"), "a handoff is not a direction")
}

func TestReplayRefusesAChangedHistory(t *testing.T) {
	state := accept(t, accept(t, newOccurrenceState(), "h1", "take"), "h2", "return")
	_, err := replayControl(state.history, "e1", "p2")
	refused(t, err, errPolicyPin, "other policy")
	for _, change := range []func([]controlRecord){
		func(r []controlRecord) { r[1].revision = 99 }, func(r []controlRecord) { r[1].position = 3 },
		func(r []controlRecord) { r[1].state = "B" }, func(r []controlRecord) { r[1].request.order = 0 },
		func(r []controlRecord) { r[1].request.revision = 0 },
	} {
		records := slices.Clone(state.history)
		change(records)
		_, err = replayControl(records, "e1", "p1")
		refused(t, err, errContinuity, "changed record")
	}
}

func TestReplayReadsOnlyItsEpisode(t *testing.T) {
	state := accept(t, newOccurrenceState(), "h1", "take")
	state.episode, state.policy, state.current, state.revision, state.lastOrder = "e2", "p2", "A", 0, -1
	state = accept(t, state, "h2", "take")
	state = accept(t, state, "h3", "return")
	at := must(replayControl(state.history, "e2", "p2"))
	same(t, []any{at.current, at.revision}, []any{"A", 2}, "second episode")
	at = must(replayControl(state.history, "e1", "p1"))
	same(t, []any{at.current, at.revision}, []any{"B", 1}, "first episode")
}

// TestBoundedCyclesKeepTheHistory checks each pattern of six attempts.
func TestBoundedCyclesKeepTheHistory(t *testing.T) {
	for mask := range 1 << 6 {
		state := newOccurrenceState()
		for index := range 6 {
			valid := mask&(1<<index) != 0
			edge := map[string]string{"A": "take", "B": "return"}[state.current]
			candidate := request(state, decimal(index), edge)
			want := state.revision + 1
			if !valid {
				candidate.revision++
				want--
			}
			next, result := apply(state, candidate)
			same(t, result == "accepted", valid, "result")
			same(t, next.revision, want, "revision")
			same(t, next.history[:index], state.history[:index:index], "history prefix")
			at := must(replayControl(next.history, "e1", "p1"))
			same(t, []any{at.current, at.revision}, []any{next.current, next.revision}, "replayed state")
			state = next
		}
	}
}

func TestEachTargetKindResolvesAtTheExactCut(t *testing.T) {
	base := accept(t, accept(t, newOccurrenceState(), "proposal", "propose", proposing("p")), "handoff", "take")
	for _, item := range []struct{ edge, kind string }{
		{"direct", proposalKind}, {"direct", actionKind}, {"direct", controlKind},
		{"intervene", actionKind}, {"intervene", controlKind}, {"intervene", attemptKind},
	} {
		state, target := base, base.targets[0]
		switch item.kind {
		case controlKind:
			target = controlTarget{controlKind, "event:2", 2, "e1", 2}
		case actionKind, attemptKind:
			target = controlTarget{item.kind, "incumbent", 1, "e1", 2}
			state.incumbents = []controlTarget{target}
		}
		next := accept(t, state, "valid", item.edge, aimed(target))
		check(t, next.joins(next.history[2], 3, "supervisor", "e1"), item.edge+" "+item.kind)
		for _, change := range []func(*controlTarget){
			func(c *controlTarget) { c.revision = 99 }, func(c *controlTarget) { c.episode = "e2" },
			func(c *controlTarget) { c.identity = "future" }, func(c *controlTarget) { c.kind = decisionKind },
		} {
			invalid := target
			change(&invalid)
			rejects(t, state, "target", item.edge, aimed(invalid))
		}
	}
}

func TestFutureAndRejectedTargetsGiveNoAuthority(t *testing.T) {
	state := accept(t, newOccurrenceState(), "handoff", "take")
	future := controlTarget{actionKind, "future", 1, "e1", 99}
	state.incumbents = []controlTarget{future}
	rejects(t, state, "target", "direct", aimed(future))
	rejectedState, _ := apply(state, request(state, "future", "direct", aimed(future)))
	rejects(t, rejectedState, "target", "intervene", aimed(controlTarget{controlKind, "event:2", 2, "e1", 2}))
}
