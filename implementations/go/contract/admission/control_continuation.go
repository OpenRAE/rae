package admission

// The runtime supplies immutable source evidence for readback. A new
// publication also supplies the current causal state at its store cut.
type controlContinuationSource interface {
	ControlContinuationSource() (source, current []byte)
}

func (r *controlResolution) validateContinuationSource(record any) error {
	trusted, ok := r.context.(controlContinuationSource)
	if !ok {
		return invalid()
	}
	source, current := trusted.ControlContinuationSource()
	before, err := r.owner.contextDocument(termParticipantControlEvaluationV2, source)
	if err != nil {
		return err
	}
	before, err = r.owner.defaulted(termParticipantControlEvaluationV2, before)
	if err != nil {
		return err
	}
	if !controlContinuationExtendsSource(record, before) {
		return invalid()
	}
	if len(current) == 0 {
		return nil
	}
	now, err := r.fragment(termParticipantControlContextModel, current)
	if err != nil {
		return err
	}
	return controlContinuationBudget(record, now)
}

func controlContinuationExtendsSource(record, source any) bool {
	continuation := at(record, "continuation")
	return at(source, "continuation") == nil && stringAt(source, "commit", "status") == termCommitted &&
		equal(at(continuation, "source_evaluation_id"), at(source, "evaluation_id")) &&
		equal(at(continuation, "source_commit_receipt"), at(source, "commit", "receipt")) &&
		matchingFields(record, source, "request", "invocations", "results", "support", "lost_advice", "state_proposals") &&
		matchingFields(at(record, "effect_plan"), at(source, "effect_plan"), termEffects, "decisions", "incumbent_gate_disposition") &&
		equalSet(rowSet(at(continuation, "realized_claims"), "effect_id"), set(at(record, "effect_plan", "realized_effect_ids")))
}

func controlContinuationBudget(record, current any) error {
	source := at(record, "request", "context")
	if !matchingFields(source, current, "run", "trigger_root", "depth", "participant_address", "episode_id") {
		return invalid()
	}
	eligible := controlAdmittedEffectsV2(record)
	set := controlEffectSet{byKey: map[string][]any{}, newKeys: map[string]bool{}}
	for _, effect := range array(at(record, "effect_plan", termEffects)) {
		if !eligible[stringAt(effect, "effect_id")] {
			continue
		}
		key, err := controlDigest(at(effect, "key"))
		if err != nil {
			return err
		}
		set.byKey[key] = append(set.byKey[key], effect)
	}
	blockers := map[string]bool{}
	if err := set.retained(current, blockers); err != nil {
		return err
	}
	if len(blockers) > 0 {
		return invalid()
	}
	return set.bounds(current, at(record, "request", "selection", "bounds"))
}
