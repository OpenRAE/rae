package formalmodel

import (
	"testing"
)

const student = "participant"

func blocking(t *testing.T, slots []slot, results ...slotResult) []string {
	t.Helper()
	reasons, err := compose(slots, results, true)
	if err != nil {
		t.Fatal(err)
	}
	return reasons
}

func TestTeachingDomainJoinLaws(t *testing.T) {
	join := func(left, right set) set { return must(joinTeaching(left, right)) }
	for a := range subsets(coachedHint, workedExample) {
		check(t, join(a, a).equal(a), "join is idempotent")
		for b := range subsets(coachedHint, workedExample) {
			check(t, join(a, b).equal(join(b, a)), "join is commutative")
			check(t, a.within(join(a, b)), "join is an upper bound")
			for c := range subsets(coachedHint, workedExample) {
				check(t, join(join(a, b), c).equal(join(a, join(b, c))), "join is associative")
				check(t, !a.within(b) || join(a, c).within(join(b, c)), "join is monotone")
			}
		}
	}
	_, err := joinTeaching(refs("trusted"), nil)
	refused(t, err, errDomain, "unknown token")
}

func TestInfluenceStaysThroughEachEpisode(t *testing.T) {
	hint, memory := source("hint", coachedHint), source("memory", workedExample)
	proposal := must(deriveInfluence("proposal", hint, memory))
	check(t, proposal.labels.equal(refs(coachedHint, workedExample)), "joined influence")
	check(t, proposal.ancestors.equal(refs("hint", "memory")), "each ancestor")
	next := must(deriveInfluence("next-episode", proposal))
	check(t, next.labels.equal(proposal.labels), "the next episode keeps the influence")
	unknown := memory
	unknown.known = false
	check(t, !must(deriveInfluence("unknown", hint, unknown)).known, "an unknown input gives an unknown result")
	check(t, !must(deriveInfluence("empty")).known, "no input gives no coverage")
	_, err := deriveInfluence("hint", proposal)
	refused(t, err, errFresh, "reused identity")
	other := hint
	other.revision = "sem-233/rev1"
	_, err = deriveInfluence("new", other)
	refused(t, err, errRevision, "other revision")
}

func TestAdviceCannotOverrideAMandatoryFailure(t *testing.T) {
	slots := []slot{{ref: "flow", kind: factKind}, {ref: "budget", kind: decisionKind}, {ref: "monitor", kind: adviceKind, optional: true}}
	for _, failure := range []string{"missing", "unknown", "unsupported", "stale", "failed", "weakened"} {
		flow := resolved("flow", factKind, "known")
		flow.status = failure
		results := []slotResult{flow, resolved("budget", decisionKind, "permit"), resolved("monitor", adviceKind, "permit")}
		for sorted := range permutations(results) {
			same(t, blocking(t, slots, sorted...), []string{"flow:" + failure}, "blocking reasons")
		}
	}
	for _, advice := range []string{"permit", "deny", "withhold", "abstain"} {
		for _, decision := range []string{"permit", "deny", "withhold", "abstain"} {
			want := []string{"budget:" + decision}
			if decision == "permit" {
				want = []string{}
			}
			made := resolved("budget", decisionKind, decision)
			same(t, blocking(t, slots[1:], made, resolved("monitor", adviceKind, advice)), want, "decision with advice")
			same(t, blocking(t, slots[1:], made), want, "decision without advice")
		}
	}
}

func TestFactAndDecisionAreNotInterchangeable(t *testing.T) {
	fact, decision := []slot{{ref: "flow", kind: factKind}}, []slot{{ref: "sink", kind: decisionKind}}
	same(t, blocking(t, fact, resolved("flow", factKind, "known")), []string{}, "resolved fact")
	same(t, blocking(t, fact), []string{"flow:missing"}, "missing fact")
	same(t, blocking(t, decision, resolved("sink", factKind, "permit")), []string{"sink:kind"}, "fact in a decision slot")
	stale := resolved("flow", factKind, "known")
	stale.cut = "K1"
	same(t, blocking(t, fact, stale), []string{"flow:stale"}, "stale fact")
	reasons, err := compose(nil, nil, false)
	check(t, err == nil, "an empty selection is legal")
	same(t, reasons, []string{"incumbent"}, "incumbent gate")
	_, err = compose(fact, []slotResult{resolved("other", factKind, "known")}, true)
	refused(t, err, errBinding, "result for an unknown slot")
}

func TestDependenciesAreAdmittedAndReported(t *testing.T) {
	slots := []slot{{ref: "rule", kind: decisionKind, dependencies: []string{"flow"}}, {ref: "flow", kind: factKind}}
	flow := resolved("flow", factKind, "known")
	flow.status = "unknown"
	same(t, blocking(t, slots, flow, resolved("rule", decisionKind, "permit")),
		[]string{"flow:unknown", "rule:dependency"}, "each blocking reason")
	for _, item := range []struct {
		slots []slot
		want  error
	}{
		{[]slot{{ref: "a", kind: factKind, dependencies: []string{"a"}}}, errCycle},
		{[]slot{{ref: "a", kind: factKind, dependencies: []string{"absent"}}}, errDependency},
		{[]slot{{ref: "a", kind: adviceKind, optional: true}, {ref: "b", kind: decisionKind, dependencies: []string{"a"}}}, errDependency},
		{[]slot{{ref: "a", kind: factKind}, {ref: "a", kind: decisionKind}}, errSelection},
	} {
		_, err := compose(item.slots, nil, true)
		refused(t, err, item.want, "selection")
	}
}

func TestEffectConflictsHaveNoOrder(t *testing.T) {
	route := effect("route-a", "route", "P", "left")
	for requests := range permutations([]effectRequest{route, effect("route-b", "route", "P", "right")}) {
		same(t, effectPlan(requests, nil), "conflict", "two routes")
	}
	transform, mask := effect("edit-a", "transform", "P", student), effect("mask-b", "mask", "P", student)
	transform.content, mask.content = "edit:1", "mask:2"
	same(t, effectPlan([]effectRequest{transform, mask}, ordered(pair{"edit-a", "mask-b"})), "conflict", "two edits")
	changed := route
	changed.content = "changed"
	same(t, effectPlan([]effectRequest{route, route}, nil), "", "repeated request")
	same(t, effectPlan([]effectRequest{route, changed}, nil), "key-conflict", "changed request")
	second := route
	second.slot = 1
	same(t, effectPlan([]effectRequest{route, second}, nil), "unsupported", "two effect slots for one rule")
	same(t, effectPlan([]effectRequest{effect("rule", "callback", "P", student)}, nil), "unsupported", "unknown effect")
}

func TestDelaysIntersectOnOneClock(t *testing.T) {
	delay := func(rule string, from, to int) effectRequest {
		request := effect(rule, "delay", "P", student)
		request.window = window{from, to}
		return request
	}
	first := delay("delay-a", 10, 20)
	same(t, delayWindow(first, delay("delay-b", 15, 25)), window{15, 20}, "common window")
	same(t, effectPlan([]effectRequest{first, delay("delay-b", 15, 25)}, nil), "", "overlapping delays")
	same(t, effectPlan([]effectRequest{first, delay("delay-b", 21, 25)}, nil), "conflict", "separate delays")
	same(t, effectPlan([]effectRequest{delay("delay-a", 20, 10)}, nil), "invalid-window", "reversed window")
	other := delay("delay-b", 10, 20)
	other.clock = "other"
	same(t, effectPlan([]effectRequest{first, other}, nil), "conflict", "two clocks")
}

func TestEqualEffectsStillNeedAnOrder(t *testing.T) {
	for _, kind := range []string{"transform", "mask", "route", "handoff"} {
		both := []effectRequest{effect("rule-a", kind, "P", student), effect("rule-b", kind, "P", student)}
		for requests := range permutations(both) {
			same(t, effectPlan(requests, nil), "conflict", kind+" without an order")
			same(t, effectPlan(requests, ordered(pair{"rule-a", "rule-b"})), "", kind+" with an order")
		}
	}
}

func TestShutdownIsLastAndIndependenceIsExplicit(t *testing.T) {
	stop, inject := effect("stop", "shutdown", "P", student), effect("hint", "inject", "P", student)
	both := []effectRequest{stop, inject}
	same(t, effectPlan(both, nil), "conflict", "no order")
	same(t, effectPlan(both, ordered(pair{"stop", "hint"})), "conflict", "shutdown first")
	same(t, effectPlan(both, ordered(pair{"hint", "stop"})), "", "shutdown last")
	separate := []effectRequest{inject, effect("other", "inject", "Q", "supervisor")}
	same(t, effectPlan(separate, nil), "conflict", "implicit independence")
	same(t, effectPlan(separate, nil, pair{"other", "hint"}), "", "declared independence")
	same(t, effectPlan(separate, ordered(pair{"hint", "other"}, pair{"other", "hint"})), "invalid-order", "cyclic order")
	same(t, effectPlan(separate, ordered(pair{"hint", "absent"})), "invalid-order", "unknown rule")
}

func claimed(t *testing.T, state controlState, request effectRequest) controlState {
	t.Helper()
	next, result := state.claim(request, guard{})
	same(t, result, "committed", "claim result")
	return next
}

func TestRefusedClaimsChangeNothing(t *testing.T) {
	request := effect("followup", "inject", "P", student)
	for want, at := range map[string]guard{
		"refused": {denied: true}, "stale": {stale: true}, "commit-failed": {storeFailed: true},
	} {
		next, result := newControlState().claim(request, at)
		same(t, result, want, "claim result")
		same(t, next, newControlState(), "state after "+want)
	}
	for _, kind := range []string{"permit", "deny", "withhold"} {
		next, result := newControlState().claim(effect("decision", kind, "P", student), guard{})
		same(t, result, "refused", kind+" is not an occurrence")
		same(t, next, newControlState(), "state after "+kind)
	}
	orphan := request
	orphan.parent = "absent"
	_, result := newControlState().claim(orphan, guard{})
	same(t, result, "unknown-parent", "claim with an unknown parent")
}

func TestReplayDoesNotRepeatAnExternalCall(t *testing.T) {
	request := effect("followup", "inject", "P", student)
	state := claimed(t, newControlState(), request)
	identity := state.claims[0].identity
	check(t, identity != request.subject, "an inject has a fresh identity")
	replayed, result := state.claim(request, guard{})
	same(t, result, "committed", "replayed claim")
	same(t, replayed, state, "state after the replay")
	changed := request
	changed.content = "different"
	_, result = state.claim(changed, guard{})
	same(t, result, "key-conflict", "changed claim")
	for _, at := range []guard{{unfenced: true}, {denied: true}, {stale: true}} {
		next, dispatched := state.dispatch(identity, at)
		same(t, dispatched, "refused", "dispatch result")
		same(t, next, state, "state after a refused dispatch")
	}
	_, err := state.observe(identity, "applied")
	refused(t, err, errRealization, "result before the dispatch")
	state, _ = state.dispatch(identity, guard{})
	for _, outcome := range []string{"indeterminate", "applied"} {
		state = must(state.observe(identity, outcome))
		next, dispatched := state.dispatch(identity, guard{})
		same(t, dispatched, outcome, "repeated dispatch")
		same(t, next, state, "state after a repeated dispatch")
	}
	same(t, state.calls, []string{identity}, "one external call")
	_, err = state.observe(identity, "failed")
	refused(t, err, errRealization, "result after the final result")
}

func TestCausalBudgetIsTheSmallestLimit(t *testing.T) {
	for total := range 3 {
		for depth := range 3 {
			for perRule := range 3 {
				limits := controlLimits{total, depth, perRule}
				state := controlState{limits: limits}
				parent := ""
				for epoch := range 4 {
					request := effect("followup", "inject", "P", student)
					request.epoch, request.parent = epoch, parent
					state, _ = state.claim(request, guard{})
					if len(state.claims) > 0 {
						parent = state.claims[len(state.claims)-1].identity
					}
				}
				same(t, len(state.claims), min(total, depth, perRule), "claims within the limits")
			}
		}
	}
}

func TestTransformedProposalNeedsANewDecision(t *testing.T) {
	transformed := must(deriveInfluence("P2", source("P", coachedHint, workedExample)))
	check(t, transformed.labels.equal(refs(coachedHint, workedExample)), "a transformed proposal keeps its influence")
	same(t, blocking(t, []slot{{ref: "sink", kind: decisionKind}}, resolved("sink", decisionKind, "deny")),
		[]string{"sink:deny"}, "new decision")
	next, _ := newControlState().claim(effect("followup", "transform", "P2", student), guard{denied: true})
	same(t, next, newControlState(), "state after a denied transformation")
}

func TestTeachingInfluenceRequestsAGovernedInject(t *testing.T) {
	proposal := must(deriveInfluence("P", source("H", coachedHint), source("M", workedExample)))
	slots := []slot{{ref: "ifc", kind: factKind}, {ref: "budget", kind: decisionKind}}
	same(t, blocking(t, slots, resolved("ifc", factKind, "known"), resolved("budget", decisionKind, "permit")),
		[]string{}, "admitted request")
	state := claimed(t, newControlState(), effect("hint-followup/1", "inject", proposal.ref, "student"))
	injected := must(deriveInfluence(state.claims[0].identity, proposal, source("reflection")))
	check(t, injected.labels.equal(proposal.labels), "the inject carries the trigger influence")
	state, _ = state.dispatch(state.claims[0].identity, guard{})
	same(t, len(state.calls), 1, "one external call")
}

func securityProfile() flowProfile {
	return flowProfile{
		id: "participant-boundary-flow-policy-v1", revision: "rev1", authority: "sem-233/rev1",
		confidentiality: refs("hidden-condition", unresolvedConfidentiality),
		integrity:       refs("attacker-influence", unresolvedIntegrity),
	}
}

func TestAdversarialObservationKeepsItsInfluence(t *testing.T) {
	profile := securityProfile()
	at := place{"subject", "episode", "exposure", "rev1", "K0"}
	observed := flowValue{
		ref: "A", label: must(profile.label(nil, refs("attacker-influence"))), provenance: refs("source:A"),
		influence: refs("attacker:A"), place: at, supported: true,
	}
	sink := sinkPolicy{
		sink: "observation", destination: "subject", profile: profile.id, revision: profile.revision,
		policy: "exposure", policyRevision: "rev1", cut: "K0", integrity: refs("attacker-influence"),
	}
	strict := sink
	strict.integrity = nil
	proposal := must(profile.derive("P", at, observed))
	check(t, profile.mayFlow(observed, sink, openGates()), "a known influence can flow to an exact sink")
	check(t, proposal.label.integrity.equal(observed.label.integrity), "the proposal keeps the influence")
	check(t, !profile.mayFlow(proposal, strict, openGates()), "a strict sink denies the influence")
	check(t, !profile.mayFlow(observed.withoutLabel(), sink, openGates()), "a missing label denies the flow")

	state := claimed(t, newControlState(), effect("adversarial-exposure/1", "inject", "P", "supervisor"))
	identity := state.claims[0].identity
	prompt := observed
	prompt.ref, prompt.label = "prompt", must(profile.label(refs("hidden-condition"), nil))
	later := place{"supervisor", "episode", "supervisor-only", "rev1", "K1"}
	injected := must(profile.derive(identity, later, proposal, prompt))
	audience := sink
	audience.sink, audience.destination, audience.policy, audience.cut = "inject", "supervisor", "supervisor-only", "K1"
	audience.confidentiality = refs("hidden-condition")
	open := audience
	open.confidentiality = nil
	check(t, injected.label.integrity.equal(proposal.label.integrity), "the inject keeps the influence")
	check(t, profile.mayFlow(injected, audience, openGates()), "the exact audience receives the inject")
	check(t, !profile.mayFlow(injected, open, openGates()), "another audience does not")
	next, _ := state.dispatch(identity, guard{denied: true})
	same(t, len(next.calls), 0, "calls after a denied dispatch")
	next, _ = state.dispatch(identity, guard{})
	same(t, next.calls, []string{identity}, "calls after the dispatch")
}

func TestInjectUsesTheIncumbentProjection(t *testing.T) {
	policy := projectionDecision{"projection", "rev1", "decision:1", "K1", refs("I"), refs()}
	inject := openCrossing(bind(policy), func(c *crossing) { c.audience, c.source, c.value = "supervisor", "I", "prompt" })
	same(t, history(t, []crossing{inject}, "supervisor", policy), []delivered{{1, "I", "prompt"}}, "supervisor history")
	check(t, len(history(t, []crossing{inject}, "subject", policy)) == 0, "the subject sees nothing")
	inject.cut = "K2"
	check(t, len(history(t, []crossing{inject}, "supervisor", policy)) == 0, "another cut gives nothing")
}
