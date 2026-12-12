package control

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func (p *runtimeOwner) liveControlV2(ctx context.Context, installed ControlInstallation, baseline binding.RuntimeSnapshotV1,
	cut CrossingCut, sink string, resolved ControlResolution) (liveControlEvaluation, error) {
	stage, err := p.liveControlStageCut(installed, baseline, cut, sink, resolved)
	if err != nil {
		return liveControlEvaluation{}, err
	}
	rows, err := p.evaluateControlStages(ctx, &stage)
	if err != nil {
		return liveControlEvaluation{}, err
	}
	if proofErr := p.loadLivePriorControlEffects(ctx, baseline, &stage, rows); proofErr != nil {
		return liveControlEvaluation{}, proofErr
	}
	built, err := buildControlV2(stage, cut, rows, resolved.IncumbentGateDisposition)
	if err != nil {
		return liveControlEvaluation{}, err
	}
	if err := checkControlStateExtension(baseline, stage.document, built); err != nil {
		return liveControlEvaluation{}, err
	}
	return p.admitLiveControlV2(ctx, stage, built)
}

func (p *runtimeOwner) liveControlStageCut(installed ControlInstallation, baseline binding.RuntimeSnapshotV1, cut CrossingCut,
	sink string, resolved ControlResolution) (controlStageCut, error) {
	if !checkedControlResolution(resolved, 256) {
		return controlStageCut{}, invalidCommand()
	}
	request, _ := resolved.Request.Document().(map[string]any)
	context, selection := controlChild(request, keyContext), controlChild(request, "selection")
	installedSelection, err := transportObject(json.RawMessage(installed.Selection.JSON()))
	if err != nil || !sameWire(selection, installedSelection) || !requestBindsControlCut(context, cut, sink) ||
		!liveControlAttemptAvailable(baseline, cut.Intent.ParticipantAddress, context, true) {
		return controlStageCut{}, provider.ErrConflict
	}
	if stateErr := checkRetainedControlStates(baseline, request); stateErr != nil {
		return controlStageCut{}, stateErr
	}
	// Fragment admission has already checked the applicability digest against
	// the published context serialization.
	digest := controlText(controlChild(request, "applicability"), keyContextDigest)
	stage := controlStageCut{installed: installed, request: resolved.Request, origin: cut.Record, document: request, contextDigest: digest,
		bindings: controlIndexedRows(selection["bindings"], keyInstanceID), providerStates: controlIndexedRows(context["provider_states"], keyInstanceID),
		slots: controlIndexedRows(selection["slots"], keySlotID), required: controlStringSet(controlChild(request, "applicability")["required_slot_ids"]),
		support: participantFragments(resolved.Support), outputs: map[string]controlStageOutput{}, resultIDs: map[string]bool{}}
	if !controlStageSupportBindsRequest(&stage) {
		return controlStageCut{}, invalidCommand()
	}
	return stage, nil
}

func controlStageSupportBindsRequest(stage *controlStageCut) bool {
	type supportKey struct{ obligation, instance string }
	expected := map[supportKey]bool{}
	covered := map[string]bool{}
	for _, value := range controlList(controlChild(stage.document, "applicability")["coverage"]) {
		row, _ := value.(map[string]any)
		if row[keyStatus] != "applies" {
			continue
		}
		for id := range controlStringSet(row["slot_ids"]) {
			expected[supportKey{controlText(row, "obligation_id"), controlText(stage.slots[id], keyInstanceID)}] = true
			covered[id] = true
		}
	}
	for id := range stage.required {
		if !covered[id] {
			expected[supportKey{"input:" + id, controlText(stage.slots[id], keyInstanceID)}] = true
		}
	}
	for _, value := range stage.support {
		row, _ := value.(map[string]any)
		key := supportKey{controlText(row, "obligation_id"), controlText(row, keyInstanceID)}
		if !expected[key] || controlChild(row, "effective_support")[keyContextDigest] != stage.contextDigest {
			return false
		}
		delete(expected, key)
	}
	return len(expected) == 0 && controlSupportRequirementsValid(stage.document, stage.support)
}

func controlSupportRequirementsValid(request map[string]any, support []any) bool {
	proposal := map[string]any{keySchemaVersion: controlEvaluationV2Wire, keyRequest: request, keySupport: support}
	raw, err := json.Marshal(proposal)
	if err != nil {
		return false
	}
	_, err = admission.DeriveControlComposition(raw, snapshotLimits())
	return err == nil
}

type controlV2Record struct {
	document        map[string]any
	id, disposition string
}

func buildControlV2(stage controlStageCut, cut CrossingCut, rows []controlStageOutput, gate string) (controlV2Record, error) {
	decision, err := transportObject(cut.Decision)
	if err != nil {
		return controlV2Record{}, err
	}
	context := controlChild(stage.document, keyContext)
	id := "control-evaluation:" + controlText(controlChild(decision, "occurrence"), "decision_id") + ":" + strconv.FormatInt(controlAttempt(context), 10)
	calls, results, losses := controlStageRows(rows)
	plan, stageEffects := initialControlEffectPlan(stage, rows, gate)
	document := map[string]any{keySchemaVersion: controlEvaluationV2Wire, keyEvaluationID: id, keyRequest: stage.document, "invocations": calls,
		"results": results, keySupport: stage.support, "lost_advice": losses, "effect_plan": plan, "state_proposals": []any{}}
	raw, err := json.Marshal(document)
	if err != nil {
		return controlV2Record{}, err
	}
	composition, err := admission.DeriveControlComposition(raw, snapshotLimits())
	if err != nil {
		return controlV2Record{}, err
	}
	composed, err := transportObject(json.RawMessage(composition))
	if err != nil {
		return controlV2Record{}, err
	}
	disposition := controlText(composed, keyDisposition)
	document["composition"] = composed
	proposals := controlStageStateProposals(stage, rows, disposition == controlEligible && plan["parent_disposition"] == policyPermit)
	document["state_proposals"] = proposals
	boundary, err := controlV2Commit(stage, cut, rows, proposals, plan, stageEffects, composed)
	if err != nil {
		return controlV2Record{}, err
	}
	document[transitionCommit] = boundary
	return controlV2Record{document, id, disposition}, nil
}

func controlStageRows(rows []controlStageOutput) ([]any, []any, []any) {
	calls, results, losses := make([]any, 0, len(rows)), make([]any, 0, len(rows)), []any{}
	for _, row := range rows {
		calls, results = append(calls, row.call), append(results, row.result)
		if row.loss != nil {
			losses = append(losses, row.loss)
		}
	}
	return calls, results, losses
}

func initialControlEffectPlan(stage controlStageCut, rows []controlStageOutput, gate string) (map[string]any, []map[string]any) {
	decisions := []any{}
	effects := []map[string]any{}
	for _, row := range rows {
		payload := controlChild(row.result, keyPayload)
		if payload[keyKind] == controlEffectKind {
			effects = append(effects, payload)
		}
		if payload[keyKind] == decisionKind && stage.required[controlText(row.result, keySlotID)] && payload[keyDisposition] != "abstain" {
			disposition := controlText(payload, keyDisposition)
			decisions = append(decisions, map[string]any{"decision_id": row.result[keyResultID], keyDisposition: disposition, "rule": payload["rule"], "reasons": row.result["evidence"]})
		}
	}
	applied := map[string]bool{}
	realized, outcomes := []string{}, []any{}
	if stage.priorEffects != nil {
		for _, effect := range effects {
			id := controlText(effect, keyEffectID)
			if outcome := stage.priorEffects.outcomes[id]; outcome != nil {
				applied[id] = true
				realized = append(realized, id)
				outcomes = append(outcomes, json.RawMessage(outcome))
			}
		}
	}
	final, runnable := scheduleControlEffects(effects, controlPlanBase(decisions, gate), applied, false, false)
	return map[string]any{"parent_crossing": controlChild(stage.document, keyContext)["crossing"], "decisions": decisions, keyEffects: effects,
		"incumbent_gate_disposition": gate, "realized_effect_ids": realized, "parent_applied": false, "effect_outcomes": outcomes,
		"parent_admission_receipt": nil, "parent_application_receipt": nil, "parent_disposition": final, "runnable_effect_ids": runnable}, effects
}

func controlStageStateProposals(stage controlStageCut, rows []controlStageOutput, parent bool) []any {
	proposals := []any{}
	for _, row := range rows {
		setting := stage.installed.Stages[controlText(row.result, keySlotID)]
		if row.result["next_provider_state"] == nil || setting.CommitOn == nil || *setting.CommitOn != evaluationDomain && !parent {
			continue
		}
		input := controlChild(row.call, "state_input")
		proposals = append(proposals, map[string]any{keyInvocationID: row.call[keyInvocationID], keyScope: input[keyScope], "before": input["state"],
			"after": row.result["next_provider_state"], "commit_on": *setting.CommitOn, "predecessor_invocation_id": input["predecessor_invocation_id"]})
	}
	return proposals
}

func controlV2Commit(stage controlStageCut, cut CrossingCut, rows []controlStageOutput, proposals []any, plan map[string]any,
	effects []map[string]any, composition map[string]any) (map[string]any, error) {
	requestContext := controlChild(stage.document, keyContext)
	dispatch := controlV2Dispatchable(plan, effects, composition)
	boundary := map[string]any{"expected_history_heads": requestContext["expected_history_heads"], "effects_consumed": requestContext["effects_consumed"],
		keyStatus: controlCommitted, "dispatchable_effect_ids": dispatch}
	if err := controlV2CommitDigests(boundary, stage.document, rows, proposals, plan, effects, dispatch); err != nil {
		return nil, err
	}
	receipt, err := liveControlCommitReceipt(cut.Record)
	if err != nil {
		return nil, err
	}
	boundary[keyReceipt] = receipt
	return boundary, nil
}

func liveControlCommitReceipt(record provider.OperationRecord) (map[string]any, error) {
	id, _ := record.Receipt().OperationId.Value()
	digest, err := commitmentOf(map[string]any{keyOperationID: id, keyContext: operationWireContext(record.AdmissionContext())})
	if err != nil {
		return nil, err
	}
	return map[string]any{keyKind: keyReceipt, keyReference: id, keyRevision: controlReferenceRevision, keyDigest: digest}, nil
}

func controlV2CommitDigests(out, request map[string]any, rows []controlStageOutput, proposals []any, plan map[string]any,
	effects []map[string]any, dispatch []string) error {
	coverage, err := commitmentOf(request["applicability"])
	if err != nil {
		return err
	}
	decision, err := controlEffectPlanDigest(plan, effects)
	if err != nil {
		return err
	}
	out["coverage_digest"], out["decision_digest"] = coverage, decision
	resultDigests, err := controlDigests(rows, func(row controlStageOutput) (string, error) { return controlStageResultDigest(row.result) })
	if err != nil {
		return err
	}
	proposalDigests, err := controlDigests(proposals, commitmentOf)
	if err != nil {
		return err
	}
	admitted := make([]map[string]any, 0, len(dispatch))
	for _, effect := range effects {
		if slices.Contains(dispatch, controlText(effect, keyEffectID)) {
			admitted = append(admitted, effect)
		}
	}
	effectDigests, err := controlDigests(admitted, controlEffectContentDigest)
	if err != nil {
		return err
	}
	out["result_digests"], out["state_proposal_digests"], out["effect_intent_digests"] = resultDigests, proposalDigests, effectDigests
	return nil
}

func controlDigests[T any](items []T, digest func(T) (string, error)) ([]string, error) {
	out := make([]string, 0, len(items))
	for _, item := range items {
		value, err := digest(item)
		if err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	return out, nil
}

func controlV2Dispatchable(plan map[string]any, effects []map[string]any, composition map[string]any) []string {
	disposition := controlText(plan, "parent_disposition")
	runnable, _ := plan["runnable_effect_ids"].([]string)
	if disposition == policyPermit && composition[keyDisposition] == controlEligible {
		return runnable
	}
	blockers := controlStringSet(composition["blockers"])
	if len(blockers) != 1 || !blockers["parent:"+disposition] {
		return []string{}
	}
	base := controlPlanBase(controlList(plan["decisions"]), controlText(plan, "incumbent_gate_disposition"))
	dispatch := []string{}
	for _, effect := range effects {
		id, phase := controlText(effect, keyEffectID), controlText(effect, keyPhase)
		if slices.Contains(runnable, id) && (base == policyPermit && disposition == policyWithhold && phase == controlRequiredPredecessor ||
			base == disposition && phase == "independent" && controlStringSet(effect["allowed_parent_dispositions"])[base]) {
			dispatch = append(dispatch, id)
		}
	}
	slices.Sort(dispatch)
	return dispatch
}

func controlPlanBase(decisions []any, gate string) string {
	base := gate
	if base != policyDeny && base != policyPermit {
		base = policyWithhold
	}
	for _, value := range decisions {
		row, _ := value.(map[string]any)
		switch controlText(row, keyDisposition) {
		case policyDeny:
			return policyDeny
		case policyWithhold:
			if base != policyDeny {
				base = policyWithhold
			}
		}
	}
	return base
}

type liveControlV2Witness struct {
	admission.ControlResolutionContext

	receipt      []byte
	priorEffects *controlContinuationEvidence
}

func (w liveControlV2Witness) ControlResolutionSnapshot() admission.ControlResolutionSnapshot {
	snapshot := w.ControlResolutionContext.ControlResolutionSnapshot()
	snapshot.CommitReceipt = w.receipt
	snapshot.SafeReferences = append(slices.Clone(snapshot.SafeReferences), w.receipt)
	if w.priorEffects != nil {
		return w.priorEffects.withEffectProof(snapshot)
	}
	return snapshot
}

func (p *runtimeOwner) admitLiveControlV2(ctx context.Context, stage controlStageCut, built controlV2Record) (liveControlEvaluation, error) {
	raw, err := json.Marshal(built.document)
	if err != nil || len(raw) > maxControlEvaluationBytes {
		return liveControlEvaluation{}, invalidCommand()
	}
	receipt, err := json.Marshal(controlChild(built.document, transitionCommit)[keyReceipt])
	if err != nil {
		return liveControlEvaluation{}, err
	}
	_, err = boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) (struct{}, error) {
		witness, witnessErr := stage.installed.ResolverV2.ValidationContext(ctx, stage.request)
		if witnessErr != nil || !componentPresent(witness) {
			return struct{}{}, provider.ErrConflict
		}
		_, witnessErr = p.validator.Validate(controlEvaluationV2, raw, snapshotLimits(), liveControlV2Witness{witness, receipt, stage.priorEffects})
		return struct{}{}, witnessErr
	})
	if err != nil {
		return liveControlEvaluation{}, err
	}
	result := liveControlEvaluation{id: built.id, selection: controlText(controlChild(stage.document, "selection"), "selection_id"), disposition: built.disposition}
	if json.Unmarshal(raw, &result.row) != nil {
		return liveControlEvaluation{}, invalidCommand()
	}
	return result, nil
}
