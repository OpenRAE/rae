package formalmodel

import (
	"slices"
	"testing"
)

const (
	alice         = "alice"
	aliceAudience = "participant:alice"
	hiddenAnswer  = "hidden-answer"
	status        = "status"
)

func egressPolicy() projectionDecision {
	return projectionDecision{
		policy: "participant-egress", revision: "rev1", ref: "decision.cut-1", cut: "state-cuts.1",
		visible: refs(status), declassified: refs(),
	}
}

func openCrossing(changes ...func(*crossing)) crossing {
	item := crossing{
		participant: alice, audience: aliceAudience, order: 1, kind: disclosure, source: status, value: "ready",
		revision: "rev1", decision: "decision.cut-1", cut: "state-cuts.1",
		authorized: true, admitted: true, visible: true, marked: true, supported: true, valid: true,
	}
	for _, change := range changes {
		change(&item)
	}
	return item
}

func hidden(value string) crossing {
	return openCrossing(func(c *crossing) { c.order, c.source, c.value, c.visible = 2, hiddenAnswer, value, false })
}

func bind(policy projectionDecision) func(*crossing) {
	return func(c *crossing) { c.revision, c.decision, c.cut = policy.revision, policy.ref, policy.cut }
}

func isDisclosed(t *testing.T, item crossing, decisions ...projectionDecision) bool {
	t.Helper()
	visible, err := disclosed(item, decisions)
	if err != nil {
		t.Fatal(err)
	}
	return visible
}

func history(t *testing.T, items []crossing, audience string, decisions ...projectionDecision) []delivered {
	t.Helper()
	projected, err := projectHistory(items, decisions, alice, audience)
	if err != nil {
		t.Fatal(err)
	}
	return projected
}

func noninterferes(t *testing.T, comparison flowComparison, left, right [][]crossing) bool {
	t.Helper()
	comparison.participant, comparison.audience = alice, aliceAudience
	holds, err := comparison.noninterference(left, right)
	if err != nil {
		t.Fatal(err)
	}
	return holds
}

func inspectsLeftSecret(seen []delivered) string {
	if slices.ContainsFunc(seen, func(item delivered) bool { return item.value == "left-secret" }) {
		return "inspect"
	}
	return "continue"
}

func TestUndeliveredHighVariationDoesNotInterfere(t *testing.T) {
	low := openCrossing()
	left, right := [][]crossing{{low, hidden("left-secret")}}, [][]crossing{{low, hidden("right-secret")}}
	fixed := flowComparison{decisions: []projectionDecision{egressPolicy()}}
	check(t, noninterferes(t, fixed, left, right), "projected histories hide an unauthorized value")
	fixed.strategies = []strategy{inspectsLeftSecret}
	fixed.channel = memory{scope: persistentMemory}
	check(t, noninterferes(t, fixed, left, right), "an adaptive strategy sees no undelivered value")
}

func TestDeliveredHighVariationRefutesTheRelation(t *testing.T) {
	leaky := egressPolicy()
	leaky.revision, leaky.ref, leaky.cut = "rev-leaky", "decision.leaky", "state-cuts.leaky"
	leaky.visible = refs(status, hiddenAnswer)
	low := openCrossing(bind(leaky))
	secret := func(value string) crossing {
		return openCrossing(bind(leaky), func(c *crossing) { c.order, c.source, c.value = 2, hiddenAnswer, value })
	}
	left, right := []crossing{low, secret("left-secret")}, []crossing{low, secret("right-secret")}
	same(t, inspectsLeftSecret(history(t, left, aliceAudience, leaky)), "inspect", "left choice")
	same(t, inspectsLeftSecret(history(t, right, aliceAudience, leaky)), "continue", "right choice")
	comparison := flowComparison{
		decisions: []projectionDecision{leaky}, strategies: []strategy{inspectsLeftSecret},
		channel: memory{scope: persistentMemory},
	}
	check(t, !noninterferes(t, comparison, [][]crossing{left}, [][]crossing{right}), "a delivered secret interferes")
}

func TestNondeterminismComparesEachBoundedHistory(t *testing.T) {
	low := openCrossing()
	extra := openCrossing(func(c *crossing) { c.order, c.value = 2, "done" })
	comparison := flowComparison{decisions: []projectionDecision{egressPolicy()}}
	single := [][]crossing{{low}}
	check(t, noninterferes(t, comparison, [][]crossing{{low}, {low, hidden("ready")}}, single), "equal supports")
	check(t, !noninterferes(t, comparison, [][]crossing{{low}, {low, extra}}, single), "an added low history differs")
}

func TestDeclassificationAppliesOnlyAtItsExactCut(t *testing.T) {
	before, after := egressPolicy(), egressPolicy()
	before.ref, before.cut = "decision.cut-3", "state-cuts.3"
	after.revision, after.ref, after.cut = "rev2", "decision.cut-4", "state-cuts.4"
	after.declassified = refs(hiddenAnswer)
	secret := openCrossing(bind(before), func(c *crossing) {
		c.order, c.source, c.value, c.visible, c.declassification = 3, hiddenAnswer, "secret", false, true
	})
	released := openCrossing(bind(after), func(c *crossing) {
		c.order, c.source, c.value, c.declassification = 4, hiddenAnswer, "released", true
	})
	same(t, history(t, []crossing{secret, released}, aliceAudience, before, after),
		[]delivered{{4, hiddenAnswer, "released"}}, "history after declassification")

	early := openCrossing(bind(after), func(c *crossing) {
		c.order, c.source, c.cut, c.declassification = 9, hiddenAnswer, "state-cuts.9", true
	})
	check(t, !isDisclosed(t, early, before, after), "a later policy does not authorize an earlier crossing")
	concurrent := openCrossing(func(c *crossing) { c.cut = "state-cuts.concurrent-right" })
	check(t, !isDisclosed(t, concurrent, egressPolicy()), "an equal order does not replace an incomparable cut")
}

func TestTwoDecisionsForOneCutAreRefused(t *testing.T) {
	_, err := disclosed(openCrossing(), []projectionDecision{egressPolicy(), egressPolicy()})
	refused(t, err, errAmbiguousDecision, "ambiguous authority")
}

func TestObservationIsRelativeToTheAudience(t *testing.T) {
	item := openCrossing(func(c *crossing) { c.audience = "team:red" })
	check(t, len(history(t, []crossing{item}, aliceAudience, egressPolicy())) == 0, "another audience sees nothing")
	same(t, history(t, []crossing{item}, "team:red", egressPolicy()),
		[]delivered{{1, status, "ready"}}, "the exact audience")
}

func TestEachCrossingGateCanDeny(t *testing.T) {
	for mask := range 1 << 6 {
		gate := func(bit int) bool { return mask&(1<<bit) != 0 }
		item := openCrossing(func(c *crossing) {
			c.authorized, c.admitted, c.visible = gate(0), gate(1), gate(2)
			c.marked, c.supported, c.valid = gate(3), gate(4), gate(5)
		})
		same(t, isDisclosed(t, item, egressPolicy()), mask == 1<<6-1, "only all open gates disclose")
	}
	redacted := openCrossing(func(c *crossing) { c.value, c.authorized = "[REDACTED]", false })
	check(t, !isDisclosed(t, redacted, egressPolicy()), "redaction does not give authority")
	derived := openCrossing(func(c *crossing) { c.kind, c.source, c.admitted = transformation, "derived-status", false })
	check(t, !isDisclosed(t, derived, egressPolicy()), "a transformed value needs a new admission")
}

func TestConcealmentDoesNotRemoveDeliveredKnowledge(t *testing.T) {
	conceal := openCrossing(func(c *crossing) { c.order, c.kind, c.value, c.visible = 2, concealment, "concealed", false })
	revoke := openCrossing(func(c *crossing) { c.order, c.kind, c.value, c.visible = 3, revocation, "revoked", false })
	same(t, history(t, []crossing{openCrossing(), conceal, revoke}, aliceAudience, egressPolicy()),
		[]delivered{{1, status, "ready"}}, "delivered history")
}

func TestOnlyAnAuthorizedResetClearsMemory(t *testing.T) {
	prior, current := []delivered{{1, status, "remembered"}}, []delivered{{1, status, "new-episode"}}
	state, err := informationState(current, memory{prior: prior, scope: persistentMemory})
	check(t, err == nil, "persistent memory is legal")
	same(t, state, slices.Concat(prior, current), "persistent state")
	_, err = informationState(current, memory{prior: prior, scope: resetMemory})
	refused(t, err, errResetAuthority, "reset without authority")
	_, err = informationState(current, memory{prior: prior, scope: persistentMemory, resetAuthority: "reset.alice"})
	refused(t, err, errFalseReset, "persistent memory with a reset claim")
	state, err = informationState(current, memory{prior: prior, scope: resetMemory, resetAuthority: "reset.alice"})
	check(t, err == nil, "authorized reset is legal")
	same(t, state, current, "state after the reset")
}
