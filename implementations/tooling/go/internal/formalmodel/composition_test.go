package formalmodel

import (
	"slices"
	"strconv"
	"testing"
)

const (
	simulator = "apparatus:a"
	emulator  = "apparatus:b"
	crossed   = "crossings.status"
)

func decimal(value int) string { return strconv.Itoa(value) }

func atoms() set { return refs("act", "target", "observe", "cross") }

func edgePins() []pin {
	return mapped(edgeKinds(), func(kind string) pin { return pin{kind, kind + ":one", "rev1", "digest:one"} })
}

func mixedRecord() apparatusRecord {
	return apparatusRecord{
		scopes: []scope{
			{"participant.alice", "participant-runtime", refs("act")},
			{"action.alice.inspect", "action-family", refs("act")},
			{"nodes.target", "controlled-scope", refs("target")},
			{"observations.status", "observation-source", refs("observe")},
			{crossed, "crossing-boundary", refs("cross")},
		},
		components: []component{
			{simulator, simulationForm, "clock:a", atoms(), refs("conformance:a"), strongSupport},
			{emulator, emulationForm, "clock:b", atoms(), refs("conformance:b"), strongSupport},
		},
		pins:   edgePins(),
		clocks: []clockMap{{pin{"time", "time:one", "rev1", "digest:one"}, pair{"clock:a", "clock:b"}}},
	}
}

func mixedAllocations() []allocation {
	return []allocation{
		{"participant.alice", simulator}, {"nodes.target", emulator}, {"observations.status", emulator}, {crossed, emulator},
	}
}

func mixedPhase() phase {
	connection := exchange{simulator, emulator, crossed}
	return phase{
		ref: "phase:0", members: refs(simulator, emulator), allocations: mixedAllocations(),
		edges:     []edge{{exchange: connection, pins: edgePins(), clocks: pair{"clock:a", "clock:b"}}},
		exchanges: []exchange{connection},
	}
}

func singlePhase(ref, provider string) phase {
	return phase{ref: ref, members: refs(provider), allocations: mapped(mixedAllocations(), func(a allocation) allocation {
		return allocation{a.scope, provider}
	})}
}

func mixedPlanOne(changes ...func(*mixedPlan)) mixedPlan {
	plan := mixedPlan{
		scenario: "scenario:one", policy: "policy:one", plan: "plan:one", entry: "entry:one", run: "run:one",
		mode: mixedMode, loop: "closed-loop", world: "closed-world", membership: "fixed", revision: mixedRevision,
		components: []string{simulator, emulator}, phases: []phase{mixedPhase()}, required: atoms(),
	}
	for _, change := range changes {
		change(&plan)
	}
	return plan
}

func onPhase(change func(*phase)) func(*mixedPlan) {
	return func(p *mixedPlan) { change(&p.phases[0]) }
}

func onRecord(change func(*apparatusRecord)) apparatusRecord {
	record := mixedRecord()
	change(&record)
	return record
}

func admitted(t *testing.T, plan mixedPlan, record apparatusRecord, claim string) {
	t.Helper()
	same(t, plan.admit(record, workLimit), []string{}, claim)
}

func rejected(t *testing.T, plan mixedPlan, record apparatusRecord, reason string) {
	t.Helper()
	if found := plan.admit(record, workLimit); !slices.Contains(found, reason) {
		t.Errorf("admission gives %v, want %q", found, reason)
	}
}

func TestMixedAdmissionResolvesEachScopeKind(t *testing.T) {
	admitted(t, mixedPlanOne(), mixedRecord(), "mixed plan")
	admitted(t, mixedPlanOne(onPhase(func(p *phase) { p.allocations[0].scope = "action.alice.inspect" })), mixedRecord(),
		"action family allocation")
	renamed := mixedPlanOne(func(p *mixedPlan) { p.components[0] = "emulator-brand" }, onPhase(func(p *phase) {
		p.members, p.allocations[0].provider = refs("emulator-brand", emulator), "emulator-brand"
		p.edges[0].source, p.exchanges[0].source = "emulator-brand", "emulator-brand"
	}))
	admitted(t, renamed, onRecord(func(r *apparatusRecord) { r.components[0].ref = "emulator-brand" }), "a name gives no form")
	rejected(t, mixedPlanOne(), onRecord(func(r *apparatusRecord) { r.components[0].form = "unknown" }), "realization-form")
	rejected(t, mixedPlanOne(), onRecord(func(r *apparatusRecord) { r.components[1].form = federatedForm }),
		"nested-profile-required")
}

func TestAlternativeRealizationsHaveSeparateRuns(t *testing.T) {
	for _, provider := range []string{simulator, emulator} {
		alternative := mixedPlanOne(func(p *mixedPlan) {
			p.mode, p.components, p.phases = alternativeMode, []string{provider}, []phase{singlePhase("phase:0", provider)}
			p.entry, p.run = "entry:"+provider, "run:"+provider
		})
		admitted(t, alternative, mixedRecord(), "alternative "+provider)
	}
	rejected(t, mixedPlanOne(func(p *mixedPlan) { p.mode = alternativeMode }), mixedRecord(), "alternative-components")
	rejected(t, mixedPlanOne(func(p *mixedPlan) { p.mode = "undeclared" }), mixedRecord(), "composition-mode")
}

func TestMixedFormsNeedAllocatedProviders(t *testing.T) {
	single := mixedPlanOne(onPhase(func(p *phase) {
		p.allocations, p.edges, p.exchanges = singlePhase("", simulator).allocations, nil, nil
	}))
	rejected(t, single, mixedRecord(), "mixed-forms")
	rejected(t, mixedPlanOne(), onRecord(func(r *apparatusRecord) { r.components[1].form = simulationForm }), "mixed-forms")
}

func TestEachEdgeBindingIsExact(t *testing.T) {
	for index, kind := range edgeKinds() {
		for _, change := range []func(*phase){
			func(p *phase) { p.edges[0].pins = slices.Delete(p.edges[0].pins, index, index+1) },
			func(p *phase) { p.edges[0].pins[index].revision = "stale" },
			func(p *phase) { p.edges[0].pins[index].digest = "wrong" },
		} {
			rejected(t, mixedPlanOne(onPhase(change)), mixedRecord(), "edge-binding")
		}
		check(t, mixedPhase().edges[0].pin(kind).kind == kind, "each kind has one pin")
	}
	rejected(t, mixedPlanOne(onPhase(func(p *phase) { p.edges = nil })), mixedRecord(), "exchange-edge")
	rejected(t, mixedPlanOne(onPhase(func(p *phase) {
		p.edges[0].source, p.edges[0].destination = emulator, simulator
	})), mixedRecord(), "exchange-edge")
	rejected(t, mixedPlanOne(onPhase(func(p *phase) { p.edges[0].clocks = pair{"clock:b", "clock:a"} })), mixedRecord(),
		"clock-mapping")
}

func TestInvalidAllocationsAreRejected(t *testing.T) {
	for reason, change := range map[string]func(*phase){
		"competing-providers":   func(p *phase) { p.allocations = append(p.allocations, allocation{"action.alice.inspect", emulator}) },
		"duplicate-allocation":  func(p *phase) { p.allocations = append(p.allocations, p.allocations[0]) },
		"inactive-provider":     func(p *phase) { p.members = refs(simulator) },
		"unadmitted-member":     func(p *phase) { p.members["apparatus:late"] = true },
		"incomplete-allocation": func(p *phase) { p.allocations = p.allocations[1:] },
		"unresolved-scope":      func(p *phase) { p.allocations[0].scope = "participant.alice.extra" },
	} {
		rejected(t, mixedPlanOne(onPhase(change)), mixedRecord(), reason)
	}
	rejected(t, mixedPlanOne(onPhase(func(p *phase) { p.allocations[0].provider = "apparatus:late" })), mixedRecord(),
		"inactive-provider")
	rejected(t, mixedPlanOne(), onRecord(func(r *apparatusRecord) { delete(r.components[0].supported, "act") }),
		"unsupported-effect")
	rejected(t, mixedPlanOne(), onRecord(func(r *apparatusRecord) { r.components[0].strength = 1 }), "unsupported-effect")
	rejected(t, mixedPlanOne(), onRecord(func(r *apparatusRecord) { r.components[0].evidence = nil }), "support-evidence")
}

func TestAxesAreIndependentAndAllocationHasNoOrder(t *testing.T) {
	for _, loop := range []string{"open-loop", "closed-loop"} {
		for _, world := range []string{"closed-world", "bounded-open-world"} {
			for _, membership := range []string{"fixed", "pre-admitted-dynamic"} {
				plan := mixedPlanOne(func(p *mixedPlan) { p.loop, p.world, p.membership = loop, world, membership })
				admitted(t, plan, mixedRecord(), loop+" "+world+" "+membership)
			}
		}
	}
	rejected(t, mixedPlanOne(func(p *mixedPlan) { p.world = "open" }), mixedRecord(), "axes")
	for allocations := range permutations(mixedAllocations()) {
		admitted(t, mixedPlanOne(onPhase(func(p *phase) { p.allocations = allocations })), mixedRecord(), "allocation order")
	}
}

func TestLimitsAndRevisionAreExplicit(t *testing.T) {
	same(t, mixedPlanOne().admit(mixedRecord(), 1), []string{"work-limit"}, "a small limit refuses the plan")
	rejected(t, mixedPlanOne(func(p *mixedPlan) { p.revision = "sem-234/rev2" }), mixedRecord(), "profile-revision")
	rejected(t, mixedPlanOne(func(p *mixedPlan) { p.run = "" }), mixedRecord(), "identity")
}

func mixedStart(plan mixedPlan) mixedState {
	return mixedState{plan: plan, knowledge: refs(), cut: controlCut{
		ref: "cut:0", participant: alice, episode: "episode:1", controllers: []string{"operator"}, authority: "authority:one",
		policyRevision: "rev1", capability: "capability:1", controlHead: "control:0", crossingHead: "crossing:0",
		authorityStatus: "active", orderScope: "order:one",
	}}
}

func exactPolicy(cut string) projectionDecision {
	return projectionDecision{"policy:one", "rev1", "decision:0", cut, refs(status), refs()}
}

func attempt(state mixedState, changes ...func(*deliveryRequest)) (mixedState, string) {
	request := deliveryRequest{
		edge: exchange{simulator, emulator, crossed}, expected: state.cut,
		crossings: []crossing{openCrossing(func(c *crossing) { c.decision, c.cut = "decision:0", state.cut.ref })},
		policies:  []projectionDecision{exactPolicy(state.cut.ref)}, emitted: refs(status),
		before: "event:0", after: "event:1", order: ordered(pair{"event:0", "event:1"}),
		action: true, actionAdmitted: true, committed: true, result: "delivered",
	}
	for _, change := range changes {
		change(&request)
	}
	return state.deliver(mixedRecord(), request)
}

// denied checks that a refusal has no effect and gives no knowledge.
func denied(t *testing.T, state mixedState, reason string, changes ...func(*deliveryRequest)) {
	t.Helper()
	next, result := attempt(state, changes...)
	same(t, result, reason, "result")
	same(t, next.effects, state.effects, reason+" effects")
	check(t, next.knowledge.equal(state.knowledge), reason+" gives no knowledge")
	same(t, next.history, append(slices.Clone(state.history), reason), reason+" history")
}

func TestAuthorizationPrecedesRouting(t *testing.T) {
	next, result := attempt(mixedStart(mixedPlanOne()))
	same(t, result, "delivered", "exact request")
	same(t, next.effects, []exchange{{simulator, emulator, crossed}}, "one effect")
	check(t, next.knowledge.equal(refs(status)), "projected knowledge")
	denied(t, mixedStart(mixedPlanOne()), "projection-widened",
		func(r *deliveryRequest) { r.emitted = refs(status, "secret-membership") })
	denied(t, mixedStart(mixedPlanOne()), "unadmitted-edge", func(r *deliveryRequest) { r.edge.scope = "nodes.target" })
}

func TestDeliveryNeedsTheExactPolicyDecision(t *testing.T) {
	noOutput := func(r *deliveryRequest) { r.crossings, r.emitted = nil, refs() }
	for _, output := range []func(*deliveryRequest){func(*deliveryRequest) {}, noOutput} {
		for _, change := range []func(*deliveryRequest){
			func(r *deliveryRequest) { r.policies = nil },
			func(r *deliveryRequest) { r.policies[0].policy = "policy:other" },
			func(r *deliveryRequest) { r.policies[0].revision = "wrong" },
			func(r *deliveryRequest) { r.policies[0].cut = "wrong" },
		} {
			denied(t, mixedStart(mixedPlanOne()), "policy-binding", output, change)
		}
		_, result := attempt(mixedStart(mixedPlanOne()), output)
		same(t, result, "delivered", "exact decision")
	}
	other := mixedStart(mixedPlanOne())
	other.cut.authority = "authority:other"
	denied(t, other, "authority-binding")
}

func TestEachStaleCutCoordinateDenies(t *testing.T) {
	for _, change := range []func(*controlCut){
		func(c *controlCut) { c.controllers = []string{"previous-controller"} },
		func(c *controlCut) { c.authority = "old-authority" },
		func(c *controlCut) { c.policyRevision = "old-policy" },
		func(c *controlCut) { c.capability = "old-support" },
		func(c *controlCut) { c.revision = 99 },
		func(c *controlCut) { c.controlHead = "old-control" },
		func(c *controlCut) { c.crossingHead = "old-crossing" },
		func(c *controlCut) { c.participant = "bob" },
		func(c *controlCut) { c.episode = "episode:old" },
		func(c *controlCut) { c.orderScope = "order:old" },
	} {
		denied(t, mixedStart(mixedPlanOne()), "stale", func(r *deliveryRequest) { change(&r.expected) })
	}
}

func TestProviderCannotOverrideControl(t *testing.T) {
	revoked := mixedStart(mixedPlanOne())
	revoked.cut.authorityStatus = "revoked"
	denied(t, revoked, "inactive-authority")
	openLoop := mixedStart(mixedPlanOne(func(p *mixedPlan) { p.loop = "open-loop" }))
	denied(t, openLoop, "open-loop-actuation")
	_, result := attempt(openLoop, func(r *deliveryRequest) { r.action = false })
	same(t, result, "delivered", "open-loop observation")
	denied(t, mixedStart(mixedPlanOne()), "action-denied", func(r *deliveryRequest) { r.actionAdmitted = false })
	for _, controllers := range [][]string{nil, {""}, {"operator", "joint"}} {
		state := mixedStart(mixedPlanOne())
		state.cut.controllers = controllers
		denied(t, state, "controller-authority")
	}
}

func TestPartialOrderNeedsOnlyTheRequiredComparison(t *testing.T) {
	state := mixedStart(mixedPlanOne())
	with := func(pairs ...pair) func(*deliveryRequest) {
		return func(r *deliveryRequest) { r.order = ordered(pairs...) }
	}
	denied(t, state, "unresolved-order", with(pair{"event:0", "concurrent"}, pair{"event:1", "concurrent"}))
	denied(t, state, "invalid-order", with(pair{"event:0", "event:1"}, pair{"event:1", "event:0"}))
	for _, pairs := range [][]pair{
		{{"event:0", "event:1"}, {"unrelated", "other"}}, {{"event:0", "middle"}, {"middle", "event:1"}},
	} {
		_, result := attempt(state, with(pairs...))
		same(t, result, "delivered", "resolved order")
	}
}

func TestAttemptIsNotDelivery(t *testing.T) {
	state := mixedStart(mixedPlanOne())
	unchanged, result := attempt(state, func(r *deliveryRequest) { r.committed = false })
	same(t, result, "commit-failed", "failed store")
	same(t, unchanged, state, "state after a failed store")
	for _, reported := range []string{"failed", "unknown"} {
		next, outcome := attempt(state, func(r *deliveryRequest) { r.result = reported })
		same(t, outcome, reported, "reported result")
		same(t, len(next.effects), 1, "one attempt")
		check(t, next.knowledge.equal(refs()), "an attempt gives no knowledge")
	}
	next, _ := attempt(state)
	denied(t, next, "stale", func(r *deliveryRequest) { r.expected = state.cut })
	denied(t, state, "invalid-result", func(r *deliveryRequest) { r.result = "assumed" })
}

func phasedPlan() mixedPlan {
	return mixedPlanOne(func(p *mixedPlan) {
		p.phases = append(p.phases, singlePhase("phase:1", simulator))
		p.membership = "pre-admitted-dynamic"
		p.transitions = []transition{{"phase:0", "phase:1", "trigger:advance"}}
	})
}

func TestPhaseCommitKeepsIdentityAndKnowledge(t *testing.T) {
	state, _ := attempt(mixedStart(phasedPlan()))
	next, result := state.advance(mixedRecord(), state.cut, "trigger:advance", true)
	same(t, result, "phase-committed", "phase result")
	want := state
	want.phase, want.history = 1, append(slices.Clone(state.history), "phase-committed")
	want.cut.ref, want.cut.crossingHead, want.cut.revision = "cut:2", "crossing:2", 2
	same(t, next, want, "only the phase, the history, and the cut change")
	stale, result := next.advance(mixedRecord(), state.cut, "trigger:advance", true)
	same(t, result, "stale", "stale phase commit")
	same(t, stale.phase, next.phase, "phase after a stale commit")
	_, result = next.advance(mixedRecord(), next.cut, "trigger:advance", true)
	same(t, result, "terminal-phase", "last phase")
}

func TestPhaseCannotSkipItsConditions(t *testing.T) {
	for _, item := range []struct {
		trigger   string
		committed bool
		pending   []string
		want      string
	}{
		{"trigger:unknown", true, nil, "unadmitted-trigger"},
		{"trigger:advance", false, nil, "commit-failed"},
		{"trigger:advance", true, []string{"attempt:pending"}, "in-flight"},
	} {
		state := mixedStart(phasedPlan())
		state.pending = item.pending
		next, result := state.advance(mixedRecord(), state.cut, item.trigger, item.committed)
		same(t, result, item.want, "phase result")
		same(t, next.phase, 0, "phase after a refusal")
	}
	invalid := phasedPlan()
	invalid.phases[1].members["late"] = true
	state := mixedStart(invalid)
	_, result := state.advance(mixedRecord(), state.cut, "trigger:advance", true)
	same(t, result, "invalid-plan", "unadmitted member")
	rejected(t, mixedPlanOne(func(p *mixedPlan) { *p = phasedPlan(); p.transitions = nil }), mixedRecord(), "phase-schedule")
	rejected(t, mixedPlanOne(func(p *mixedPlan) { *p = phasedPlan(); p.membership = "fixed" }), mixedRecord(), "fixed-membership")
}

func TestTrialLineageNeedsANewRun(t *testing.T) {
	target := mixedPlanOne(func(p *mixedPlan) { p.plan, p.entry, p.run = "plan:two", "entry:two", "run:two" })
	lineage, err := linkTrials(mixedPlanOne(), target, mixedRecord())
	check(t, err == nil, "a new run is a valid target")
	same(t, lineage, []string{"entry:one", "run:one", "entry:two", "run:two"}, "lineage")
	scenario, policy := target, target
	scenario.scenario, policy.policy = "different", "different"
	for _, invalid := range []mixedPlan{mixedPlanOne(), scenario, policy} {
		_, err = linkTrials(mixedPlanOne(), invalid, mixedRecord())
		refused(t, err, errTrialLineage, "invalid target")
	}
}

func TestDeclaredLossKeepsTheRequiredComparison(t *testing.T) {
	lossy := mixedPlanOne(onPhase(func(p *phase) { p.edges[0].loss = refs("timing:coarsened") }))
	rejected(t, lossy, mixedRecord(), "unadmitted-loss")
	lossy.allowedLoss = refs("timing:coarsened")
	admitted(t, lossy, mixedRecord(), "declared loss")
	denied(t, mixedStart(lossy), "unresolved-order", func(r *deliveryRequest) { r.order = ordered() })
}
