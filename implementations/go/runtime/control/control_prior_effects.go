package control

import (
	"context"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func (p *runtimeOwner) loadLivePriorControlEffects(ctx context.Context, baseline binding.RuntimeSnapshotV1, stage *controlStageCut, rows []controlStageOutput) error {
	current := controlChild(stage.document, keyContext)
	effects := []map[string]any{}
	for _, row := range rows {
		payload := controlChild(row.result, keyPayload)
		if payload[keyKind] != controlEffectKind {
			continue
		}
		if payload["originating_principal_ref"] != stage.origin.AdmissionContext().ActorID {
			return provider.ErrConflict
		}
		effects = append(effects, payload)
	}
	if len(effects) == 0 || len(controlList(current["prior_effect_claims"])) == 0 {
		return nil
	}
	participant := controlText(current, keyParticipantAddress)
	histories, _ := baseline.ParticipantControlEvaluationHistory.Value()
	records, err := storeCall(ctx, p, p.store.LoadRecords)
	if err != nil {
		return err
	}
	_, known, err := p.readVerifiedControlHistory(ctx, participant, histories[participant], records)
	if err != nil {
		return err
	}
	stage.priorEffects, err = priorControlEffectProof(current, effects, known, records)
	return err
}

func readPriorControlEffectProof(evaluation controlEvaluation, known map[string]controlEvaluation,
	records map[string]provider.OperationRecord) (*controlContinuationEvidence, error) {
	request, _ := evaluation.request.Document().(map[string]any)
	ids := map[string]bool{}
	for _, raw := range evaluation.Effects.Outcomes {
		outcome, err := transportObject(raw)
		if err != nil {
			return nil, err
		}
		ids[controlText(outcome, keyEffectID)] = true
	}
	effects := []map[string]any{}
	for _, raw := range evaluation.Effects.Requests {
		effect, err := transportObject(raw)
		if err != nil {
			return nil, err
		}
		if ids[controlText(effect, keyEffectID)] {
			effects = append(effects, effect)
		}
	}
	return priorControlEffectProof(controlChild(request, keyContext), effects, known, records)
}

func priorControlEffectProof(current map[string]any, effects []map[string]any, known map[string]controlEvaluation,
	records map[string]provider.OperationRecord) (*controlContinuationEvidence, error) {
	proof := &controlContinuationEvidence{intents: map[string]admission.ControlCommittedIntent{}, outcomes: map[string][]byte{}}
	origins := map[string]controlEvaluation{}
	for _, evaluation := range known {
		if evaluation.Version == controlEvaluationV2Wire && evaluation.Commit.Status == controlCommitted && evaluation.origin != nil {
			origins[evaluation.Commit.Receipt.Reference] = evaluation
		}
	}
	for _, effect := range effects {
		intent, err := priorControlIntent(current, effect, origins, records)
		if err != nil {
			return nil, err
		}
		if intent.Outcome == nil {
			continue
		}
		id := controlText(effect, keyEffectID)
		proof.intents[id], proof.outcomes[id] = intent, intent.Outcome
	}
	return proof, proof.addOutcomeReferences()
}

func priorControlIntent(current, effect map[string]any, origins map[string]controlEvaluation,
	records map[string]provider.OperationRecord) (admission.ControlCommittedIntent, error) {
	key, err := commitmentOf(effect["key"])
	if err != nil {
		return admission.ControlCommittedIntent{}, err
	}
	for id := range records {
		record := retainedOperationAt(records, id)
		if record == nil || record.ClaimIdentity().IdempotencyKey != controlEffectPrefix+key {
			continue
		}
		if proof := matchPriorControlIntent(current, effect, origins, record); proof.Outcome != nil {
			return proof, nil
		}
	}
	return admission.ControlCommittedIntent{}, nil
}

func matchPriorControlIntent(current, effect map[string]any, origins map[string]controlEvaluation, record provider.OperationRecord) admission.ControlCommittedIntent {
	scope := record.AdmissionContext()
	if scope.ParentOperationID == nil || scope.ActorID != effect["originating_principal_ref"] {
		return admission.ControlCommittedIntent{}
	}
	prior := origins[*scope.ParentOperationID]
	if prior.origin == nil || !slices.Contains(prior.Commit.Dispatchable, controlText(effect, keyEffectID)) {
		return admission.ControlCommittedIntent{}
	}
	owner := prior.origin.AdmissionContext()
	if scope.ActorID != owner.ActorID || scope.RunScope != owner.RunScope || scope.TargetScope != owner.TargetScope {
		return admission.ControlCommittedIntent{}
	}
	request, _ := prior.request.Document().(map[string]any)
	before := controlChild(request, keyContext)
	if !sameControlEffectContext(before, current) {
		return admission.ControlCommittedIntent{}
	}
	return readAppliedEffectProof(prior, record, effect)
}

func sameControlEffectContext(before, current map[string]any) bool {
	return sameControlRoot(before, current) && sameWire(before["run"], current["run"]) &&
		sameWire(before[keySubject], current[keySubject]) && before[keyParticipantAddress] == current[keyParticipantAddress] &&
		before[keyEpisodeID] == current[keyEpisodeID] && controlInteger(before["order"]) <= controlInteger(current["order"]) &&
		controlInteger(before["effects_consumed"]) < controlInteger(current["effects_consumed"])
}
