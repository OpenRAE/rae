package conformance

import (
	"context"
	"encoding/json"
	"slices"
	"sync"

	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func (r *Runner) driveMixedComposition(ctx context.Context, harness MixedHarness, c mixedCaseDef, request MixedRequest, configuration MixedConfiguration, result portable.Case) (output portable.Case, err error) {
	output = result
	_, installation, present := mixedProbedInstallation(configuration, c.subject)
	if !present {
		return mixedUnsupported(result, "conformance.mixed-portable-installation-missing"), nil
	}
	if configuration.Runtime.Store == nil || configuration.Runtime.CrossingPolicy == nil || configuration.Identity == nil || configuration.Obligation == "" || c.subject == mixedEdgeSubject && (configuration.Participant == "" || configuration.Episode == "" || configuration.Action.Request == nil) {
		appendFailure(&result, "conformance.mixed-case-failed", c.id)
		return result, nil
	}
	measured := newMixedMeasurement()
	defer func() { recordProbeClosure(&output, measured.cleanup) }()
	measured.configuration = configuration
	measured.declaration = installation.Binding
	if err := r.runMixedComposition(ctx, harness, c, request, measured); err != nil {
		return result, err
	}
	return r.mixedCompositionResult(c, measured, result)
}
func (r *Runner) mixedAdoptCut(ctx context.Context, harness MixedHarness, c mixedCaseDef, request MixedRequest, m *mixedMeasurement) (err error) {
	owner, err := r.openMixed(ctx, m.configuration, newCounts(), newCounts(), nil)
	if err != nil {
		return err
	}

	defer finishProbe(ctx, owner.plane, &err, &m.cleanup)
	snapshot, readErr := owner.plane.Snapshot(ctx, m.configuration.Identity)
	if readErr != nil {
		return readErr
	}

	stateRaw := mapValue(snapshotDocument(snapshot.Snapshot), "time_model_state")
	raw, err := admittedBytes(stateRaw)
	if err != nil {
		return err
	}
	var nominal binding.TimeRuntimeStateV1
	if err = json.Unmarshal(raw, &nominal); err != nil {
		return err
	}
	required := mapValue(mapValue(document(m.declaration), "subject"), "time")
	requested, discriminating, err := mixedRequestedTime(c, m.configuration, required, nominal)
	if err != nil {
		return err
	}
	m.requested = &requested
	if discriminating {
		m.limitations = append(m.limitations, "The requested cut distinguishes the admitted mapping from identity.")
	} else {
		m.limitations = append(m.limitations, "The requested cut does not distinguish the admitted mapping from identity.")
	}
	request.CollectionID = nonce()
	request.TimeState = &requested
	fresh, err := harness.Composition(ctx, request)
	if err != nil {
		return err
	}
	if fresh == nil {
		m.unrealized = true
		return nil
	}
	_, installed, present := mixedProbedInstallation(*fresh, c.subject)
	if !present {
		m.unrealized = true
		return nil
	}
	m.configuration = *fresh
	m.declaration = installed.Binding
	return nil
}
func (r *Runner) executeMixedComposition(ctx context.Context, c mixedCaseDef, m *mixedMeasurement) (err error) {
	condition := &mixedConditionState{}
	after := condition.hook(ctx, c, m.configuration)
	owner, err := r.openMixed(ctx, m.configuration, m.counts, m.componentCounts, after)
	if err != nil {
		return err
	}
	defer finishProbe(ctx, owner.plane, &err, &m.cleanup)
	if err = prepareMixedExecution(ctx, owner, c, m); err != nil {
		return err
	}
	if m.unrealized || len(m.failures) > 0 {
		return nil
	}
	if c.subject == mixedHandoffSubject {
		return driveMixedHandoff(ctx, owner, c, m)
	}
	return executeMixedEdge(ctx, owner, c, m, condition)
}

func executeMixedEdge(ctx context.Context, owner *probeOwner, c mixedCaseDef, m *mixedMeasurement, condition *mixedConditionState) error {
	before, err := owner.capture(ctx, m.configuration.Identity)
	if err != nil {
		return err
	}
	run := mixedRunID(m.configuration.Installation)
	prior := mixedHistory(before.doc, run)
	behavior := participantBehaviorCount(before.doc, m.configuration.Participant)
	m.key = nonce()
	input := m.configuration.Action
	input.Key = m.key
	receipt, callErr := owner.action(ctx, m.configuration.Identity, input)
	read, err := mixedRead(ctx, owner, m.configuration.Identity, receipt, callErr)
	if err != nil {
		return err
	}
	m.calls = m.counts.snapshot()
	order := m.counts.entries()
	afterCut, err := owner.capture(ctx, m.configuration.Identity)
	if err != nil {
		return err
	}
	history := mixedHistory(afterCut.doc, run)
	if len(history) < len(prior) {
		return invalid()
	}
	facts := mixedEdgeFacts{read: read, appended: history[len(prior):], behaviorDelta: participantBehaviorCount(afterCut.doc, m.configuration.Participant) - behavior, componentAdmits: m.componentCounts.snapshot()["participant_runtime.admit_action"], committed: mapValue(before.doc, "time_model_state"), order: order}
	if c.id == "edge-executes" || c.id == mixedEdgeRestart {
		if err = measureMixedReplay(ctx, owner, input, m, &facts); err != nil {
			return err
		}
	}
	condition.judge(c, m)
	judgeMixedEdge(c, m, facts)
	return nil
}
func participantBehaviorCount(snapshot map[string]any, participant string) int {
	rows, _ := mapValue(snapshot, "participant_behavior_history")[participant].([]any)
	return len(rows)
}
func (c *callCounts) entries() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.order)
}
func (r *Runner) mixedRestart(ctx context.Context, harness MixedHarness, request MixedRequest, m *mixedMeasurement) (err error) {
	request.RestartOf = request.CollectionID
	request.CollectionID = nonce()
	fresh, err := harness.Composition(ctx, request)
	if err != nil {
		return err
	}
	if fresh == nil {
		m.unrealized = true
		return nil
	}
	calls := newCounts()
	owner, err := r.openMixed(ctx, *fresh, calls, newCounts(), nil)
	if err != nil {
		return err
	}
	defer finishProbe(ctx, owner.plane, &err, &m.cleanup)
	input := fresh.Action
	input.Key = m.key
	receipt, callErr := owner.action(ctx, fresh.Identity, input)
	replay, err := mixedRead(ctx, owner, fresh.Identity, receipt, callErr)
	if err != nil {
		return err
	}
	m.check(replay.id == m.read.id, "restart-operation-changed")
	m.check(equalValue(replay.reports, m.read.reports) && slices.Equal(replay.responses, m.read.responses) && replay.state == m.read.state, "restart-retained-state-changed")
	m.check(len(calls.snapshot()) == 0, "restart-reissued-service-call")
	return nil
}

func (r *Runner) runMixedComposition(ctx context.Context, harness MixedHarness, c mixedCaseDef, request MixedRequest, m *mixedMeasurement) error {
	if c.bindingVariant != "" {
		if err := r.mixedBindingVariant(ctx, harness, c, request, m); err != nil {
			return err
		}

		return nil
	}
	if c.timeVariant != conditionNominal {
		if err := r.mixedAdoptCut(ctx, harness, c, request, m); err != nil {
			return err
		}
	}
	if !m.unrealized {
		if err := r.executeMixedComposition(ctx, c, m); err != nil {
			return err
		}
		if c.id == mixedEdgeRestart && len(m.failures) == 0 && !m.unrealized {
			if err := r.mixedRestart(ctx, harness, request, m); err != nil {
				return err
			}
		}
	}
	return nil
}

func prepareMixedExecution(ctx context.Context, owner *probeOwner, c mixedCaseDef, m *mixedMeasurement) error {
	if m.requested != nil {
		snapshot, readErr := owner.plane.Snapshot(ctx, m.configuration.Identity)
		if readErr != nil {
			return readErr
		}
		m.check(equalValue(mapValue(snapshotDocument(snapshot.Snapshot), "time_model_state"), document(*m.requested)), "requested-cut-not-realized")
		if len(m.failures) > 0 {
			return nil
		}
	}
	if err := prepareMixed(ctx, owner, m.configuration, c.subject == mixedEdgeSubject); err != nil {
		return err
	}
	m.counts.clear()
	m.componentCounts.clear()
	if c.conditionPoint == conditionBeforeSubmission && c.condition != conditionNominal {
		if m.configuration.ApplyCondition == nil {
			m.unrealized = true
			return nil
		}
		realized, conditionErr := m.configuration.ApplyCondition(ctx, c.condition)
		if conditionErr != nil {
			return conditionErr
		}
		if !realized {
			m.unrealized = true
			return nil
		}
	}
	return nil
}

type mixedConditionState struct {
	sync.Mutex

	attempted, realized bool
	err                 error
}

func (condition *mixedConditionState) hook(ctx context.Context, c mixedCaseDef, configuration MixedConfiguration) func() {
	if c.conditionPoint != conditionAfterGrant {
		return nil
	}
	return func() {
		condition.Lock()
		defer condition.Unlock()
		condition.attempted = true
		if configuration.ApplyCondition == nil {
			condition.err = invalid()
			return
		}
		condition.realized, condition.err = isolated(ctx, func() (bool, error) { return configuration.ApplyCondition(ctx, c.condition) })
	}
}
func (condition *mixedConditionState) judge(c mixedCaseDef, m *mixedMeasurement) {
	condition.Lock()
	attempted, realized, conditionErr := condition.attempted, condition.realized, condition.err
	condition.Unlock()
	if c.conditionPoint == conditionAfterGrant {
		if conditionErr != nil {
			m.check(false, "condition-hook-failed")
		} else if !attempted || !realized {
			m.unrealized = true
		}
	}
}

func measureMixedReplay(ctx context.Context, owner *probeOwner, input ActionInput, m *mixedMeasurement, facts *mixedEdgeFacts) error {
	m.counts.clear()
	replayReceipt, replayErr := owner.action(ctx, m.configuration.Identity, input)
	replay, readErr := mixedRead(ctx, owner, m.configuration.Identity, replayReceipt, replayErr)
	if readErr != nil {
		return readErr
	}
	facts.replay = &replay
	facts.replayCalls = m.counts.snapshot()
	return nil
}
