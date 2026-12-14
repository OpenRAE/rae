package conformance

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

type mixedHandoffAttempt struct {
	read          mixedOperationRead
	before, after map[string]any
	calls         map[string]int
}

func driveMixedHandoff(ctx context.Context, owner *probeOwner, c mixedCaseDef, m *mixedMeasurement) error {
	configuration := m.configuration
	run := mixedRunID(configuration.Installation)
	service, ok := owner.plane.(control.MixedRuntimeService)
	if !ok {
		return invalid()
	}
	attempt := func(key string) (mixedHandoffAttempt, error) {
		return measureMixedHandoff(ctx, owner, service, configuration, run, key, m.counts)
	}
	keys := []string{nonce()}
	first, err := attempt(keys[0])
	if err != nil {
		return err
	}
	attempts := []mixedHandoffAttempt{first}
	if c.id == mixedHandoffRepeated {
		if err := prepareMixedRepeatedHandoff(ctx, configuration, m); err != nil {
			return err
		}
		if m.unrealized {
			return nil
		}
		keys = append(keys, nonce())
		for _, key := range []string{keys[1], nonce()} {
			next, attemptErr := attempt(key)
			if attemptErr != nil {
				return attemptErr
			}
			attempts = append(attempts, next)
		}
	}
	var replay *mixedHandoffAttempt
	if c.expectedState == stateSucceeded {
		retried, retryErr := attempt(keys[len(keys)-1])
		if retryErr != nil {
			return retryErr
		}
		replay = &retried
	}
	judgeMixedHandoff(c, m, attempts, replay)
	return nil
}
func judgeMixedHandoff(c mixedCaseDef, m *mixedMeasurement, attempts []mixedHandoffAttempt, replay *mixedHandoffAttempt) {
	subject := mapValue(document(m.declaration), "subject")
	for index, attempt := range attempts {
		for key, count := range attempt.calls {
			m.calls[key] += count
		}
		expected := c.expectedState
		if c.id == mixedHandoffRepeated {
			expected = []string{stateFailed, stateSucceeded, ""}[index]
		}
		if expected != "" {
			judgeMixedTransfer(m, attempt, expected, subject)
		}
	}
	judgeMixedRepeatedHandoff(m, attempts)
	if replay != nil {
		committed := slices.IndexFunc(attempts, func(a mixedHandoffAttempt) bool { return a.read.state == stateSucceeded })
		m.check(committed >= 0 && replay.read.id == attempts[max(committed, 0)].read.id, "handoff-replay-not-exact")
		m.check(mixedEffectCount(replay.calls) == 0, "handoff-replay-called-service")
	}
	if len(attempts) == 0 {
		m.check(false, "handoff-not-attempted")
		return
	}
	m.read = attempts[len(attempts)-1].read
	for _, attempt := range attempts {
		if attempt.read.state == c.expectedState {
			m.read = attempt.read
			break
		}
	}
	starts := 1
	if len(attempts) == 3 {
		starts = 2
	}
	m.expected = map[string]int{callCoordinatorGrant: starts, "transfer.start_operation": starts}
}
func judgeMixedTransfer(m *mixedMeasurement, attempt mixedHandoffAttempt, expected string, subject map[string]any) {
	read := attempt.read
	revision, ok := rational(attempt.before["phase_revision"])
	if !ok || !revision.IsInt() {
		m.check(false, "committed-phase-revision-missing")
		return
	}
	priorRevision := stringNumber(attempt.before["phase_revision"])
	m.check(read.state == expected, "transfer-state")
	m.check(slices.Equal(read.stages(), []string{stageTimeGrant, mixedHandoffSubject, "owner-readback"}), "handoff-stage-inventory")
	transfer, owner := read.stage(mixedHandoffSubject), read.stage("owner-readback")
	m.check(equalValue(transfer["predecessor_history_head"], attempt.before["history_head"]) && stringNumber(transfer["phase_revision"]) == priorRevision, "transfer-not-fenced")
	committed := expected == stateSucceeded
	componentField, ownerField := "source_component_id", "source_owner_ref"
	resulting := priorRevision
	if committed {
		componentField = "destination_component_id"
		ownerField = "destination_owner_ref"
		resulting++
	}
	m.check(owner != nil && owner["owner_component_id"] == subject[componentField] && owner["owner_ref"] == subject[ownerField] && stringNumber(owner["phase_revision"]) == resulting, "owner-readback-coordinate")
	m.check(stringNumber(attempt.after["phase_revision"]) == resulting, "phase-revision")
	m.check(read.postTime, "post-invocation-time-missing")
	if committed {
		m.check(transfer["status"] == "committed", "transfer-not-committed")
	} else {
		m.check(slices.Contains([]string{"stale", stateFailed}, stringValue(transfer, "status")), "transfer-refusal-hidden")
	}
	m.check(attempt.calls["transfer.start_operation"] == 1 && attempt.calls["owner-reader.read_stage"] == 1, "transfer-or-owner-readback-count")
}

func measureMixedHandoff(ctx context.Context, owner *probeOwner, service control.MixedRuntimeService, configuration MixedConfiguration, run, key string, counts *callCounts) (mixedHandoffAttempt, error) {
	before, err := owner.capture(ctx, configuration.Identity)
	if err != nil {
		return mixedHandoffAttempt{}, err
	}
	counts.clear()
	receipt, callErr := service.ApplyMixedRuntime(ctx, configuration.Identity, control.MixedRuntimeRequest{Action: "advance", TransitionID: configuration.Obligation, IdempotencyKey: key})
	read, err := mixedRead(ctx, owner, configuration.Identity, receipt, callErr)
	if err != nil {
		return mixedHandoffAttempt{}, err
	}
	after, err := owner.capture(ctx, configuration.Identity)
	if err != nil {
		return mixedHandoffAttempt{}, err
	}
	return mixedHandoffAttempt{read, mixedCut(before.doc, run), mixedCut(after.doc, run), counts.snapshot()}, nil
}

func judgeMixedRepeatedHandoff(m *mixedMeasurement, attempts []mixedHandoffAttempt) {
	if len(attempts) == 3 {
		first, second, third := attempts[0], attempts[1], attempts[2]
		m.check(second.read.invocation != "" && second.read.invocation != first.read.invocation, "repeated-attempt-reused-invocation")
		m.check(third.calls[callCoordinatorGrant]+third.calls["transfer.start_operation"] == 0, "moved-phase-effect-repeated")
		transition := mapValue(mapValue(document(json.RawMessage(m.configuration.Installation.Profile.JSON())), "transitions"), m.configuration.Obligation)
		m.check(third.before["phase_id"] == transition["target_phase_id"] && transition["target_phase_id"] != nil, "phase-did-not-move")
		m.check(third.read.refusal == fault.Conflict, "moved-phase-not-claim-refused")
		m.check(equalValue(third.before, third.after), "moved-phase-cut-mutated")
	}
}

func prepareMixedRepeatedHandoff(ctx context.Context, configuration MixedConfiguration, m *mixedMeasurement) error {
	if configuration.ApplyCondition == nil {
		m.unrealized = true
		return nil
	}
	realized, conditionErr := configuration.ApplyCondition(ctx, conditionNominal)
	if conditionErr != nil {
		return conditionErr
	}
	if !realized {
		m.unrealized = true
		return nil
	}
	return nil
}
