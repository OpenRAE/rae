package formalmodel

import (
	"testing"
)

func newOperation() operation { return must(admitOperation(nil, nil, true)) }

func started() operation { return must(newOperation().start()) }

func bools() []bool { return []bool{false, true} }

func known(effects string, satisfying bool) effectEvidence {
	return effectEvidence{effects: effects, quiescent: true, validated: true, satisfying: satisfying}
}

func TestAdmissionNeedsSupportAndWillingness(t *testing.T) {
	interrupt := refs("interrupt")
	for _, item := range []struct {
		supported set
		willing   bool
	}{{nil, true}, {interrupt, false}, {nil, false}} {
		_, err := admitOperation(interrupt, item.supported, item.willing)
		refused(t, err, errAdmission, "admission")
	}
	_, err := admitOperation(interrupt, interrupt, true)
	check(t, err == nil, "a supported guarantee is admitted")
}

func TestClosedAdmissionDoesNotInterruptWork(t *testing.T) {
	want := started()
	want.closed = true
	same(t, started().stopAdmission(), want, "running operation")
	_, err := newOperation().stopAdmission().start()
	refused(t, err, errAdmission, "start after the admission closes")
}

func TestCancellationBeforeDispatchHasNoInvocation(t *testing.T) {
	early := must(newOperation().supervise("supervisor", "requested", true))
	same(t, []any{early.state, early.invocations, early.actor, early.supervisor, early.audit},
		[]any{cancelled, 0, "author", "supervisor", []string{cancelled}}, "cancelled operation")
	_, err := early.start()
	refused(t, err, errAdmission, "start after the cancellation")
}

func TestCancellationReplyIsNotAResult(t *testing.T) {
	for _, reply := range []string{"requested", "accepted", "refused", "unsupported"} {
		requested := must(started().supervise("operator", reply, true))
		check(t, requested.state == running && !requested.quiescent && len(requested.audit) == 0, reply+" changes no state")
		terminal := must(requested.settle(effectEvidence{effects: noEffect, validated: true}, true, 0))
		check(t, terminal.state == indeterminate && terminal.quarantined, reply+" gives no quiescence evidence")
	}
	_, err := started().supervise("operator", "done", true)
	refused(t, err, errDisposition, "unknown reply")
	unchanged, err := started().supervise("other", "requested", false)
	refused(t, err, errAuthorization, "supervision without authority")
	same(t, unchanged, started(), "operation after a refused request")
}

func TestResultNeedsEffectEvidence(t *testing.T) {
	supervised := must(started().supervise("operator", "accepted", true))
	for _, effects := range []string{noEffect, partialEffect, completeEffect, unknownEffect} {
		for _, quiescent := range bools() {
			for _, validated := range bools() {
				for _, satisfying := range bools() {
					for _, cancel := range bools() {
						evidence := effectEvidence{effects, quiescent, validated, satisfying}
						checkSettlement(t, supervised, evidence, cancel)
					}
				}
			}
		}
	}
	_, err := started().settle(known("invented", true), false, 0)
	refused(t, err, errSettlement, "unknown effect value")
}

func checkSettlement(t *testing.T, supervised operation, evidence effectEvidence, cancel bool) {
	t.Helper()
	resolved := evidence.quiescent && evidence.validated && evidence.effects != unknownEffect
	want := failed
	switch {
	case !resolved:
		want = indeterminate
	case cancel:
		want = cancelled
	case evidence.satisfying && evidence.effects != partialEffect:
		want = succeeded
	}
	result := must(supervised.settle(evidence, cancel, 0))
	same(t, result.state, want, "result state")
	same(t, result.quarantined, !resolved, "quarantine")
	same(t, result.audit, []string{want}, "audit")
	same(t, result.invocations, 1, "invocations")
	same(t, result.actor, supervised.actor, "actor")
}

func TestSnapshotRevisionFollowsKnownEffects(t *testing.T) {
	requested := must(started().supervise("operator", "accepted", true))
	partial := must(requested.settle(known(partialEffect, false), true, 0))
	same(t, []any{partial.state, partial.effects, partial.revision}, []any{cancelled, partialEffect, 1}, "partial cancellation")
	noop := must(started().settle(known(noEffect, true), false, 0))
	same(t, []any{noop.state, noop.revision}, []any{succeeded, 0}, "validated no-op")
}

func TestOnlyOneTerminalResultCommits(t *testing.T) {
	completed := must(started().settle(known(completeEffect, true), false, 0))
	same(t, must(completed.supervise("operator", "requested", true)), completed, "supervision after the result")
	unchanged, err := completed.settle(known(noEffect, false), true, 1)
	refused(t, err, errTerminal, "second result")
	same(t, unchanged, completed, "operation after a second result")
	requested := must(started().supervise("operator", "accepted", true))
	same(t, must(requested.supervise("operator", "accepted", true)), requested, "repeated request")
	same(t, must(requested.settle(known(completeEffect, true), false, 0)).state, succeeded, "completion before the cancellation")
	uncertain := must(requested.settle(effectEvidence{effects: unknownEffect, validated: true}, false, 0))
	_, err = uncertain.settle(known(completeEffect, true), false, 0)
	refused(t, err, errTerminal, "late completion")
	unchanged, err = started().settle(known(completeEffect, true), false, 99)
	refused(t, err, errStale, "stale revision")
	same(t, unchanged, started(), "operation after a stale result")
}

func TestLostAcknowledgmentKeepsAnAtomicCut(t *testing.T) {
	before := started()
	after := must(before.settle(known(completeEffect, true), false, 0))
	same(t, must(publish(before, after, false, false)), publication{before, before, true}, "lost commit")
	same(t, must(publish(before, after, true, false)), publication{after, before, true}, "lost acknowledgment")
	same(t, must(publish(before, after, true, true)), publication{after, after, false}, "acknowledged commit")
	_, err := publish(before, after, false, true)
	refused(t, err, errCommit, "acknowledgment without a commit")
}

func TestDeadlineIsMonotonic(t *testing.T) {
	for now, want := range map[int]bool{14: false, 15: true, 16: true} {
		same(t, must(deadlineExpired(10, now, 5)), want, "deadline")
	}
	for _, invalid := range [][3]int{{10, 9, 5}, {10, 11, 0}} {
		_, err := deadlineExpired(invalid[0], invalid[1], invalid[2])
		refused(t, err, errDuration, "duration")
	}
}

func TestDurabilityGivesNoPermission(t *testing.T) {
	facts := continuation{
		quiescent: true, continuity: true, allocated: true, clean: true, safetyProved: true, effects: noEffect, attemptsLeft: 1,
	}
	for _, action := range []string{"retry", "resume", "new-trial"} {
		for _, durable := range bools() {
			facts.durable = durable
			check(t, !facts.allows(action), action+" needs permission")
		}
		permitted := facts
		permitted.permitted = true
		check(t, permitted.allows(action), action+" with each fact")
		permitted.effects = unknownEffect
		check(t, !permitted.allows(action), action+" with unknown effects")
		permitted.effects, permitted.quiescent = noEffect, false
		check(t, !permitted.allows(action), action+" before quiescence")
	}
}

func TestEachContinuationNeedsItsEvidence(t *testing.T) {
	facts := continuation{permitted: true, quiescent: true, effects: partialEffect, attemptsLeft: 1}
	check(t, !facts.allows("resume"), "resume needs continuity")
	for _, allocated := range bools() {
		for _, clean := range bools() {
			facts.allocated, facts.clean = allocated, clean
			same(t, facts.allows("new-trial"), allocated && clean, "a new trial needs allocation and a clean state")
		}
	}
	for _, posture := range []string{"disallow", "idempotent", "reset", "compensate"} {
		facts.posture, facts.safetyProved, facts.attemptsLeft = posture, false, 1
		check(t, !facts.allows("retry"), posture+" needs safety evidence")
		facts.safetyProved = true
		same(t, facts.allows("retry"), posture != "disallow", posture+" with safety evidence")
		facts.attemptsLeft = 0
		check(t, !facts.allows("retry"), posture+" needs an attempt")
	}
}

func TestContextsNeverRetargetAnOperation(t *testing.T) {
	for _, names := range [][2]string{{"a", "b"}, {"b", "a"}} {
		first, second := names[0], names[1]
		state := must(must(must(engine{}.open(first)).dispatch("operation", first)).open(second))
		same(t, must(state.dispatch("operation", first)), state, "replayed dispatch")
		_, err := state.open(first)
		refused(t, err, errContext, "repeated context")
		_, err = state.dispatch("operation", second)
		refused(t, err, errRebinding, "retargeted operation")
		_, err = state.dispatch("other", second)
		refused(t, err, errReserved, "reserved resources")
		next := must(must(state.retire(first, cleanup{verified: true})).dispatch("other", second))
		same(t, next.bindings, map[string]string{"operation": first, "other": second}, "bindings")
		same(t, next.reservation, second, "reservation")
		_, err = next.dispatch("late", first)
		refused(t, err, errContext, "retired context")
	}
}

func TestOnlyVerifiedCleanupReleasesTheResources(t *testing.T) {
	state := must(must(must(engine{}.open("a")).open("b")).dispatch("operation", "a"))
	for _, unknown := range bools() {
		for _, active := range bools() {
			for _, verified := range bools() {
				released, err := state.retire("a", cleanup{unknown, active, verified})
				if unknown || active || !verified {
					refused(t, err, errRelease, "release")
					_, err = released.dispatch("other", "b")
					refused(t, err, errReserved, "dispatch after a refused release")
					continue
				}
				same(t, must(released.dispatch("other", "b")).reservation, "b", "reservation")
			}
		}
	}
}
