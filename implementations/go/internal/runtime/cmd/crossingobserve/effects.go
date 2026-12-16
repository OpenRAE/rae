package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"sync"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

const observerReferenceDigest = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
const observerControlSpec = "participant.behavior-specification.red-scan-behavior"

func observerObject(v any) map[string]any { out, _ := v.(map[string]any); return out }
func observerRows(v any) []any            { out, _ := v.([]any); return out }
func observerJSON(v any) []byte {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return raw
}
func observerHash(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	raw, err = canonjson.JCS(raw)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}
func observerRef(kind string, ref any, digest string) map[string]any {
	return map[string]any{observerTextKind: kind, "ref": ref, "revision": "rev1", "digest": digest}
}
func observerReferences(out *[][]byte, v any) {
	switch row := v.(type) {
	case map[string]any:
		if len(row) == 4 && row[observerTextKind] != nil && row["ref"] != nil && row["revision"] != nil && row["digest"] != nil {
			*out = append(*out, observerJSON(row))
			return
		}
		for _, value := range row {
			observerReferences(out, value)
		}
	case []any:
		for _, value := range row {
			observerReferences(out, value)
		}
	}
}
func observerIndex(v any, key string) map[string][]byte {
	out := map[string][]byte{}
	for _, row := range observerRows(v) {
		doc := observerObject(row)
		id, _ := doc[key].(string)
		out[id] = observerJSON(doc)
	}
	return out
}

type observerControlContext struct {
	observerFlowContext

	cut admission.ControlResolutionSnapshot
}

func (c observerControlContext) ControlResolutionSnapshot() admission.ControlResolutionSnapshot {
	return c.cut
}
func (observerControlContext) ControlDeclaredSupport(_, _ json.RawMessage) (string, error) {
	return observerTextExact, nil
}
func (observerControlContext) ControlSatisfiedSupport(json.RawMessage) (bool, error) {
	return true, nil
}

type observerControlResolver struct {
	mu         sync.Mutex
	validator  *admission.Validator
	request    map[string]any
	support    []any
	results    map[string]map[string]any
	projection admission.Fragment
	witnesses  map[string]observerControlContext
	current    string
	effect     map[string]any
}

//nolint:ireturn // The public control owner returns the approved sealed binding.
func newObserverControls(validator *admission.Validator, raw json.RawMessage) (control.ParticipantControlBinding, error) {
	var evaluation map[string]any
	if err := observerDecode(raw, &evaluation); err != nil {
		return nil, err
	}
	request := observerObject(evaluation["request"])
	selection := observerObject(request["selection"])
	if selection == nil || observerObject(request["context"]) == nil || observerObject(request["applicability"]) == nil || len(observerRows(selection["bindings"])) == 0 || len(observerRows(observerObject(observerRows(selection["bindings"])[0])["profiles"])) == 0 || len(observerRows(evaluation["support"])) == 0 {
		return nil, errObservation
	}
	scope := observerObject(request["context"])
	maps.Copy(scope, map[string]any{observerTextParticipantAddress: observerParticipant, observerTextEpisodeID: observerEpisode, "direction": "ingress", "sink_ref": "action-argument", "audience_ref": observerAudience, "controller_ref": observerController})
	coordinates := map[string]any{observerTextParticipantAddress: observerParticipant, observerTextEpisodeID: observerEpisode, "direction": "ingress", "sink_ref": "action-argument", "phase_ref": scope["phase_ref"], "subject_kind": "participant-action-admission"}
	for _, row := range observerRows(selection["bindings"]) {
		observerObject(row)["applicability"] = []any{coordinates}
	}
	slots := observerRows(selection["slots"])
	selection["slots"] = append(slots, map[string]any{"slot_id": observerTextEffect, "instance_id": "influence", observerTextKind: observerTextEffectRequest, "role": "mandatory", "required_strength": observerTextExact, "constraints": []any{}, "dependencies": []any{map[string]any{"slot_id": "assessment", observerTextKind: "advisory"}}})
	bindings := observerRows(selection["bindings"])
	first := observerObject(bindings[0])
	profiles := observerRows(first["profiles"])
	selection["obligations"] = append(observerRows(selection["obligations"]), map[string]any{"obligation_id": observerTextEffectOwner, "profile": profiles[0], "required_kind": observerTextEffectRequest, "required_strength": observerTextExact, "constraints": []any{}})
	applicability := observerObject(request["applicability"])
	applicability["applicable_slot_ids"] = append(observerRows(applicability["applicable_slot_ids"]), observerTextEffect)
	applicability["required_slot_ids"] = append(observerRows(applicability["required_slot_ids"]), observerTextEffect)
	applicability["coverage"] = append(observerRows(applicability["coverage"]), map[string]any{"obligation_id": observerTextEffectOwner, "status": "applies", "slot_ids": []any{observerTextEffect}, "evidence": []any{observerRef("evidence", "effect-coverage", observerReferenceDigest)}})
	support := observerRows(evaluation["support"])
	var effectSupport map[string]any
	if checkErr := observerDecode(observerJSON(support[0]), &effectSupport); checkErr != nil {
		return nil, checkErr
	}
	effectSupport["obligation_id"] = observerTextEffectOwner
	support = append(support, effectSupport)
	digest, digestErr := observerHash(selection)
	if digestErr != nil {
		return nil, digestErr
	}
	applicability["selection_digest"] = digest
	projection, digestErr := admission.AdmitFragment(validator, admission.ControlArtifactReference, observerRef("projection", "input-projection", observerReferenceDigest), observerLimits())
	if digestErr != nil {
		return nil, digestErr
	}
	results := map[string]map[string]any{}
	for _, row := range observerRows(evaluation["results"]) {
		doc := observerObject(row)
		slot, _ := doc["slot_id"].(string)
		results[slot] = doc
	}
	if observerObject(results["rule"]["payload"]) == nil {
		return nil, errObservation
	}
	observerObject(results["rule"]["payload"])["disposition"] = observerTextDeny
	effect := map[string]any{observerTextKind: observerTextEffectRequest, "effect_id": "effect-1", "key": map[string]any{"run_ref": observerObject(scope["run"])["ref"], "trigger_root": scope["trigger_root"], "rule_id": "effect-rule", "rule_revision": "rev1", "slot": "effect-1", "firing_epoch": "epoch-1"}, "rule": observerRef("rule", "effect-rule", observerReferenceDigest), "authority": scope["authority"], "phase": "independent", "parent_outcome": "none", "allowed_parent_dispositions": []string{observerTextPermit, observerTextDeny, "withhold"}, "originating_principal_ref": observerTextOperatorRed, "trigger": scope["trigger"], "predecessor_effect_ids": []any{}, observerTextTarget: map[string]any{observerTextKind: "handoff", observerTextParticipantAddress: observerParticipant, observerTextEpisodeID: observerEpisode, "expected_state_revision": json.Number("0"), "prior_controller_ref": observerParticipant, "resulting_controller_ref": "participant.behavior.supervisor-agent", "transition": observerRef("control", observerControlSpec+".permitted-transition.take", observerReferenceDigest), "completion_obligation": observerRef("evidence", observerTextEntitiesBlueTeam, observerReferenceDigest)}, "evidence": []any{observerRef("evidence", "effect-evidence", observerReferenceDigest)}}
	var effectResult map[string]any
	if digestErr = observerDecode(observerJSON(results["rule"]), &effectResult); digestErr != nil {
		return nil, digestErr
	}
	effectResult["result_id"], effectResult["slot_id"], effectResult["payload"] = "result-effect", observerTextEffect, effect
	results[observerTextEffect] = effectResult
	resolver := &observerControlResolver{validator: validator, request: request, support: support, results: results, projection: projection, effect: effect, witnesses: map[string]observerControlContext{}}
	admitted, digestErr := validator.Validate("participant-control-selection-v2", observerJSON(selection), observerLimits(), nil)
	if digestErr != nil {
		return nil, digestErr
	}
	stages := map[string]control.ControlStageBinding{}
	for _, raw := range observerRows(selection["slots"]) {
		row := observerObject(raw)
		id, _ := row["slot_id"].(string)
		stages[id] = control.ControlStageBinding{UnavailableProjection: projection}
	}
	return control.NewParticipantControlBinding(control.ControlInstallation{Selection: admitted, ResolverV2: resolver, ProvidersV2: map[string]backend.ParticipantControlProviderV2{"influence": resolver, "other": resolver}, Stages: stages, ContractDigests: map[string]string{"participant-control-selection-v2": "sha256:3bd04daea14c39d82c87fe542ae733bf6383a39b274d44a27e5ff7722a46d606", "participant-control-evaluation-v2": "sha256:4c2606116c2262f1c7360b84488c0d125f0e975c2aea94d459a0988df034c9bf"}})
}
func (r *observerControlResolver) Resolve(_ context.Context, input map[string]any) (*control.ControlResolution, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cut, ok := input["crossing"].(control.CrossingCut)
	if !ok {
		return nil, errObservation
	}
	prepared, err := r.prepareControlRequest(input, cut)
	if err != nil {
		return nil, err
	}
	resolution := &control.ControlResolution{Request: prepared.request, IncumbentGateDisposition: observerTextPermit, IncumbentGateEvidence: r.projection}
	witness, err := r.controlWitness(cut, prepared, resolution)
	if err != nil {
		return nil, err
	}
	r.current, err = observerHash(prepared.request.Document())
	if err != nil {
		return nil, err
	}
	r.witnesses[r.current] = witness
	return resolution, nil
}

type observerPreparedControl struct {
	document map[string]any
	digest   string
	support  []any
	request  admission.Fragment
}

func (r *observerControlResolver) prepareControlRequest(input map[string]any, cut control.CrossingCut) (observerPreparedControl, error) {
	document, err := observerCopy(r.request)
	if err != nil {
		return observerPreparedControl{}, err
	}
	scope, err := observerControlScope(input, cut, document)
	if err != nil {
		return observerPreparedControl{}, err
	}
	support := r.support
	if cut.Intent.InteractionKind != "action-proposal" {
		support = nil
		observerInapplicableControl(document)
	}
	digest, err := observerHash(scope)
	if err != nil {
		return observerPreparedControl{}, err
	}
	observerObject(document["applicability"])["context_digest"] = digest
	request, err := admission.AdmitFragment(r.validator, admission.ParticipantControlRequest, document, observerLimits())
	if err != nil {
		return observerPreparedControl{}, err
	}
	return observerPreparedControl{document: document, digest: digest, support: support, request: request}, nil
}
func observerControlScope(input map[string]any, cut control.CrossingCut, document map[string]any) (map[string]any, error) {
	var crossing map[string]any
	if err := observerDecode(observerJSON(cut.Decision), &crossing); err != nil {
		return nil, err
	}
	occurrence := observerObject(crossing["occurrence"])
	scope := observerObject(document["context"])
	subject, err := observerCopy(observerObject(occurrence["subject"]))
	if err != nil {
		return nil, err
	}
	scope["subject"], scope["policy"] = subject, occurrence["policy"]
	scope["controller_ref"] = cut.Intent.ControllerRef
	scope["direction"], scope["sink_ref"], scope["audience_ref"] = cut.Intent.Direction, input["sink_kind"], cut.Intent.AudienceScopeRef
	if cut.Intent.InteractionKind != "action-proposal" {
		scope["depth"] = json.Number("1")
		scope["provider_states"] = []any{}
	}
	baseline, ok := input["snapshot"].(binding.RuntimeSnapshotV1)
	if !ok {
		return nil, errObservation
	}
	if err = observerCausalContext(scope, baseline); err != nil {
		return nil, err
	}
	observerObject(scope["subject"])["subject_revision"] = nil
	observerObject(scope["state_cut"])["cut_ref"] = observerObject(occurrence["policy"])["decision_cut_ref"]
	if len(cut.Intent.AuthorityBasisRefs) == 0 {
		return nil, errObservation
	}
	scope["authority"] = observerRef("authority", cut.Intent.AuthorityBasisRefs[0], observerReferenceDigest)
	digest, err := observerHash(crossing)
	if err != nil {
		return nil, err
	}
	scope["crossing"] = observerRef("crossing", crossing["event_id"], digest)
	heads, _ := input["expected_history_head_refs"].([]string)
	refs := []any{}
	for _, head := range heads {
		refs = append(refs, observerRef("history", head, observerReferenceDigest))
	}
	scope["expected_history_heads"] = refs
	return scope, nil
}
func observerInapplicableControl(document map[string]any) {
	applicable := observerObject(document["applicability"])
	applicable["applicable_slot_ids"], applicable["required_slot_ids"] = []any{}, []any{}
	for _, value := range observerRows(applicable["coverage"]) {
		row := observerObject(value)
		row["status"], row["slot_ids"] = "proven-inapplicable", []any{}
	}
}
func (r *observerControlResolver) controlWitness(cut control.CrossingCut, prepared observerPreparedControl, resolution *control.ControlResolution) (observerControlContext, error) {
	document, scope := prepared.document, observerObject(prepared.document["context"])
	witness := observerControlContext{cut: admission.ControlResolutionSnapshot{AdmittedRequest: observerJSON(document), AdmittedCrossing: observerJSON(scope["crossing"]), IncumbentGateDisposition: observerTextPermit, InstalledBindings: observerIndex(observerObject(document["selection"])["bindings"], "instance_id"), ResolvedCoverage: observerIndex(observerObject(document["applicability"])["coverage"], "obligation_id"), ResolvedSupport: map[[2]string][]byte{}, ResolvedResults: map[string][]byte{}, AuthorizedEffects: map[string][]byte{}}}
	if err := r.attachControlSupport(prepared, resolution, &witness); err != nil {
		return witness, err
	}
	for _, value := range []any{document, prepared.support, r.projection.Document()} {
		observerReferences(&witness.cut.SafeReferences, value)
	}
	for _, ref := range slices.Concat(cut.Intent.EvidenceRefs, cut.Intent.RequiredEvidenceRefs) {
		observerReferences(&witness.cut.SafeReferences, observerRef("evidence", ref, observerReferenceDigest))
	}
	for _, ref := range cut.Intent.AuthorityBasisRefs {
		observerReferences(&witness.cut.SafeReferences, observerRef("authority", ref, observerReferenceDigest))
	}
	if err := observerCrossingContext(&witness, cut); err != nil {
		return witness, err
	}
	effectDigest, err := observerHash(r.effect)
	if err != nil {
		return witness, err
	}
	witness.cut.AuthorizedEffects[effectDigest] = observerJSON(scope)
	return witness, nil
}
func (r *observerControlResolver) attachControlSupport(prepared observerPreparedControl, resolution *control.ControlResolution, witness *observerControlContext) error {
	for _, entry := range prepared.support {
		row := observerObject(entry)
		observerObject(row["effective_support"])["context_digest"] = prepared.digest
		fragment, err := admission.AdmitFragment(r.validator, admission.ParticipantControlSupport, row, observerLimits())
		if err != nil {
			return err
		}
		resolution.Support = append(resolution.Support, fragment)
		obligation, _ := row["obligation_id"].(string)
		instance, _ := row["instance_id"].(string)
		witness.cut.ResolvedSupport[[2]string{obligation, instance}] = observerJSON(row)
	}
	return nil
}
func observerCrossingContext(w *observerControlContext, cut control.CrossingCut) error {
	history, _ := cut.NextSnapshot.ParticipantCrossingHistory.Value()
	for _, row := range history[cut.Intent.ParticipantAddress] {
		w.fixture.Crossings = append(w.fixture.Crossings, observerJSON(row))
	}
	subjects, policies := map[string]bool{}, map[string]bool{}
	for _, raw := range w.fixture.Crossings {
		if err := observerCrossingRow(w, raw, subjects, policies); err != nil {
			return err
		}
	}
	w.fixture.Evidence = slices.Concat(cut.Intent.EvidenceRefs, cut.Intent.RequiredEvidenceRefs)
	w.fixture.Authority = slices.Clone(cut.Intent.AuthorityBasisRefs)
	return nil
}
func observerSafeReferences(out *[][]byte, kind string, values []any) {
	for _, ref := range values {
		if text, ok := ref.(string); ok {
			observerReferences(out, observerRef(kind, text, observerReferenceDigest))
		}
	}
}
func observerCrossingRow(w *observerControlContext, raw json.RawMessage, subjects, policies map[string]bool) error {
	var record map[string]any
	if err := observerDecode(raw, &record); err != nil {
		return err
	}
	event := observerObject(record["occurrence"])
	observerSafeReferences(&w.cut.SafeReferences, "authority", observerRows(event["authority_basis_refs"]))
	for _, key := range []string{"evidence_refs", "required_evidence_refs"} {
		observerSafeReferences(&w.cut.SafeReferences, "evidence", observerRows(event[key]))
	}
	for _, item := range []struct {
		name string
		seen map[string]bool
		rows *[]json.RawMessage
	}{{"subject", subjects, &w.fixture.Subjects}, {"policy", policies, &w.fixture.Policies}} {
		digest, err := observerHash(event[item.name])
		if err != nil {
			return err
		}
		if !item.seen[digest] {
			item.seen[digest] = true
			*item.rows = append(*item.rows, observerJSON(event[item.name]))
		}
	}
	return nil
}

//nolint:ireturn // The control contract fixes the returned context interface.
func (r *observerControlResolver) ValidationContext(_ context.Context, request admission.Fragment) (admission.ControlResolutionContext, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key, err := observerHash(request.Document())
	if err != nil {
		return nil, err
	}
	witness, ok := r.witnesses[key]
	if !ok {
		return nil, errObservation
	}
	return witness, nil
}

//nolint:ireturn // Only admission mints the sealed fragment.
func (r *observerControlResolver) Projection(context.Context, admission.Fragment, string, []admission.Fragment) (admission.Fragment, error) {
	return r.projection, nil
}
func (r *observerControlResolver) ResolveStage(_ context.Context, invocation admission.Fragment) ([]admission.Fragment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	call := observerObject(invocation.Document())
	ids := observerRows(call["requested_slot_ids"])
	if len(ids) != 1 {
		return nil, errObservation
	}
	id, _ := ids[0].(string)
	var result map[string]any
	if err := observerDecode(observerJSON(r.results[id]), &result); err != nil || result == nil {
		return nil, errObservation
	}
	digest, digestErr := observerHash(call)
	if digestErr != nil {
		return nil, digestErr
	}
	result["invocation_digest"], result["context_digest"], result["binding_digest"] = digest, call["context_digest"], call["binding_digest"]
	fragment, digestErr := admission.AdmitFragment(r.validator, admission.ParticipantControlStageResult, result, observerLimits())
	if digestErr != nil {
		return nil, digestErr
	}
	witness := r.witnesses[r.current]
	witness.cut.ResolvedResults[id] = observerJSON(fragment.Document())
	observerReferences(&witness.cut.SafeReferences, fragment.Document())
	r.witnesses[r.current] = witness
	return []admission.Fragment{fragment}, nil
}
func (*observerControlResolver) EffectOperation(_ context.Context, _ admission.Fragment, _ admission.ControlResolutionContext) (*control.EffectOperation, error) {
	validator, err := admission.New()
	if err != nil {
		return nil, err
	}
	intent, err := admission.AdmitFragment(validator, admission.ParticipantControlIntent, map[string]any{observerTextKind: "handoff", "declaration_ref": observerControlSpec + ".permitted-transition.take", observerTextEpisodeID: observerEpisode, "client_correlation_id": "switch-controller", "policy_revision": "1.0.0", "expected_state_revision": json.Number("0"), "provenance_refs": []any{"provenance:observer"}, "evidence_refs": []any{observerTextEntitiesBlueTeam}, "object_marking_refs": []any{observerTextMarkingRed}, "limitation_refs": []any{"limitation:bounded-handoff"}, "completion_evidence_ref": observerTextEntitiesBlueTeam, "application": map[string]any{"semantics": "mixed-control-policy-occurrence/rev1", "policy_ref": observerControlSpec + ".mixed-control-policy", "prior_state_ref": observerControlSpec + ".controller-state.autonomous", "expected_history_head": json.Number("0"), "effective_order": json.Number("10")}}, observerLimits())
	evidence := observerEvidence()
	return &control.EffectOperation{Kind: control.HandoffEffect, Intent: intent, CrossingEvidence: &evidence}, err
}
func (f *observerFixture) observeEffects(ctx context.Context) (*crossingObservation, error) {
	var effects []control.EffectRealization
	observed, err := f.capture(ctx, "plain", "p0", "dispatch_participant_control_effects", func(session context.Context) (binding.OperationReceiptV1, error) {
		var checkErr error
		effects, checkErr = f.plane.DispatchParticipantControlEffects(session, f.identity, observerParticipant)
		return binding.OperationReceiptV1{}, checkErr
	})
	if err == nil {
		observed.Result = effects
	}
	return observed, err
}

type observerLiveCut struct{}

func (observerLiveCut) ResolveCut(_ context.Context, _ admission.Fragment, intent admission.Fragment, _ binding.RuntimeSnapshotV1) (control.LiveCut, error) {
	cut := control.LiveCut{RequestRef: "episode-admission", ActiveAuthorityBasisRefs: []string{"entities.red-team", observerTextEntitiesBlueTeam}, AuthorizedScopeRefs: []string{"provision.node.web"}, EvidenceRefs: []string{"entities.red-team", observerTextEntitiesBlueTeam}}
	if intent != nil {
		cut.RequestRef, cut.EffectiveOrder = "switch-controller", 10
	}
	return cut, nil
}

// Read the actual retained scope. The synthetic resolver never invents a fresh
// causal root to escape an earlier claim or its resource accounting.
func observerCausalContext(scope map[string]any, snapshot binding.RuntimeSnapshotV1) error {
	c := observerCausalHistory{claims: map[string]map[string]any{}, firings: map[[2]string]map[string]bool{}}
	histories, _ := snapshot.ParticipantControlEvaluationHistory.Value()
	for _, history := range histories {
		if len(history) > 4096 {
			return errObservation
		}
		for _, raw := range history {
			var row map[string]any
			if err := observerDecode(observerJSON(raw), &row); err != nil {
				return err
			}
			if err := c.collect(scope, row); err != nil {
				return err
			}
		}
	}
	claims := c.sortedClaims()
	scope["attempt"] = json.Number(strconv.FormatInt(c.attempt+1, 10))
	scope["effects_consumed"] = json.Number(strconv.FormatInt(max(c.consumed, int64(len(c.claims))), 10))
	scope["prior_effect_claims"], scope["rule_firings"] = claims, c.sortedFirings()
	return nil
}

type observerCausalHistory struct {
	claims            map[string]map[string]any
	firings           map[[2]string]map[string]bool
	attempt, consumed int64
}

func observerInteger(v any) int64 { n, _ := v.(json.Number); i, _ := n.Int64(); return i }
func (c *observerCausalHistory) collect(scope, row map[string]any) error {
	previous := observerObject(observerObject(row["request"])["context"])
	if previous["trigger_root"] != scope["trigger_root"] || observerObject(previous["run"])["ref"] != observerObject(scope["run"])["ref"] {
		return nil
	}
	c.attempt = max(c.attempt, observerInteger(previous["attempt"]))
	c.consumed = max(c.consumed, observerInteger(previous["effects_consumed"]))
	if err := c.priorClaims(observerRows(previous["prior_effect_claims"])); err != nil {
		return err
	}
	if err := c.dispatchedClaims(observerObject(row["effect_plan"]), observerObject(row["commit"])); err != nil {
		return err
	}
	c.priorFirings(observerRows(previous["rule_firings"]))
	return nil
}
func (c *observerCausalHistory) priorClaims(rows []any) error {
	for _, value := range rows {
		claim := observerObject(value)
		key, err := observerHash(claim["key"])
		if err != nil {
			return err
		}
		if old := c.claims[key]; old != nil && !sameObserverValue(old, claim) {
			return errObservation
		}
		c.claims[key] = claim
	}
	return nil
}
func (c *observerCausalHistory) dispatchedClaims(plan, commit map[string]any) error {
	admitted := map[string]bool{}
	for _, id := range observerRows(commit["dispatchable_effect_ids"]) {
		name, _ := id.(string)
		admitted[name] = true
	}
	for _, value := range observerRows(plan["effects"]) {
		effect := observerObject(value)
		id, _ := effect["effect_id"].(string)
		if !admitted[id] {
			continue
		}
		key, err := observerHash(effect["key"])
		if err != nil {
			return err
		}
		digest, err := observerHash(effect)
		if err != nil {
			return err
		}
		c.claims[key] = map[string]any{"effect_id": id, "key": effect["key"], "content_digest": digest}
	}
	return nil
}
func (c *observerCausalHistory) firing(rule, revision, epoch string) {
	key := [2]string{rule, revision}
	if c.firings[key] == nil {
		c.firings[key] = map[string]bool{}
	}
	c.firings[key][epoch] = true
}
func (c *observerCausalHistory) priorFirings(rows []any) {
	for _, value := range rows {
		row := observerObject(value)
		rule, _ := row["rule_id"].(string)
		revision, _ := row["rule_revision"].(string)
		key := [2]string{rule, revision}
		if c.firings[key] == nil {
			c.firings[key] = map[string]bool{}
		}
		for _, epoch := range observerRows(row["firing_epochs"]) {
			text, _ := epoch.(string)
			c.firings[key][text] = true
		}
	}
}
func (c *observerCausalHistory) sortedClaims() []any {
	keys := make([]string, 0, len(c.claims))
	for key := range c.claims {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	out := make([]any, 0, len(keys))
	for _, key := range keys {
		claim := c.claims[key]
		out = append(out, claim)
		body := observerObject(claim["key"])
		rule, _ := body["rule_id"].(string)
		revision, _ := body["rule_revision"].(string)
		epoch, _ := body["firing_epoch"].(string)
		c.firing(rule, revision, epoch)
	}
	return out
}
func (c *observerCausalHistory) sortedFirings() []any {
	rules := make([][2]string, 0, len(c.firings))
	for key := range c.firings {
		rules = append(rules, key)
	}
	slices.SortFunc(rules, func(a, b [2]string) int { return slices.Compare(a[:], b[:]) })
	out := make([]any, 0, len(rules))
	for _, key := range rules {
		epochs := make([]string, 0, len(c.firings[key]))
		for epoch := range c.firings[key] {
			epochs = append(epochs, epoch)
		}
		slices.Sort(epochs)
		values := make([]any, len(epochs))
		for i, epoch := range epochs {
			values[i] = epoch
		}
		out = append(out, map[string]any{"rule_id": key[0], "rule_revision": key[1], "firing_epochs": values})
	}
	return out
}
