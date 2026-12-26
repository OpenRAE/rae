package processor

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"

	"github.com/OpenRAE/rae/implementations/go/base/address"
	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

const (
	decisionSurfaceV1  = "participant-decision-surface-v1"
	decisionSurfaceV2  = "participant-decision-surface-v2"
	decisionMaxHistory = 4096
	decisionMaxItems   = 1024
)

// ProjectParticipantDecisionSurfaceV1 projects a form at one observation in the supplied snapshot.
func ProjectParticipantDecisionSurfaceV1(ctx context.Context, validator *admission.Validator, model RuntimeModel,
	snapshot binding.RuntimeSnapshotV1, request binding.ParticipantDecisionSurfaceV1, resolver DecisionExposureResolver) (binding.ParticipantDecisionSurfaceV1, error) {
	return projectDecisionSurface(ctx, validator, model, snapshot, request, resolver, false)
}

// ProjectParticipantDecisionSurfaceV2 derives a projected surface at the active decision epoch.
func ProjectParticipantDecisionSurfaceV2(ctx context.Context, validator *admission.Validator, model RuntimeModel,
	snapshot binding.RuntimeSnapshotV1, request binding.ParticipantDecisionSurfaceV2, resolver DecisionExposureResolver) (binding.ParticipantDecisionSurfaceV2, error) {
	return projectDecisionSurface(ctx, validator, model, snapshot, request, resolver, true)
}

type decisionProjection struct {
	scope                   DecisionExposureScope
	view, assurance, output map[string]any
	boundary, specification string
	contract                string
	order                   int
	v2                      bool
}

//nolint:ireturn // Type parameters preserve the two concrete published output versions.
func projectDecisionSurface[T binding.ParticipantDecisionSurfaceV1 | binding.ParticipantDecisionSurfaceV2](ctx context.Context,
	validator *admission.Validator, model RuntimeModel, snapshot binding.RuntimeSnapshotV1, request T,
	resolver DecisionExposureResolver, v2 bool) (result T, err error) {
	defer func() {
		if recover() != nil {
			var zero T
			result, err = zero, invalidDecisionSurface()
		}
	}()
	owned, err := nativeRuntimeModel(model)
	if err != nil || validator == nil || resolver == nil || ctx.Err() != nil {
		return result, invalidDecisionSurface()
	}
	projection, err := prepareDecisionProjection(snapshot, request, v2)
	if err != nil {
		return result, err
	}
	owner, err := projection.authority(owned, snapshot)
	if err != nil {
		return result, err
	}
	if projectionErr := projection.project(ctx, owner, resolver); projectionErr != nil {
		return result, projectionErr
	}
	raw, err := json.Marshal(projection.output)
	if err != nil || validator.CheckPortable(projection.contract, raw, participantRelationLimits()) != nil {
		return result, invalidDecisionSurface()
	}
	if v2 {
		if err := checkAuthoredProjection(ctx, authoredJoin{validator, owned, owner.relation, projection.output, raw}, projection.scope, resolver); err != nil {
			return result, err
		}
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		var zero T
		return zero, invalidDecisionSurface()
	}
	return result, nil
}

func prepareDecisionProjection(snapshot binding.RuntimeSnapshotV1, request any, v2 bool) (decisionProjection, error) {
	raw, err := json.Marshal(request)
	if err != nil {
		return decisionProjection{}, invalidDecisionSurface()
	}
	document, err := decisionObject(raw)
	if err != nil {
		return decisionProjection{}, err
	}
	p := decisionProjection{output: document, view: document, assurance: document, v2: v2, contract: decisionSurfaceV1}
	if v2 {
		p.view, p.assurance = decisionChild(document, "participant_view"), decisionChild(document, "assurance")
		if document["surface_state"] != "projected" || document["delivery"] != nil || p.view == nil || p.assurance == nil {
			return decisionProjection{}, invalidDecisionSurface()
		}
		p.contract = decisionSurfaceV2
	}
	p.scope = decisionScope(p.view, p.assurance)
	p.boundary, p.specification = decisionText(p.assurance, "observation_boundary_address"), decisionText(p.assurance, "behavior_specification_address")
	if !address.Valid(p.scope.ParticipantAddress) || p.scope.EpisodeID == "" {
		return decisionProjection{}, invalidDecisionSurface()
	}
	p.order = int(p.scope.ObservationOrder)
	if v2 {
		anchor := decisionChild(p.assurance, "derivation_anchor")
		p.order, err = decisionAnchorOrder(snapshot, p.scope.ParticipantAddress, anchor, p.scope.DecisionEpoch)
		if err != nil || p.scope.EpisodeID != decisionText(anchor, "episode_id") {
			return decisionProjection{}, invalidDecisionSurface()
		}
	} else if p.scope.ObservationOrder < 0 || p.scope.ObservationOrder >= decisionMaxHistory {
		return decisionProjection{}, invalidDecisionSurface()
	}
	return p, nil
}

func decisionScope(view, assurance map[string]any) DecisionExposureScope {
	return DecisionExposureScope{
		ParticipantAddress: decisionText(view, "participant_address"), EpisodeID: decisionText(view, "episode_id"),
		DecisionControlMode: decisionText(view, "decision_control_mode"), AudienceScopeRef: decisionText(assurance, "audience_scope_ref"),
		ObservationPoint: decisionText(view, "observation_point"), ObservationOrder: decisionInteger(view["observation_order"]),
		DecisionEpoch: decisionInteger(view["decision_epoch"]), ImplementationSelectionRef: decisionText(assurance, "implementation_selection_ref"),
		ProjectionPolicyRef: decisionText(assurance, "projection_policy_ref"), ProjectionPolicyRevision: decisionText(assurance, "projection_policy_revision"),
		ProjectionPolicyDecisionRef: decisionText(assurance, "projection_policy_decision_ref"), ExposurePolicyRef: decisionText(assurance, "exposure_policy_ref"),
		DecisionCutRef: decisionText(decisionChild(decisionChild(assurance, "derivation_anchor"), "state_cut"), "cut_ref"),
	}
}

type decisionProjectionAuthority struct {
	participant   participantBehavior
	specification participantSpecification
	model         *runtimeModel
	relation      map[string]string
	events        []participantHistoryEvent
}

func (p decisionProjection) authority(model *runtimeModel, snapshot binding.RuntimeSnapshotV1) (decisionProjectionAuthority, error) {
	m := model.participants
	actor, behavior := m.behaviors[p.scope.ParticipantAddress], m.specifications[p.specification]
	boundary, known := m.boundaries[p.boundary]
	if !known || !slices.Contains(behavior.ParticipantAddresses, p.scope.ParticipantAddress) ||
		!slices.Contains(behavior.ObservationBoundaryAddresses, p.boundary) || !slices.Contains(actor.ObservationBoundaryAddresses, p.boundary) {
		return decisionProjectionAuthority{}, invalidDecisionSurface()
	}
	if !p.v2 && slices.ContainsFunc(behavior.ToolAffordanceAddresses, func(ref string) bool { return decisionToolScoped(m.tools[ref]) }) {
		return decisionProjectionAuthority{}, invalidDecisionSurface()
	}
	analysis, err := p.history(model, snapshot)
	if err != nil {
		return decisionProjectionAuthority{}, err
	}
	relation := analysis.initialRelation(boundary)
	if p.order >= 0 {
		relation, _ = analysis.effectiveRelation(boundary, p.boundary, p.order, analysis.anchors())
	}
	if relation == nil || analysis.violations.err != nil {
		return decisionProjectionAuthority{}, invalidDecisionSurface()
	}
	return decisionProjectionAuthority{actor, behavior, model, relation, analysis.events}, nil
}

func (p decisionProjection) history(model *runtimeModel, snapshot binding.RuntimeSnapshotV1) (*participantHistoryAnalysis, error) {
	streams, _ := snapshot.ParticipantBehaviorHistory.Value()
	rows := streams[p.scope.ParticipantAddress]
	if len(rows) > decisionMaxHistory {
		return nil, invalidDecisionSurface()
	}
	var records []json.RawMessage
	for _, row := range rows {
		if episode, _ := row.EpisodeId.Value(); episode == p.scope.EpisodeID {
			records = append(records, rawJSON(row))
		}
	}
	if p.order >= len(records) {
		return nil, invalidDecisionSurface()
	}
	analysis := newParticipantHistoryAnalysis(compiledHistoryAuthority(model))
	analysis.normalize(records, p.scope.ParticipantAddress, true)
	if len(analysis.findings) != 0 || analysis.violations.err != nil {
		return nil, invalidDecisionSurface()
	}
	if p.v2 && p.order >= 0 {
		lifecycle, _ := snapshot.ParticipantEpisodeHistory.Value()
		episodes, err := parseParticipantEpisodeRaw(rawJSON(lifecycle[p.scope.ParticipantAddress]))
		if err != nil {
			return nil, invalidDecisionSurface()
		}
		analysis.episodes = episodes
		findings, err := analysis.checks()
		if err != nil || len(findings) > 0 {
			return nil, invalidDecisionSurface()
		}
	}
	return analysis, nil
}

func (p decisionProjection) project(ctx context.Context, authority decisionProjectionAuthority, resolver DecisionExposureResolver) error {
	items := map[string]bool{}
	for _, ref := range decisionStrings(p.view["visible_context_refs"]) {
		if !participantVisible(authority.relation[ref]) {
			return invalidDecisionSurface()
		}
		items[ref] = true
	}
	entries, affordances, err := p.projectActions(authority, items)
	if err != nil {
		return err
	}
	bindings, err := p.projectExposure(ctx, resolver, authority.events, items)
	if err != nil {
		return err
	}
	p.view["action_entries"], p.view["affordance_refs"] = entries, affordances
	p.assurance["exposure_bindings"] = bindings
	if p.v2 {
		if _, present := p.view["redaction_policy_ref"]; !present {
			p.view["redaction_policy_ref"] = nil
		}
		canonical, err := canonjson.JCS(rawJSON(p.view))
		if err != nil {
			return invalidDecisionSurface()
		}
		p.assurance["participant_view_digest"] = digest.SHA256(canonical)
	}
	return nil
}

func (p decisionProjection) projectActions(authority decisionProjectionAuthority, items map[string]bool) ([]any, []string, error) {
	input, _ := p.view["action_entries"].([]any)
	if len(input) > decisionMaxItems {
		return nil, nil, invalidDecisionSurface()
	}
	form := decisionChild(p.view, "form")
	identities, key := decisionFormEntries(form)
	if len(identities) == 0 || !participantUniqueStrings(identities) {
		return nil, nil, invalidDecisionSurface()
	}
	index, err := indexDecisionAssessments(input, key)
	if err != nil {
		return nil, nil, err
	}
	entries, affordances := make([]any, 0, len(identities)), []string{}
	for _, id := range identities {
		entry, refs, err := p.projectAction(authority, index[id])
		if err != nil {
			return nil, nil, err
		}
		entries = append(entries, entry)
		items[decisionText(entry, "action_contract_address")] = true
		for _, ref := range refs {
			if !slices.Contains(affordances, ref) {
				affordances = append(affordances, ref)
			}
			items[ref] = true
		}
	}
	return entries, affordances, nil
}

func indexDecisionAssessments(input []any, key string) (map[string]map[string]any, error) {
	index := map[string]map[string]any{}
	entryIDs, actions := map[string]bool{}, map[string]bool{}
	for _, row := range input {
		entry, _ := row.(map[string]any)
		id, action := decisionText(entry, "entry_id"), decisionText(entry, "action_contract_address")
		if id == "" || action == "" || entryIDs[id] || actions[action] {
			return nil, invalidDecisionSurface()
		}
		entryIDs[id], actions[action], index[decisionText(entry, key)] = true, true, entry
	}
	return index, nil
}

func decisionFormEntries(form map[string]any) ([]string, string) {
	switch form["surface_form"] {
	case "candidate_action_set":
		return decisionStrings(form["candidate_entry_ids"]), "entry_id"
	case "constrained_form":
		return []string{decisionText(form, "action_entry_id")}, "entry_id"
	case "open_ended_generation":
		return decisionStrings(form["allowed_action_contract_addresses"]), "action_contract_address"
	default:
		return nil, ""
	}
}

func (p decisionProjection) projectAction(owner decisionProjectionAuthority, entry map[string]any) (map[string]any, []string, error) {
	ref := decisionText(entry, "action_contract_address")
	action := owner.model.participants.actions[ref]
	visibility := owner.relation[ref]
	if !participantVisible(visibility) || !slices.Contains(owner.participant.ActionContractAddresses, ref) ||
		!slices.Contains(owner.specification.ActionContractAddresses, ref) || action.ArgumentShapeRef == "" || entry["selection_shape_ref"] != action.ArgumentShapeRef {
		return nil, nil, invalidDecisionSurface()
	}
	refs := []string{}
	for _, tool := range owner.specification.ToolAffordanceAddresses {
		value := owner.model.participants.tools[tool]
		if !slices.Contains(value.ActionContractAddresses, ref) || !slices.Contains(value.ObservationBoundaryAddresses, p.boundary) ||
			decisionToolScoped(value) && !slices.Contains(value.ParticipantAddresses, p.scope.ParticipantAddress) {
			continue
		}
		if owner.relation[tool] != visibility {
			return nil, nil, invalidDecisionSurface()
		}
		refs = append(refs, tool)
	}
	result := maps.Clone(entry)
	result["affordance_refs"], result["visibility"] = refs, visibility
	return result, refs, nil
}

func decisionToolScoped(value participantTool) bool {
	return len(value.ParticipantRefs)+len(value.ParticipantRoleRefs) > 0
}

func decisionObject(raw []byte) (map[string]any, error) {
	value, err := ingress.Parse(raw, participantRelationLimits(), ingress.Object)
	if err != nil {
		return nil, invalidDecisionSurface()
	}
	document, _ := value.(map[string]any)
	return document, nil
}

func decisionChild(doc map[string]any, field string) map[string]any {
	value, _ := doc[field].(map[string]any)
	return value
}
func decisionText(doc map[string]any, field string) string {
	value, _ := doc[field].(string)
	return value
}
func decisionStrings(value any) []string {
	list, _ := value.([]any)
	out := make([]string, len(list))
	for i, item := range list {
		out[i], _ = item.(string)
	}
	return out
}

func decisionOrder(order int64) json.Number { return json.Number(strconv.FormatInt(order, 10)) }
func invalidDecisionSurface() error {
	return fault.New(fault.InvalidInput, "processor-participant-decision-surface", nil)
}
