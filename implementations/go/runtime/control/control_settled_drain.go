package control

import (
	"context"
	"slices"
)

type controlSettledDrain struct {
	participant string
	outcomes    []EffectRealization
}

func (p *runtimeOwner) replaySettledControlDrain(ctx context.Context, participant string) ([]EffectRealization, error) {
	view := &p.controlRecords
	view.mu.Lock()
	hasResult := view.settled.participant == participant
	view.mu.Unlock()
	if !hasResult {
		return nil, nil
	}
	cut, err := p.loadControlOperationCut(ctx)
	if err != nil {
		return nil, err
	}
	view.mu.Lock()
	defer view.mu.Unlock()
	if view.cut != cut || view.settled.participant != participant {
		return nil, nil
	}
	return slices.Clone(view.settled.outcomes), nil
}

func (p *runtimeOwner) retainSettledControlDrain(ctx context.Context, participant string, outcomes []EffectRealization) {
	view := &p.controlRecords
	view.mu.Lock()
	canConfirmRevision := view.cut != nil && view.cut.revision != nil
	view.mu.Unlock()
	if !canConfirmRevision || len(outcomes) == 0 || !allRetainedControlOutcomes(outcomes) {
		return
	}
	cut, err := p.loadControlOperationCut(ctx)
	if err != nil || cut.revision == nil {
		return
	}
	settled := p.settledControlOutcomes(ctx, participant, cut)
	if !sameWire(outcomes, settled) {
		return
	}
	confirmed, err := p.loadControlOperationCut(ctx)
	if err != nil || confirmed != cut {
		return
	}
	view.mu.Lock()
	defer view.mu.Unlock()
	if view.cut == cut {
		view.settled = controlSettledDrain{participant, settled}
	}
}

func allRetainedControlOutcomes(outcomes []EffectRealization) bool {
	for _, outcome := range outcomes {
		if outcome.Disposition != controlEffectApplied && outcome.Disposition != stateFailed {
			return false
		}
	}
	return true
}

func (p *runtimeOwner) settledControlOutcomes(ctx context.Context, participant string, cut *controlOperationCut) []EffectRealization {
	state, err := p.loadSnapshot(ctx)
	if err != nil || state.Revision != *cut.revision {
		return nil
	}
	histories, _ := state.Snapshot.ParticipantControlEvaluationHistory.Value()
	history := histories[participant]
	if len(history) > 4096 {
		return nil
	}
	evaluations, _, err := p.readVerifiedControlHistory(ctx, participant, history, cut.records)
	if err != nil {
		return nil
	}
	verified, ordered, err := p.controlHistoryOutcomes(evaluations)
	if err != nil {
		return nil
	}
	positions, err := controlDrainPositions(evaluations, verified)
	if err != nil {
		return nil
	}
	for _, evaluation := range evaluations {
		if !p.collectSettledDrainOperations(ctx, evaluation, verified, &ordered) {
			return nil
		}
	}
	for key := range positions {
		if _, settled := verified[key]; !settled {
			return nil
		}
	}
	return orderedControlDrainOutcomes(positions, verified, ordered)
}

func (p *runtimeOwner) collectSettledDrainOperations(ctx context.Context, evaluation controlEvaluation,
	outcomes map[string]EffectRealization, order *[]string) bool {
	requests, err := orderedControlEffects(controlEvaluationRequests(evaluation))
	if err != nil {
		return false
	}
	for _, intent := range requests {
		if _, found := outcomes[intent.key]; found {
			continue
		}
		outcome, retained, err := p.retainedControlEffectOutcome(ctx, evaluation.origin, intent)
		if err != nil || !retained {
			return false
		}
		outcomes[intent.key] = outcome
		*order = append(*order, intent.key)
	}
	return true
}
