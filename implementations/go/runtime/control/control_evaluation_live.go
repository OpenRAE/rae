package control

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const (
	controlEvaluationV1       = "participant-control-evaluation-v1"
	maxControlEvaluationBytes = 1 << 20
)

type liveControlEvaluation struct {
	row                                map[string]json.RawMessage
	id, selection, disposition, reason string
}

func (p *runtimeOwner) evaluateCrossingControl(ctx context.Context, baseline provider.SnapshotState, cut CrossingCut,
	sink string) (CrossingCut, string, error) {
	if p.participantControl == nil {
		return cut, "", nil
	}
	installed := p.participantControl.input
	resolver := installed.Resolver
	v2 := installed.Selection.ContractID() == controlSelectionV2
	if v2 {
		resolver = installed.ResolverV2
	}
	ctx, cancel := context.WithTimeout(ctx, p.supervision.Execution)
	defer cancel()
	if err := p.verifyLiveControlHistory(ctx, baseline.Snapshot); err != nil {
		return refusedLiveControl(cut, "control-history-unverified")
	}
	resolved, err := p.resolveLiveControl(ctx, baseline.Snapshot, cut, sink, resolver)
	if err != nil {
		return refusedLiveControl(cut, "control-unresolved")
	}
	if resolved == nil {
		if v2 {
			return refusedLiveControl(cut, "control-context-invalid")
		}
		return cut, "", nil
	}
	var evaluation liveControlEvaluation
	if v2 {
		evaluation, err = p.liveControlV2(ctx, installed, baseline.Snapshot, cut, sink, *resolved)
	} else {
		evaluation, err = p.liveControlV1(ctx, installed, baseline.Snapshot, cut, sink, *resolved)
	}
	if err != nil {
		return refusedLiveControl(cut, "control-context-invalid")
	}
	if evaluation.row != nil {
		if appendErr := appendLiveControlEvaluation(&cut.NextSnapshot, cut.Intent.ParticipantAddress, evaluation.row); appendErr != nil {
			return CrossingCut{}, "", appendErr
		}
	}
	cut.Audit.Details = mergeControlAuditDetails(cut.Audit.Details, evaluation)
	if evaluation.disposition == controlEligible {
		return cut, "", nil
	}
	if evaluation.reason != "" {
		return cut, evaluation.reason, nil
	}
	return cut, "control-" + evaluation.disposition, nil
}

func refusedLiveControl(cut CrossingCut, reason string) (CrossingCut, string, error) {
	cut.Audit.Details = mergeControlAuditDetails(cut.Audit.Details, liveControlEvaluation{disposition: policyUnresolved})
	return cut, reason, nil
}

func mergeControlAuditDetails(details map[string]any, evaluation liveControlEvaluation) map[string]any {
	result := map[string]any{"control_evaluation_id": evaluation.id, "control_selection_id": evaluation.selection,
		"control_disposition": evaluation.disposition}
	maps.Copy(result, details)
	return result
}

func (p *runtimeOwner) resolveLiveControl(ctx context.Context, baseline binding.RuntimeSnapshotV1, cut CrossingCut, sink string,
	resolver ControlResolver) (*ControlResolution, error) {
	snapshot, err := isolatedSnapshot(baseline)
	if err != nil {
		return nil, err
	}
	decision, err := json.Marshal(cut.Decision)
	if err != nil {
		return nil, err
	}
	copyCut, err := isolateFlowCrossing(cut, decision)
	if err != nil {
		return nil, err
	}
	heads, err := controlHistoryHeadRefs(cut.ExpectedHistoryHeads)
	if err != nil {
		return nil, err
	}
	input := map[string]any{"snapshot": snapshot, "crossing": copyCut, "intent": copyCrossingIntent(cut.Intent),
		"sink_kind": sink, "expected_history_head_refs": heads}
	return boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) (*ControlResolution, error) {
		return resolver.Resolve(ctx, input)
	})
}

func (p *runtimeOwner) liveControlV1(ctx context.Context, installed ControlInstallation, baseline binding.RuntimeSnapshotV1,
	cut CrossingCut, sink string, resolved ControlResolution) (liveControlEvaluation, error) {
	if !checkedControlResolution(resolved, 64) {
		return liveControlEvaluation{}, invalidCommand()
	}
	request, _ := resolved.Request.Document().(map[string]any)
	context, _ := request[keyContext].(map[string]any)
	selection, err := transportObject(json.RawMessage(installed.Selection.JSON()))
	if err != nil {
		return liveControlEvaluation{}, err
	}
	if !sameWire(selection, request["selection"]) {
		return liveControlEvaluation{disposition: policyUnresolved, reason: "control-unadmitted-selection"}, nil
	}
	if !requestBindsControlCut(context, cut, sink) {
		return liveControlEvaluation{disposition: controlStale, reason: "control-stale-cut"}, nil
	}
	if !liveControlAttemptAvailable(baseline, cut.Intent.ParticipantAddress, context, false) {
		return liveControlEvaluation{disposition: controlStale, reason: "control-exhausted-or-stale-claims"}, nil
	}
	if normalizeControlContextV1(context) {
		resolved.Request, err = admission.AdmitFragment(p.validator, admission.ParticipantControlRequest, request, snapshotLimits())
		if err != nil {
			return liveControlEvaluation{}, err
		}
	}
	results, err := p.evaluateControlProvidersV1(ctx, installed, resolved.Request, request)
	if err != nil {
		return liveControlEvaluation{}, err
	}
	return p.admitLiveControlV1(ctx, installed.Resolver, cut, resolved, request, context, results)
}

func checkedControlResolution(resolved ControlResolution, maxSupport int) bool {
	return admission.CheckFragment(resolved.Request, admission.ParticipantControlRequest) == nil &&
		admission.CheckFragmentBudget([]admission.Fragment{resolved.Request}, maxControlEvaluationBytes) == nil &&
		admission.CheckFragment(resolved.IncumbentGateEvidence, admission.ControlArtifactReference) == nil &&
		len(resolved.Support) <= maxSupport && admission.CheckFragmentBudget(resolved.Support, maxControlEvaluationBytes) == nil &&
		!slices.ContainsFunc(resolved.Support, func(value admission.Fragment) bool {
			return admission.CheckFragment(value, admission.ParticipantControlSupport) != nil
		})
}

// Match the published defaulted context that the provider and composition hash.
func normalizeControlContextV1(context map[string]any) bool {
	changed := false
	subject, _ := context[keySubject].(map[string]any)
	for _, key := range []string{keySubjectDigest, "subject_revision"} {
		if _, present := subject[key]; !present {
			subject[key] = nil
			changed = true
		}
	}
	cut, _ := context["state_cut"].(map[string]any)
	if _, present := cut["history_domain"]; present {
		if _, explicit := cut["predecessor_event_refs"]; !explicit {
			cut["predecessor_event_refs"] = []any{}
			changed = true
		}
	}
	return changed
}

func requestBindsControlCut(context map[string]any, cut CrossingCut, sink string) bool {
	intent := cut.Intent
	if context[keyParticipantAddress] != intent.ParticipantAddress || context[keyEpisodeID] != intent.EpisodeID ||
		context[keyDirection] != intent.Direction || context["audience_ref"] != intent.AudienceScopeRef ||
		context[keyControllerRef] != intent.ControllerRef || context["sink_ref"] != sink {
		return false
	}
	if identity, ok := cut.Identity.(controlEffectIdentity); ok && identity.causal != nil &&
		(controlChild(context, "run")[keyReference] != identity.causal.run || context["trigger_root"] != identity.causal.root ||
			controlInteger(context["depth"]) <= identity.causal.depth) {
		return false
	}
	decision, err := transportObject(cut.Decision)
	if err != nil {
		return false
	}
	occurrence, _ := decision["occurrence"].(map[string]any)
	if !sameControlCrossingSubject(context[keySubject], occurrence[keySubject]) {
		return false
	}
	policy, _ := context["policy"].(map[string]any)
	known, _ := occurrence["policy"].(map[string]any)
	for _, key := range []string{"policy_id", keyPolicyRevision, keyPolicyDigest} {
		if policy[key] != known[key] {
			return false
		}
	}
	crossing, _ := context["crossing"].(map[string]any)
	digest, err := commitmentOf(decision)
	if err != nil || crossing[keyReference] != decision[keyEventID] || crossing["digest"] != digest {
		return false
	}
	headRows, _ := context["expected_history_heads"].([]any)
	heads := make([]string, 0, len(headRows))
	for _, entry := range headRows {
		row, _ := entry.(map[string]any)
		ref, _ := row[keyReference].(string)
		heads = append(heads, ref)
	}
	slices.Sort(heads)
	expected, err := controlHistoryHeadRefs(cut.ExpectedHistoryHeads)
	return err == nil && slices.Equal(heads, expected)
}

func sameControlCrossingSubject(left, right any) bool {
	source, sourceOK := left.(map[string]any)
	candidate, candidateOK := right.(map[string]any)
	if !sourceOK || !candidateOK {
		return false
	}
	for _, key := range []string{keySubjectKind, keyContractID, keySubjectRef, "subject_revision", keySubjectDigest, keyParticipantAddress, keyEpisodeID} {
		if !sameWire(source[key], candidate[key]) {
			return false
		}
	}
	return true
}

func controlHistoryHeadRefs(heads map[string]*string) ([]string, error) {
	refs := make([]string, 0, len(heads))
	for key, head := range heads {
		stream, _, _ := strings.Cut(key, ":")
		raw, err := json.Marshal([]any{key, head})
		if err != nil {
			return nil, err
		}
		canonical, err := canonjson.Sorted(raw, true)
		if err != nil {
			return nil, err
		}
		refs = append(refs, stream+"@"+strings.TrimPrefix(digest.SHA256(canonical), "sha256:"))
	}
	slices.Sort(refs)
	return refs, nil
}

func controlAttempt(context map[string]any) int64 {
	attempt, _ := context["attempt"].(json.Number)
	return decisionNumber(attempt)
}

func (p *runtimeOwner) admitLiveControlV1(ctx context.Context, resolver ControlResolver, cut CrossingCut, resolved ControlResolution,
	request, context map[string]any, results []map[string]any) (liveControlEvaluation, error) {
	decision, err := transportObject(cut.Decision)
	if err != nil {
		return liveControlEvaluation{}, err
	}
	occurrence, _ := decision["occurrence"].(map[string]any)
	id, _ := occurrence["decision_id"].(string)
	evaluationID := "control-evaluation:" + id + ":" + strconv.FormatInt(controlAttempt(context), 10)
	document := map[string]any{
		keySchemaVersion: controlEvaluationV1Wire, keyEvaluationID: evaluationID,
		keyRequest: request, "results": results, keySupport: participantFragments(resolved.Support), "realizations": []any{},
		"composition": map[string]any{"incumbent_gate_disposition": resolved.IncumbentGateDisposition,
			"incumbent_gate_evidence": resolved.IncumbentGateEvidence.Document()},
	}
	raw, err := json.Marshal(document)
	if err != nil {
		return liveControlEvaluation{}, err
	}
	composition, err := admission.DeriveControlComposition(raw, snapshotLimits())
	if err != nil {
		return liveControlEvaluation{}, err
	}
	document["composition"] = json.RawMessage(composition)
	raw, err = json.Marshal(document)
	if err != nil || len(raw) > maxControlEvaluationBytes {
		return liveControlEvaluation{}, invalidCommand()
	}
	if err := p.validateLiveControlV1(ctx, resolver, resolved.Request, raw); err != nil {
		return liveControlEvaluation{}, err
	}
	if decision := liveControlV1ParentDisposition(request, results); decision != "" {
		return liveControlEvaluation{disposition: decision}, nil
	}
	var result liveControlEvaluation
	if json.Unmarshal(raw, &result.row) != nil {
		return liveControlEvaluation{}, invalidCommand()
	}
	var outcome struct {
		Disposition string `json:"disposition"`
	}
	if json.Unmarshal(composition, &outcome) != nil {
		return liveControlEvaluation{}, invalidCommand()
	}
	result.id = evaluationID
	selection, _ := request["selection"].(map[string]any)
	result.selection, _ = selection["selection_id"].(string)
	result.disposition = outcome.Disposition
	return result, nil
}

func liveControlV1ParentDisposition(request map[string]any, results []map[string]any) string {
	context := controlChild(request, keyContext)
	slots := controlIndexedRows(controlChild(request, "selection")["slots"], keySlotID)
	disposition := ""
	for _, row := range results {
		payload := controlChild(row, keyPayload)
		target := controlChild(payload, "target")
		if slots[controlText(row, keySlotID)]["role"] != "mandatory" || payload[keyKind] != controlEffectKind ||
			!sameWire(target["crossing_decision"], context["crossing"]) || !sameControlCrossingSubject(target[keySubject], context[keySubject]) {
			continue
		}
		switch target[keyKind] {
		case policyDeny:
			return policyDeny
		case policyWithhold:
			disposition = policyWithhold
		}
	}
	return disposition
}

func (p *runtimeOwner) validateLiveControlV1(ctx context.Context, resolver ControlResolver, request admission.Fragment, raw []byte) error {
	_, err := boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) (struct{}, error) {
		witness, err := resolver.ValidationContext(ctx, request)
		if err != nil || !componentPresent(witness) {
			return struct{}{}, provider.ErrConflict
		}
		_, err = p.validator.Validate(controlEvaluationV1, raw, snapshotLimits(), witness)
		return struct{}{}, err
	})
	return err
}

func appendLiveControlEvaluation(snapshot *binding.RuntimeSnapshotV1, participant string, row map[string]json.RawMessage) error {
	raw, err := json.Marshal(row)
	if err != nil || len(raw) > maxControlEvaluationBytes {
		return provider.ErrConflict
	}
	histories, _ := snapshot.ParticipantControlEvaluationHistory.Value()
	histories = maps.Clone(histories)
	if histories == nil {
		histories = make(map[string][]map[string]json.RawMessage)
	}
	old := histories[participant]
	if len(old) >= 4096 {
		return provider.ErrConflict
	}
	histories[participant] = append(slices.Clone(old), row)
	return setField(&snapshot.ParticipantControlEvaluationHistory, histories)
}
