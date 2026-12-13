package control

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const controlContinuationPrefix = "control-effect-continuation:"

type controlContinuationEvidence struct {
	source, current                    []byte
	parentAdmission, parentApplication []byte
	intents                            map[string]admission.ControlCommittedIntent
	outcomes                           map[string][]byte
	refs                               [][]byte
}

type controlContinuationWitness struct {
	liveControlV2Witness

	evidence controlContinuationEvidence
}

func (w controlContinuationWitness) ControlContinuationSource() ([]byte, []byte) {
	return slices.Clone(w.evidence.source), slices.Clone(w.evidence.current)
}

func (w controlContinuationWitness) ControlResolutionSnapshot() admission.ControlResolutionSnapshot {
	snapshot := w.evidence.withEffectProof(w.liveControlV2Witness.ControlResolutionSnapshot())
	snapshot.ParentAdmissionReceipt = w.evidence.parentAdmission
	snapshot.ParentApplicationReceipt = w.evidence.parentApplication
	return snapshot
}

func (e *controlContinuationEvidence) withEffectProof(snapshot admission.ControlResolutionSnapshot) admission.ControlResolutionSnapshot {
	snapshot.CommittedIntents = e.intents
	snapshot.RealizationReceipts = e.outcomes
	snapshot.SafeReferences = append(slices.Clone(snapshot.SafeReferences), e.refs...)
	return snapshot
}

type controlContinuationPlan struct {
	document               map[string]any
	effects                []map[string]any
	admission, application map[string]any
	proof                  controlContinuationEvidence
	claims                 []any
	composition            map[string]any
	dispatch               []string
}

func (p *runtimeOwner) continueRetainedControlEffects(ctx context.Context, participant string, evaluations []controlEvaluation,
	completed map[string]EffectRealization, order *[]string) error {
	known := map[string]controlEvaluation{}
	for _, evaluation := range evaluations {
		known[evaluation.ID] = evaluation
	}
	for _, evaluation := range evaluations {
		if evaluation.Version != controlEvaluationV2Wire || evaluation.Commit.Status != controlCommitted || evaluation.Continuation != nil || len(evaluation.Effects.Requests) == 0 {
			continue
		}
		if err := p.continueControlEffectSource(ctx, participant, evaluation, known, completed, order); err != nil {
			return err
		}
	}
	return nil
}

func (p *runtimeOwner) continueControlEffectSource(ctx context.Context, participant string, source controlEvaluation, known map[string]controlEvaluation,
	completed map[string]EffectRealization, order *[]string) error {
	for range len(source.Effects.Requests) {
		record, err := p.publishControlContinuation(ctx, participant, source, known, completed)
		if err != nil {
			return err
		}
		if record.ID == "" {
			return nil
		}
		known[record.ID] = record
		if err := p.dispatchControlEvaluation(ctx, participant, record, completed, order); err != nil {
			return err
		}
	}
	return nil
}

func (p *runtimeOwner) publishControlContinuation(ctx context.Context, participant string, source controlEvaluation,
	known map[string]controlEvaluation, completed map[string]EffectRealization) (controlEvaluation, error) {
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return controlEvaluation{}, err
	}
	records, err := p.loadControlOperationRecords(ctx)
	if err != nil {
		return controlEvaluation{}, err
	}
	if historyErr := p.verifyControlHistories(ctx, baseline.Snapshot, records); historyErr != nil {
		return controlEvaluation{}, historyErr
	}
	plan, err := p.deriveControlContinuation(ctx, participant, source, known, records)
	if err != nil {
		return controlEvaluation{}, err
	}
	if !plan.hasUndispatchedEffect(completed) {
		return controlEvaluation{}, nil
	}
	id, err := controlContinuationID(source.ID, plan.document)
	if err != nil {
		return controlEvaluation{}, err
	}
	if prior := known[id]; prior.ID != "" {
		return controlEvaluation{}, nil
	}
	return p.commitControlContinuation(ctx, participant, baseline, source, plan, id)
}

func (p *runtimeOwner) deriveControlContinuation(ctx context.Context, participant string, source controlEvaluation,
	known map[string]controlEvaluation, records map[string]provider.OperationRecord) (controlContinuationPlan, error) {
	plan, err := transportObject(source.row["effect_plan"])
	if err != nil {
		return controlContinuationPlan{}, err
	}
	proof := controlContinuationEvidence{intents: map[string]admission.ControlCommittedIntent{}, outcomes: map[string][]byte{}}
	result := controlContinuationPlan{document: plan, proof: proof, effects: []map[string]any{}, claims: []any{}}
	applied, err := result.resolveAppliedEffects(source, known, records)
	if err != nil {
		return controlContinuationPlan{}, err
	}
	origin := retainedControlOrigin(records, source.Commit.Receipt)
	if origin == nil {
		return controlContinuationPlan{}, provider.ErrConflict
	}
	if slices.ContainsFunc(result.effects, func(effect map[string]any) bool { return effect[keyPhase] == "success-dependent" }) {
		result.admission, result.application = p.controlParentEvidence(ctx, participant, origin)
	}
	result.updateEffectPlan(applied)
	composition, err := controlContinuationComposition(source, result.document)
	if err != nil {
		return controlContinuationPlan{}, err
	}
	result.composition = composition
	result.dispatch = controlV2Dispatchable(result.document, result.effects, composition)
	return result, nil
}

func (c *controlContinuationPlan) resolveAppliedEffects(source controlEvaluation, known map[string]controlEvaluation,
	records map[string]provider.OperationRecord) (map[string]bool, error) {
	applied := map[string]bool{}
	for _, raw := range source.Effects.Requests {
		document, err := transportObject(raw)
		if err != nil {
			return nil, err
		}
		c.effects = append(c.effects, document)
		id := controlText(document, keyEffectID)
		intent, body, err := retainedControlAppliedEffect(source, known, records, document)
		if err != nil {
			return nil, err
		}
		if body == nil {
			continue
		}
		fingerprint, err := controlEffectContentDigest(document)
		if err != nil {
			return nil, err
		}
		applied[id] = true
		c.claims = append(c.claims, map[string]any{keyEffectID: id, "key": document["key"], "content_digest": fingerprint})
		c.proof.outcomes[id], c.proof.intents[id] = body, intent
	}
	return applied, nil
}

func retainedControlAppliedEffect(source controlEvaluation, known map[string]controlEvaluation, records map[string]provider.OperationRecord,
	document map[string]any) (admission.ControlCommittedIntent, []byte, error) {
	key, err := commitmentOf(document["key"])
	if err != nil {
		return admission.ControlCommittedIntent{}, nil, err
	}
	for operationID, record := range records {
		if record == nil || record.ClaimIdentity().IdempotencyKey != controlEffectPrefix+key {
			continue
		}
		if id, _ := record.Receipt().OperationId.Value(); id != operationID {
			return admission.ControlCommittedIntent{}, nil, provider.ErrConflict
		}
		result := controlAppliedEffectCandidate(source, known, record, document)
		if result.Outcome != nil {
			return result, result.Outcome, nil
		}
	}
	return admission.ControlCommittedIntent{}, nil, nil
}

func controlAppliedEffectCandidate(source controlEvaluation, known map[string]controlEvaluation, record provider.OperationRecord, document map[string]any) admission.ControlCommittedIntent {
	scope := record.AdmissionContext()
	origin := source.origin.AdmissionContext()
	if scope.ParentOperationID == nil || scope.ActorID != origin.ActorID || scope.TargetScope != origin.TargetScope || scope.RunScope != origin.RunScope {
		return admission.ControlCommittedIntent{}
	}
	id := controlText(document, keyEffectID)
	for _, evaluation := range known {
		if controlEffectBelongsToSource(source, evaluation, *scope.ParentOperationID, id) {
			return readAppliedEffectProof(evaluation, record, document)
		}
	}
	return admission.ControlCommittedIntent{}
}

func readAppliedEffectProof(evaluation controlEvaluation, record provider.OperationRecord, document map[string]any) admission.ControlCommittedIntent {
	state, _ := record.Status().State.Value()
	fingerprint, err := controlEffectDispatchFingerprint(document)
	if err != nil || state != stateSucceeded || record.AdmissionContext().RequestCommitment != fingerprint {
		return admission.ControlCommittedIntent{}
	}
	var value participantProjection
	if json.Unmarshal(provider.OperationData(record).ParticipantResult, &value) != nil || value.Contract != controlEffectRealizationContract {
		return admission.ControlCommittedIntent{}
	}
	raw, err := json.Marshal(evaluation.row)
	if err != nil {
		return admission.ControlCommittedIntent{}
	}
	return admission.ControlCommittedIntent{Evaluation: raw, Outcome: value.Payload}
}

func controlEffectBelongsToSource(source, candidate controlEvaluation, parent, id string) bool {
	return candidate.Commit.Status == controlCommitted && candidate.Commit.Receipt.Reference == parent && slices.Contains(candidate.Commit.Dispatchable, id) &&
		(candidate.ID == source.ID || candidate.Continuation != nil && candidate.Continuation.SourceID == source.ID)
}

func (c *controlContinuationPlan) updateEffectPlan(applied map[string]bool) {
	plan := c.document
	plan["parent_applied"], plan["parent_admission_receipt"], plan["parent_application_receipt"] = c.application != nil, c.admission, c.application
	if c.admission == nil {
		plan["parent_admission_receipt"] = nil
	}
	if c.application == nil {
		plan["parent_application_receipt"] = nil
	}
	var realized []string
	outcomes := []json.RawMessage{}
	for _, effect := range c.effects {
		id := controlText(effect, keyEffectID)
		if applied[id] {
			realized = append(realized, id)
			outcomes = append(outcomes, c.proof.outcomes[id])
		}
	}
	plan["realized_effect_ids"], plan["effect_outcomes"] = append([]string{}, realized...), outcomes
	base := controlPlanBase(controlList(plan["decisions"]), controlText(plan, "incumbent_gate_disposition"))
	plan["parent_disposition"], plan["runnable_effect_ids"] = scheduleControlEffects(c.effects, base, applied, c.admission != nil, c.application != nil)
}

func scheduleControlEffects(effects []map[string]any, base string, applied map[string]bool, admitted, appliedParent bool) (string, []string) {
	final := base
	for _, effect := range effects {
		if base == policyPermit && effect[keyPhase] == controlRequiredPredecessor && !applied[controlText(effect, keyEffectID)] {
			final = policyWithhold
		}
	}
	runnable := []string{}
	for _, effect := range effects {
		if controlContinuationRunnable(effect, base, final, applied, admitted, appliedParent) {
			runnable = append(runnable, controlText(effect, keyEffectID))
		}
	}
	slices.Sort(runnable)
	return final, runnable
}

func controlContinuationRunnable(effect map[string]any, base, final string, applied map[string]bool, admitted, appliedParent bool) bool {
	if applied[controlText(effect, keyEffectID)] {
		return false
	}
	for id := range controlStringSet(effect["predecessor_effect_ids"]) {
		if !applied[id] {
			return false
		}
	}
	switch effect[keyPhase] {
	case controlRequiredPredecessor:
		return base == policyPermit
	case "success-dependent":
		return final == policyPermit && (effect["parent_outcome"] == controlEffectApplied && appliedParent || effect["parent_outcome"] == "admitted" && admitted)
	case "independent":
		return controlStringSet(effect["allowed_parent_dispositions"])[final]
	default:
		return false
	}
}

func controlContinuationComposition(source controlEvaluation, plan map[string]any) (map[string]any, error) {
	row := maps.Clone(source.row)
	var err error
	row["effect_plan"], err = json.Marshal(plan)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(row)
	if err != nil {
		return nil, err
	}
	composition, err := admission.DeriveControlComposition(raw, snapshotLimits())
	if err != nil {
		return nil, err
	}
	return transportObject(json.RawMessage(composition))
}

func (c *controlContinuationPlan) hasUndispatchedEffect(completed map[string]EffectRealization) bool {
	for _, document := range c.effects {
		if !slices.Contains(c.dispatch, controlText(document, keyEffectID)) {
			continue
		}
		key, err := commitmentOf(document["key"])
		if err == nil && completed[key].EffectID == "" {
			return true
		}
	}
	return false
}

func controlContinuationID(source string, plan map[string]any) (string, error) {
	digest, err := commitmentOf(plan)
	if err != nil {
		return "", err
	}
	return source + ":continuation:" + digest[7:23], nil
}

func (p *runtimeOwner) controlParentEvidence(ctx context.Context, participant string, record provider.OperationRecord) (map[string]any, map[string]any) {
	admitted, applied := p.controlParentState(ctx, participant, record)
	if !admitted {
		return nil, nil
	}
	receipt, err := liveControlCommitReceipt(record)
	if err != nil {
		return nil, nil
	}
	if !applied {
		return receipt, nil
	}
	return receipt, receipt
}

func (p *runtimeOwner) controlParentState(ctx context.Context, participant string, record provider.OperationRecord) (bool, bool) {
	state, _ := record.Status().State.Value()
	kind := record.AdmissionContext().OperationKind
	if state == stateFailed || state == stateIndeterminate || state == stateCancelled {
		return false, false
	}
	head := record.ResultHistoryHeads()[crossingHistory+":"+participant]
	if kind == participantActionKind || kind == participantCrossingKind {
		return head != nil, head != nil && state == stateSucceeded && controlParentApplicationEstablished(record)
	}
	if kind != participantControlKind || state != stateSucceeded || record.ResultHistoryHeads()[controlHistory+":"+participant] == nil {
		return false, false
	}
	var result participantProjection
	if json.Unmarshal(provider.OperationData(record).ParticipantResult, &result) != nil || result.Contract != controlCancellationContract {
		return true, true
	}
	id, _ := record.Receipt().OperationId.Value()
	principal := controlEffectPrincipal(record.AdmissionContext(), participant, "")
	status, err := p.ParticipantCancellationStatus(ctx, principal, id)
	admitted := err == nil && status.ControlDisposition == stateAccepted
	return admitted, admitted && status.CancellationEffect != nil && *status.CancellationEffect == cancellationPrevented && len(status.EvidenceRefs) > 0
}

func controlParentApplicationEstablished(record provider.OperationRecord) bool {
	data := provider.OperationData(record)
	if data.Invocation == nil {
		return true
	}
	if data.Invocation.ReleaseCommitment == nil || data.Invocation.Reserved {
		return false
	}
	for _, response := range slices.Backward(data.Invocation.Responses) {
		body, _ := response.Message.Value()
		value, err := transportObject(body)
		if err != nil || value[keyKind] != responseOutcome || value["proposed_state"] != stateSucceeded {
			continue
		}
		effects := controlChild(value, keyEffects)
		digest, err := commitmentOf(effects)
		if err == nil && digest == *data.Invocation.ReleaseCommitment &&
			effects["effect"] == stateComplete && len(controlList(effects[keyEvidenceRefs])) > 0 {
			return true
		}
	}
	return false
}

func (p *runtimeOwner) commitControlContinuation(ctx context.Context, participant string, baseline provider.SnapshotState, source controlEvaluation,
	plan controlContinuationPlan, id string) (controlEvaluation, error) {
	candidate, err := p.controlContinuationClaim(ctx, baseline, source, participant, id)
	if err != nil {
		return controlEvaluation{}, err
	}
	row, proof, err := buildControlContinuation(source, candidate, baseline, plan, id)
	if err != nil {
		return controlEvaluation{}, err
	}
	var evaluation controlEvaluation
	raw, err := json.Marshal(row)
	if err != nil || json.Unmarshal(raw, &evaluation) != nil {
		return controlEvaluation{}, invalidCommand()
	}
	evaluation.origin, evaluation.resolver, evaluation.request, evaluation.row, evaluation.continuationProof = candidate, source.resolver, source.request, row, &proof
	if err := p.validateStoredControlEvaluation(ctx, evaluation, controlEvaluationV2, raw); err != nil {
		return controlEvaluation{}, err
	}
	return p.publishContinuationCandidate(ctx, participant, baseline, evaluation)
}

//nolint:ireturn // Only an incumbent owner record can originate a continuation.
func (p *runtimeOwner) controlContinuationClaim(ctx context.Context, baseline provider.SnapshotState, source controlEvaluation,
	participant, id string) (provider.OperationRecord, error) {
	key, err := commitmentOf(map[string]any{keyEvaluationID: id})
	if err != nil {
		return nil, err
	}
	fingerprint, err := commitmentOf(map[string]any{"operation": "participant-control-realization", keyEvaluationID: id})
	if err != nil {
		return nil, err
	}
	scope := source.origin.AdmissionContext()
	scope.OperationKind, scope.RequestCommitment, scope.ParentOperationID = participantControlKind, fingerprint, new(source.Commit.Receipt.Reference)
	key, err = p.controlContinuationRecoveryKey(ctx, scope, controlContinuationPrefix+key)
	if err != nil {
		return nil, err
	}
	return p.projectionCandidate(operationClaim{scope, participantDomain, key, fingerprint}, baseline, participant)
}

func (p *runtimeOwner) controlContinuationRecoveryKey(ctx context.Context, scope provider.OperationAdmissionContext, initial string) (string, error) {
	key := initial
	for range 4096 {
		retained, err := storeCall(ctx, p, func(ctx context.Context) (provider.OperationRecord, error) {
			return p.store.FindByIdempotency(ctx, key, &scope)
		})
		if err != nil || retained == nil {
			return key, err
		}
		if !recoverableControlContinuation(retained, scope, key) {
			return "", provider.ErrConflict
		}
		// The store applies the unresolved-operation barrier when this new
		// linked claim is submitted. The old terminal record stays intact.
		id, _ := retained.Receipt().OperationId.Value()
		if !validReference(id) {
			return "", provider.ErrConflict
		}
		key = initial + ":recovery:" + id
	}
	return "", provider.ErrConflict
}

func recoverableControlContinuation(record provider.OperationRecord, scope provider.OperationAdmissionContext, key string) bool {
	state, _ := record.Status().State.Value()
	return (state == stateIndeterminate || state == stateFailed || state == stateCancelled) &&
		record.ClaimIdentity().IdempotencyKey == key && record.RequestFingerprint() == scope.RequestCommitment &&
		sameWire(record.AdmissionContext(), scope) && len(record.ResultHistoryHeads()) == 0
}

func buildControlContinuation(source controlEvaluation, candidate provider.OperationRecord, baseline provider.SnapshotState,
	plan controlContinuationPlan, id string) (map[string]json.RawMessage, controlContinuationEvidence, error) {
	receipt, err := liveControlCommitReceipt(candidate)
	if err != nil {
		return nil, controlContinuationEvidence{}, err
	}
	commit, err := transportObject(source.row[transitionCommit])
	if err != nil {
		return nil, controlContinuationEvidence{}, err
	}
	commit[keyReceipt], commit["dispatchable_effect_ids"] = receipt, plan.dispatch
	commit["decision_digest"], err = controlEffectPlanDigest(plan.document, plan.effects)
	if err != nil {
		return nil, controlContinuationEvidence{}, err
	}
	digests, err := continuationEffectDigests(plan.effects, plan.dispatch)
	if err != nil {
		return nil, controlContinuationEvidence{}, err
	}
	commit["effect_intent_digests"] = digests
	row := maps.Clone(source.row)
	fields := map[string]any{keyEvaluationID: id, "effect_plan": plan.document, "composition": plan.composition, transitionCommit: commit,
		"continuation": map[string]any{"source_evaluation_id": source.ID, "source_commit_receipt": source.Commit.Receipt, "realized_claims": plan.claims}}
	for key, value := range fields {
		row[key], err = json.Marshal(value)
		if err != nil {
			return nil, controlContinuationEvidence{}, err
		}
	}
	proof, err := completeContinuationProof(source, baseline, plan)
	return row, proof, err
}

func continuationEffectDigests(effects []map[string]any, dispatch []string) ([]string, error) {
	pending := []map[string]any{}
	for _, effect := range effects {
		if slices.Contains(dispatch, controlText(effect, keyEffectID)) {
			pending = append(pending, effect)
		}
	}
	return controlDigests(pending, controlEffectContentDigest)
}

func completeContinuationProof(source controlEvaluation, baseline provider.SnapshotState, plan controlContinuationPlan) (controlContinuationEvidence, error) {
	proof := plan.proof
	var err error
	proof.source, err = json.Marshal(source.row)
	if err != nil {
		return proof, err
	}
	request, _ := source.request.Document().(map[string]any)
	current, err := controlContinuationCurrent(baseline, controlChild(request, keyContext))
	if err != nil {
		return proof, err
	}
	proof.current, err = json.Marshal(current)
	if err != nil {
		return proof, err
	}
	return continuationProofRefs(proof, source.Commit.Receipt, plan.admission, plan.application)
}

func continuationProofRefs(proof controlContinuationEvidence, source controlEffectCommitReceipt, admission, application map[string]any) (controlContinuationEvidence, error) {
	ref, err := json.Marshal(source)
	if err != nil {
		return proof, err
	}
	proof.refs = append(proof.refs, ref)
	if admission != nil {
		proof.parentAdmission, err = json.Marshal(admission)
		if err != nil {
			return proof, err
		}
		proof.refs = append(proof.refs, proof.parentAdmission)
	}
	if application != nil {
		proof.parentApplication, err = json.Marshal(application)
		if err != nil {
			return proof, err
		}
		proof.refs = append(proof.refs, proof.parentApplication)
	}
	err = proof.addOutcomeReferences()
	return proof, err
}

func (e *controlContinuationEvidence) addOutcomeReferences() error {
	for _, raw := range e.outcomes {
		outcome, err := transportObject(json.RawMessage(raw))
		if err != nil {
			return err
		}
		ref, err := json.Marshal(outcome[keyReceipt])
		if err != nil {
			return err
		}
		e.refs = append(e.refs, ref)
	}
	return nil
}

func (p *runtimeOwner) publishContinuationCandidate(ctx context.Context, participant string, baseline provider.SnapshotState, evaluation controlEvaluation) (controlEvaluation, error) {
	next := baseline.Snapshot
	if err := appendLiveControlEvaluation(&next, participant, evaluation.row); err != nil {
		return controlEvaluation{}, err
	}
	record, audit, err := p.terminalRecord(evaluation.origin, settlement{state: stateSucceeded})
	if err != nil {
		return controlEvaluation{}, err
	}
	data := provider.OperationData(record)
	data.ResultHistoryHeads, err = participantHistoryHeads(next, participant)
	if err != nil {
		return controlEvaluation{}, err
	}
	record, err = provider.NewOperationRecord(data)
	if err != nil {
		return controlEvaluation{}, err
	}
	audit = controlRealizationAudit(audit, evaluation)
	expected := record.DecisionHistoryHeads()
	retained, err := p.commitParticipantWrite(ctx, baseline, provider.Transition{ParticipantAddress: participant, ExpectedRevision: baseline.Revision,
		ExpectedHistoryHeads: expected, ExpectedHead: expected[controlEvaluationHistory+":"+participant], Snapshot: next, Record: record, Audit: audit})
	if err != nil {
		return controlEvaluation{}, err
	}
	if !provider.RecordsEqual(retained, record) {
		return controlEvaluation{}, provider.ErrConflict
	}
	evaluation.origin = retained
	return evaluation, nil
}

func controlContinuationNumber(value int64) json.Number {
	return json.Number(strconv.FormatInt(value, 10))
}

func controlContinuationCurrent(baseline provider.SnapshotState, context map[string]any) (map[string]any, error) {
	state := controlCausalFold{claims: map[string]map[string]any{}, firings: map[controlCausalKey]map[string]bool{}, admitted: map[string]bool{}}
	histories, _ := baseline.Snapshot.ParticipantControlEvaluationHistory.Value()
	for _, history := range histories {
		if !state.foldHistory(history, context) {
			return nil, provider.ErrConflict
		}
	}
	claims := make([]any, 0, len(state.claims))
	for _, key := range slices.Sorted(maps.Keys(state.claims)) {
		claims = append(claims, state.claims[key])
	}
	firings := make([]any, 0, len(state.firings))
	rules := slices.Collect(maps.Keys(state.firings))
	slices.SortFunc(rules, func(a, b controlCausalKey) int {
		if a.rule != b.rule {
			return cmp.Compare(a.rule, b.rule)
		}
		return cmp.Compare(a.revision, b.revision)
	})
	for _, rule := range rules {
		epochs := slices.Sorted(maps.Keys(state.firings[rule]))
		firings = append(firings, map[string]any{"rule_id": rule.rule, "rule_revision": rule.revision, "firing_epochs": epochs})
	}
	current := maps.Clone(context)
	current["effects_consumed"], current["prior_effect_claims"], current["rule_firings"] = controlContinuationNumber(state.consumed()), claims, firings
	return current, nil
}

func (p *runtimeOwner) readControlContinuationProof(ctx context.Context, participant string, evaluation controlEvaluation,
	known map[string]controlEvaluation, records map[string]provider.OperationRecord) (controlContinuationEvidence, error) {
	source := known[evaluation.Continuation.SourceID]
	if !controlContinuationHasOrigin(source, evaluation) {
		return controlContinuationEvidence{}, provider.ErrConflict
	}
	proof := controlContinuationEvidence{intents: map[string]admission.ControlCommittedIntent{}, outcomes: map[string][]byte{}}
	sourceRaw, err := json.Marshal(source.row)
	if err != nil {
		return proof, err
	}
	proof.source = sourceRaw
	plan, err := transportObject(evaluation.row["effect_plan"])
	if err != nil {
		return proof, err
	}
	if proofErr := collectContinuationOutcomeProof(&proof, source, known, records, plan); proofErr != nil {
		return proof, proofErr
	}
	admission, application := p.controlParentEvidence(ctx, participant, source.origin)
	admission, err = retainedParentReceipt(controlChild(plan, "parent_admission_receipt"), admission)
	if err != nil {
		return proof, err
	}
	application, err = retainedParentReceipt(controlChild(plan, "parent_application_receipt"), application)
	if err != nil {
		return proof, err
	}
	return continuationProofRefs(proof, source.Commit.Receipt, admission, application)
}

func controlContinuationHasOrigin(source, evaluation controlEvaluation) bool {
	if source.ID == "" || source.Continuation != nil || source.Commit.Status != controlCommitted || evaluation.Commit.Status != controlCommitted {
		return false
	}
	origin, record := source.origin.AdmissionContext(), evaluation.origin.AdmissionContext()
	return record.ParentOperationID != nil && *record.ParentOperationID == source.Commit.Receipt.Reference &&
		record.OperationKind == participantControlKind && record.ActorID == origin.ActorID && record.TargetScope == origin.TargetScope &&
		record.RunScope == origin.RunScope && slices.Equal(record.AuthorizationScope, origin.AuthorizationScope)
}

func retainedParentReceipt(retained, known map[string]any) (map[string]any, error) {
	if retained != nil && !sameWire(retained, known) {
		return nil, provider.ErrConflict
	}
	return retained, nil
}

func collectContinuationOutcomeProof(proof *controlContinuationEvidence, source controlEvaluation, known map[string]controlEvaluation,
	records map[string]provider.OperationRecord, plan map[string]any) error {
	effects := controlIndexedRows(plan[keyEffects], keyEffectID)
	for _, value := range controlList(plan["effect_outcomes"]) {
		outcome, _ := value.(map[string]any)
		id := controlText(outcome, keyEffectID)
		intent, body, err := retainedControlAppliedEffect(source, known, records, effects[id])
		if err != nil || len(body) == 0 {
			return provider.ErrConflict
		}
		actual, err := transportObject(json.RawMessage(body))
		if err != nil || !sameWire(actual, outcome) {
			return provider.ErrConflict
		}
		proof.intents[id], proof.outcomes[id] = intent, body
	}
	return nil
}
