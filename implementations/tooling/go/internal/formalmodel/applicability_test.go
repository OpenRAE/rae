package formalmodel

import (
	"slices"
	"testing"
)

func node(ref, kind string, dependencies ...string) controlNode {
	return controlNode{slot: slot{ref: ref, kind: kind, dependencies: dependencies}, provider: "A", sinks: refs("in")}
}

func optionalNode(ref, kind string, dependencies ...string) controlNode {
	item := node(ref, kind, dependencies...)
	item.slot.optional = true
	return item
}

func resolveEach(item controlNode, _ []slotResult) (slotResult, error) {
	return resolved(item.slot.ref, item.slot.kind, "known"), nil
}

func requires(slots ...string) []obligation {
	return []obligation{{identity: "profile", sinks: refs("in"), slots: slots}}
}

func evaluated(t *testing.T, nodes []controlNode, obligations []obligation, resolve resolver) evaluation {
	t.Helper()
	report, err := evaluateControls(nodes, obligations, resolve, "in", true)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func TestEachObligationIsAccountedForAtItsSink(t *testing.T) {
	egress := node("egress", factKind)
	egress.sinks = refs("out")
	nodes := []controlNode{node("ingress", factKind), egress}
	obligations := append(requires("ingress"), obligation{identity: "output", sinks: refs("out"), slots: []string{"egress"}})
	for _, item := range []struct{ sink, active, inactive string }{{"in", "ingress", "output"}, {"out", "egress", "profile"}} {
		report := must(evaluateControls(nodes, obligations, resolveEach, item.sink, true))
		same(t, report.applicable, []string{item.active}, "applicable slots")
		same(t, report.inapplicable, []string{item.inactive}, "inapplicable obligations")
		same(t, report.blockers, []string{}, "blockers")
	}
}

func TestMissingCoverageIsNotSuccess(t *testing.T) {
	same(t, evaluated(t, nil, requires("missing"), resolveEach).blockers, []string{"coverage:profile"}, "missing slot")
	same(t, evaluated(t, nil, requires(), resolveEach).blockers, []string{"coverage:profile"}, "no slot")
	unknown := []obligation{{identity: "profile", unscoped: true}}
	same(t, evaluated(t, nil, unknown, resolveEach).blockers, []string{"applicability:profile"}, "unknown scope")
	unscoped := node("f", factKind)
	unscoped.unscoped, unscoped.sinks = true, nil
	same(t, evaluated(t, []controlNode{unscoped}, requires("f"), resolveEach).blockers,
		[]string{"coverage:profile", "f:unknown"}, "slot with an unknown scope")
	other := []obligation{{identity: "profile", sinks: refs("out")}}
	same(t, evaluated(t, nil, other, resolveEach).blockers, []string{}, "obligation of another sink")
	report := must(evaluateControls(nil, nil, resolveEach, "in", false))
	same(t, report.blockers, []string{"incumbent"}, "incumbent gate")
}

func TestInvocationCarriesFreshPredecessors(t *testing.T) {
	assessment := optionalNode("assessment", adviceKind, "fact")
	assessment.provider = "B"
	nodes := []controlNode{node("fact", factKind), assessment, node("rule", decisionKind, "assessment")}
	payloads := map[string]string{"fact": "influence", "assessment": "deny", "rule": "permit"}
	for ordering := range permutations(nodes) {
		var calls []string
		report := evaluated(t, ordering, requires("rule"), func(item controlNode, inputs []slotResult) (slotResult, error) {
			calls = append(calls, item.provider+":"+item.slot.ref)
			for index, dependency := range item.slot.dependencies {
				same(t, inputs[index].payload, payloads[dependency], "predecessor payload")
				inputs[index].payload = "changed"
			}
			return resolved(item.slot.ref, item.slot.kind, payloads[item.slot.ref]), nil
		})
		same(t, calls, []string{"A:fact", "B:assessment", "A:rule"}, "invocation order")
		check(t, report.required.equal(refs("fact", "assessment", "rule")), "the closure requires each input")
		same(t, report.blockers, []string{}, "required advice is not a veto")
		same(t, report.results[1].payload, "deny", "a provider cannot change a result")
	}
}

func TestOptionalFailureIsIsolated(t *testing.T) {
	failures := map[string]resolver{
		"exception": func(controlNode, []slotResult) (slotResult, error) { return slotResult{}, errResolver },
		"missing":   func(controlNode, []slotResult) (slotResult, error) { return slotResult{}, errAbsent },
		"wrong slot": func(controlNode, []slotResult) (slotResult, error) {
			return slotResult{"forged", adviceKind, "resolved", "K0", ""}, nil
		},
		"wrong kind": func(controlNode, []slotResult) (slotResult, error) {
			return slotResult{"advice", decisionKind, "resolved", "K0", "deny"}, nil
		},
		"failed": func(controlNode, []slotResult) (slotResult, error) {
			return slotResult{"advice", adviceKind, "failed", "K0", ""}, nil
		},
		"stale": func(controlNode, []slotResult) (slotResult, error) {
			return slotResult{"advice", adviceKind, "resolved", "K1", ""}, nil
		},
	}
	advice := optionalNode("advice", adviceKind)
	for name, resolve := range failures {
		optional := evaluated(t, []controlNode{advice}, nil, resolve)
		same(t, optional.blockers, []string{}, name+" optional blockers")
		same(t, optional.lost, []string{"advice"}, name+" lost advice")
		guarded := func(item controlNode, inputs []slotResult) (slotResult, error) {
			check(t, item.slot.ref != "consumer", "a consumer does not run without its input")
			return resolve(item, inputs)
		}
		mandatory := evaluated(t, []controlNode{advice, node("consumer", decisionKind, "advice")}, requires("consumer"), guarded)
		check(t, slices.Contains(mandatory.blockers, "consumer:missing"), name+" blocks the consumer")
		same(t, len(mandatory.results), 2, name+" results")
	}
}

func TestSupportMeetsTheAdmittedLoss(t *testing.T) {
	for _, item := range []struct {
		loss, limit int
		unknown     bool
		accepted    bool
	}{{0, 0, false, true}, {1, 2, false, true}, {2, 1, false, false}, {1, 0, false, false}, {0, 2, true, false}} {
		fact := node("f", factKind)
		fact.loss, fact.allowedLoss, fact.unknownLoss = item.loss, item.limit, item.unknown
		same(t, len(evaluated(t, []controlNode{fact}, requires("f"), resolveEach).blockers) == 0, item.accepted, "loss")
		fact.slot = slot{ref: "f", kind: adviceKind, optional: true}
		same(t, evaluated(t, []controlNode{fact}, nil, resolveEach).blockers, []string{}, "optional loss")
	}
}

func TestFalseTriggerIsAnExplicitResult(t *testing.T) {
	nodes := []controlNode{node("rule", "request")}
	explicit := func(controlNode, []slotResult) (slotResult, error) {
		return resolved("rule", "request", "not-triggered"), nil
	}
	absent := func(controlNode, []slotResult) (slotResult, error) { return slotResult{}, errAbsent }
	same(t, evaluated(t, nodes, requires("rule"), explicit).blockers, []string{}, "explicit result")
	same(t, evaluated(t, nodes, requires("rule"), absent).blockers, []string{"rule:missing"}, "absent result")
}

func TestInvalidSlotGraphsAreRefused(t *testing.T) {
	for _, item := range []struct {
		nodes []controlNode
		want  error
	}{
		{[]controlNode{node("a", factKind, "a")}, errCycle},
		{[]controlNode{node("a", factKind, "absent")}, errDependency},
		{[]controlNode{node("a", factKind), node("a", factKind)}, errSelection},
	} {
		_, err := evaluateControls(item.nodes, nil, resolveEach, "in", true)
		refused(t, err, item.want, "slot graph")
	}
}

func decided(t *testing.T, decision string, effects []phasedEffect, applied ...string) (string, []string) {
	t.Helper()
	result, ready, err := decideEffects([]string{decision}, effects, refs(applied...), true)
	if err != nil {
		t.Fatal(err)
	}
	return result, ready
}

func TestPhaseCannotWeakenTheParentDecision(t *testing.T) {
	for _, decision := range []string{"deny", "withhold"} {
		for _, phase := range []string{"predecessor", "subsequent", "independent"} {
			legacy := audit("parent-decision", phase)
			legacy.kind, legacy.target = decision, parentEffect
			result, ready := decided(t, "permit", []phasedEffect{legacy})
			same(t, result, decision, phase+" parent decision")
			same(t, ready, []string{}, "a decision is not an occurrence")
		}
		result, _ := decided(t, decision, []phasedEffect{audit("prerequisite", "predecessor")})
		same(t, result, decision, "decision with a prerequisite")
	}
}

func TestIndependentAuditHasItsOwnAuthority(t *testing.T) {
	result, ready := decided(t, "deny", []phasedEffect{audit("audit", "independent")})
	same(t, result, "deny", "parent decision")
	same(t, ready, []string{"audit"}, "independent audit")
	for _, change := range []func(*phasedEffect){
		func(e *phasedEffect) { e.unauthorized = true }, func(e *phasedEffect) { e.unsupported = true },
		func(e *phasedEffect) { e.accepts = nil },
	} {
		effect := audit("audit", "independent")
		change(&effect)
		_, ready = decided(t, "deny", []phasedEffect{effect})
		same(t, ready, []string{}, "refused audit")
	}
	result, _, err := decideEffects([]string{"permit"}, nil, nil, false)
	check(t, err == nil && result == "deny", "the incumbent gate denies")
}

func TestPrerequisiteNeedsANewEvaluation(t *testing.T) {
	both := []phasedEffect{audit("review", "predecessor"), audit("followup", "subsequent")}
	unsupported := audit("review", "predecessor")
	unsupported.unsupported = true
	for _, item := range []struct {
		decision string
		effects  []phasedEffect
		applied  []string
		want     string
		ready    []string
	}{
		{"permit", both, nil, "withhold", []string{"review"}},
		{"permit", both, []string{"review"}, "permit", []string{}},
		{"permit", both[1:], []string{parentEffect}, "permit", []string{"followup"}},
		{"deny", both[:1], []string{"review"}, "deny", []string{}},
		{"permit", []phasedEffect{unsupported}, nil, "withhold", []string{}},
	} {
		result, ready := decided(t, item.decision, item.effects, item.applied...)
		same(t, result, item.want, "decision")
		same(t, ready, item.ready, "ready effects")
	}
}

func TestInvalidEffectGraphsAreRefused(t *testing.T) {
	for _, item := range []struct {
		effects []phasedEffect
		want    error
	}{
		{[]phasedEffect{audit("review", "predecessor", parentEffect)}, errCycle},
		{[]phasedEffect{audit("review", "predecessor", "after"), audit("after", "subsequent")}, errCycle},
		{[]phasedEffect{audit("audit", "independent", "unknown")}, errDependency},
		{[]phasedEffect{audit("audit", "independent"), audit("audit", "independent")}, errEffectIdentity},
		{[]phasedEffect{audit("audit", "later")}, errEffectPhase},
	} {
		_, _, err := decideEffects([]string{"permit"}, item.effects, nil, true)
		refused(t, err, item.want, "effect graph")
	}
}

func TestCommitWritesEverythingOrNothing(t *testing.T) {
	initial := controlStore{cells: map[string]int{"participant:A": 0, "participant:B": 0}}
	writes := []cellWrite{{"participant:A", 0, 1, false}, {"participant:B", 0, 2, true}}
	after, result := initial.commit(0, "permit", writes, []string{"audit"}, true)
	same(t, result, "committed", "commit")
	same(t, after, controlStore{1, map[string]int{"participant:A": 1, "participant:B": 2}, []string{"permit"}, []string{"audit"}},
		"committed state")
	denied, _ := initial.commit(0, "deny", writes, []string{"audit"}, true)
	same(t, denied, controlStore{1, map[string]int{"participant:A": 1, "participant:B": 0}, []string{"deny"}, []string{"audit"}},
		"denied state")
	for _, item := range []struct {
		state    controlStore
		writes   []cellWrite
		stored   bool
		want     string
		expected int
	}{
		{initial, writes, false, "commit-failed", 0},
		{after, writes, true, "stale", 0},
		{after, writes, true, "state-conflict", 1},
		{initial, []cellWrite{{"participant:A", 0, 1, false}, {"participant:A", 0, 2, false}}, true, "state-conflict", 0},
		{initial, []cellWrite{{"unknown-scope", 0, 1, false}}, true, "state-conflict", 0},
	} {
		next, refusal := item.state.commit(item.expected, "permit", item.writes, nil, item.stored)
		same(t, refusal, item.want, "refused commit")
		same(t, next, item.state, "state after "+item.want)
	}
}
