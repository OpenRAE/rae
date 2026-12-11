package processor

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

// DecisionExposureScope identifies the participant, selected implementation, and exact projection cut.
type DecisionExposureScope struct {
	ParticipantAddress, EpisodeID, ObservationPoint, AudienceScopeRef                                             string
	ImplementationSelectionRef, DecisionControlMode                                                               string
	ProjectionPolicyRef, ProjectionPolicyRevision, ProjectionPolicyDecisionRef, ExposurePolicyRef, DecisionCutRef string
	ObservationOrder, DecisionEpoch                                                                               int64
}

// DecisionExposurePolicy returns the selected apparatus and the effective projection policy at one cut.
type DecisionExposurePolicy struct {
	Implementation                                                                                                         admission.Fragment
	ImplementationSelectionRef, ProjectionPolicyRef, ProjectionPolicyRevision, ProjectionPolicyDecisionRef, DecisionCutRef string
	EffectiveFromOrder                                                                                                     int64
	EffectiveThroughOrder                                                                                                  *int64
	EvidenceRefs, ProvenanceRefs, Limitations                                                                              []string
}

// DecisionExposureQuery requests one item's authorization and optional v1 observed occurrence.
type DecisionExposureQuery struct {
	Scope                                          DecisionExposureScope
	ItemRef, AuthorizationRecordRef, OccurrenceRef string
}

// DecisionExposureAuthorization carries an independent per-item decision in the published binding shape.
// A v1 resolver supplies the validity window of that authorization.
type DecisionExposureAuthorization struct {
	Binding                                       json.RawMessage
	ImplementationSelectionRef, BackendSupportRef string
	EffectiveFromOrder                            int64
	EffectiveThroughOrder                         *int64
}

// DecisionExposureResolver resolves policies and authorizations from trusted apparatus and runtime evidence.
type DecisionExposureResolver interface {
	ResolveDecisionExposurePolicy(ctx context.Context, scope DecisionExposureScope) (DecisionExposurePolicy, error)
	ResolveDecisionExposure(ctx context.Context, query DecisionExposureQuery) (DecisionExposureAuthorization, error)
}

func (p decisionProjection) projectExposure(ctx context.Context, resolver DecisionExposureResolver,
	events []participantHistoryEvent, items map[string]bool) ([]any, error) {
	requested, _ := p.assurance["exposure_bindings"].([]any)
	if len(items) > decisionMaxItems || len(items) != len(requested) || ctx.Err() != nil {
		return nil, invalidDecisionSurface()
	}
	index := map[string]DecisionExposureQuery{}
	for _, row := range requested {
		item, _ := row.(map[string]any)
		query := DecisionExposureQuery{p.scope, decisionText(item, "item_ref"), decisionText(item, "authorization_record_ref"), decisionText(decisionChild(item, "realization"), "occurrence_ref")}
		if !items[query.ItemRef] || query.AuthorizationRecordRef == "" || index[query.ItemRef].ItemRef != "" || p.v2 && item["realization"] != nil {
			return nil, invalidDecisionSurface()
		}
		index[query.ItemRef] = query
	}
	policy, err := p.resolveExposurePolicy(ctx, resolver, p.scope)
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(index))
	for _, item := range slices.Sorted(maps.Keys(index)) {
		query := index[item]
		binding, err := p.resolveExposureItem(ctx, resolver, policy, query)
		if err != nil {
			return nil, err
		}
		if err := p.bindExposureRealization(ctx, resolver, query, binding, events); err != nil {
			return nil, err
		}
		out = append(out, binding)
	}
	return out, nil
}

func (p decisionProjection) resolveExposurePolicy(ctx context.Context, resolver DecisionExposureResolver, scope DecisionExposureScope) (map[string]any, error) {
	if ctx.Err() != nil {
		return nil, invalidDecisionSurface()
	}
	decision, err := resolver.ResolveDecisionExposurePolicy(ctx, scope)
	if err != nil || ctx.Err() != nil || decision.ImplementationSelectionRef != scope.ImplementationSelectionRef || decision.ProjectionPolicyRef != scope.ProjectionPolicyRef ||
		decision.ProjectionPolicyRevision != scope.ProjectionPolicyRevision || admission.CheckFragment(decision.Implementation, admission.ParticipantImplementationSelection) != nil {
		return nil, invalidDecisionSurface()
	}
	if !p.policyBindsCut(decision, scope) {
		return nil, invalidDecisionSurface()
	}
	selection, _ := decision.Implementation.Document().(map[string]any)
	policy := decisionChild(selection, "exposure_policy")
	if selection["participant_address"] != scope.ParticipantAddress || selection["selected_decision_surface_mode"] != scope.DecisionControlMode ||
		policy["policy_id"] != scope.ExposurePolicyRef || decisionText(policy, "policy_version") == "" || decisionText(policy, "policy_digest") == "" {
		return nil, invalidDecisionSurface()
	}
	return policy, nil
}

func (p decisionProjection) policyBindsCut(decision DecisionExposurePolicy, scope DecisionExposureScope) bool {
	if !p.v2 {
		return decisionOrderWithin(scope.ObservationOrder, decision.EffectiveFromOrder, decision.EffectiveThroughOrder)
	}
	return scope.DecisionCutRef != "" && scope.ProjectionPolicyDecisionRef != "" && decision.DecisionCutRef == scope.DecisionCutRef &&
		decision.ProjectionPolicyDecisionRef == scope.ProjectionPolicyDecisionRef && decisionRefsCarried(decision.EvidenceRefs, p.assurance["evidence_refs"]) &&
		decisionRefsCarried(decision.ProvenanceRefs, p.assurance["provenance_refs"]) && len(decision.Limitations) > 0 && participantUniqueStrings(decision.Limitations)
}

func decisionOrderWithin(order, start int64, end *int64) bool {
	return start >= 0 && order >= start && (end == nil || order <= *end)
}

func decisionRefsCarried(given []string, carried any) bool {
	return len(given) > 0 && participantUniqueStrings(given) && len(participantStringDifference(given, decisionStrings(carried))) == 0
}

func (p decisionProjection) resolveExposureItem(ctx context.Context, resolver DecisionExposureResolver, policy map[string]any,
	query DecisionExposureQuery) (map[string]any, error) {
	if ctx.Err() != nil || !decisionPolicyPermits(policy, query.ItemRef) {
		return nil, invalidDecisionSurface()
	}
	binding, err := p.lookupExposureItem(ctx, resolver, query)
	if err != nil || !decisionExposureMatches(binding, policy, query) {
		return nil, invalidDecisionSurface()
	}
	if p.v2 {
		if binding["decision_cut_ref"] != query.Scope.DecisionCutRef || binding["projection_policy_decision_ref"] != query.Scope.ProjectionPolicyDecisionRef ||
			decisionInteger(binding["decision_epoch"]) != query.Scope.DecisionEpoch || binding["realization"] != nil {
			return nil, invalidDecisionSurface()
		}
	} else {
		binding["observation_order"], binding["observation_point"] = decisionOrder(query.Scope.ObservationOrder), query.Scope.ObservationPoint
	}
	return binding, nil
}

func (p decisionProjection) lookupExposureItem(ctx context.Context, resolver DecisionExposureResolver, query DecisionExposureQuery) (map[string]any, error) {
	resolved, err := resolver.ResolveDecisionExposure(ctx, query)
	if err != nil || ctx.Err() != nil || resolved.BackendSupportRef == "" || resolved.ImplementationSelectionRef != query.Scope.ImplementationSelectionRef {
		return nil, invalidDecisionSurface()
	}
	if !p.v2 && !decisionOrderWithin(query.Scope.ObservationOrder, resolved.EffectiveFromOrder, resolved.EffectiveThroughOrder) {
		return nil, invalidDecisionSurface()
	}
	return decisionObject(resolved.Binding)
}

func decisionPolicyPermits(policy map[string]any, ref string) bool {
	if slices.Contains(decisionStrings(policy["withheld_refs"]), ref) {
		return false
	}
	return slices.Contains(decisionStrings(policy["disclosed_refs"]), ref) || slices.Contains(decisionStrings(policy["tool_affordance_refs"]), ref) ||
		slices.Contains(decisionStrings(policy["visibility_scope_refs"]), ref)
}

func decisionExposureMatches(binding, policy map[string]any, query DecisionExposureQuery) bool {
	s := query.Scope
	return binding["item_ref"] == query.ItemRef && binding["authorization_record_ref"] == query.AuthorizationRecordRef &&
		binding["participant_address"] == s.ParticipantAddress && binding["episode_id"] == s.EpisodeID && binding["audience_scope_ref"] == s.AudienceScopeRef &&
		binding["projection_policy_ref"] == s.ProjectionPolicyRef && binding["projection_policy_revision"] == s.ProjectionPolicyRevision &&
		binding["exposure_policy_ref"] == s.ExposurePolicyRef && binding["exposure_policy_version"] == policy["policy_version"] &&
		binding["exposure_policy_digest"] == policy["policy_digest"]
}

func (p decisionProjection) bindExposureRealization(ctx context.Context, resolver DecisionExposureResolver, query DecisionExposureQuery,
	binding map[string]any, events []participantHistoryEvent) error {
	if p.v2 {
		return nil
	}
	realization := decisionChild(binding, "realization")
	if query.OccurrenceRef == "" && realization == nil {
		binding["realization"] = nil
		return nil
	}
	if decisionText(realization, "occurrence_ref") != query.OccurrenceRef || query.OccurrenceRef == "" || realization["item_ref"] != query.ItemRef ||
		decisionText(realization, "authorization_record_ref") == "" || !p.historyBindsExposure(realization, events) {
		return invalidDecisionSurface()
	}
	query.Scope.ObservationOrder = decisionInteger(realization["delivery_order"])
	query.AuthorizationRecordRef, query.OccurrenceRef = decisionText(realization, "authorization_record_ref"), ""
	return p.verifyDeliveryExposure(ctx, resolver, query)
}

func (p decisionProjection) verifyDeliveryExposure(ctx context.Context, resolver DecisionExposureResolver, query DecisionExposureQuery) error {
	query.Scope.ProjectionPolicyRevision = ""
	delivery, err := p.lookupExposureItem(ctx, resolver, query)
	revision := decisionText(delivery, "projection_policy_revision")
	if err != nil || revision == "" {
		return invalidDecisionSurface()
	}
	query.Scope.ProjectionPolicyRevision = revision
	policy, err := p.resolveExposurePolicy(ctx, resolver, query.Scope)
	if err != nil || !decisionPolicyPermits(policy, query.ItemRef) || !decisionExposureMatches(delivery, policy, query) {
		return invalidDecisionSurface()
	}
	delivery["observation_order"], delivery["realization"] = decisionOrder(query.Scope.ObservationOrder), nil
	owner, err := processorAdmissionOwner()
	if err != nil || owner.CheckModelFragment(decisionSurfaceV1, "#/$defs/ParticipantDecisionSurfaceExposureBindingModel", rawJSON(delivery), participantRelationLimits()) != nil {
		return invalidDecisionSurface()
	}
	return nil
}

func (p decisionProjection) historyBindsExposure(realization map[string]any, events []participantHistoryEvent) bool {
	order := decisionInteger(realization["delivery_order"])
	if order < 0 || order > p.scope.ObservationOrder || order >= int64(len(events)) {
		return false
	}
	observed := decisionText(realization, "observation_ref")
	var matching int
	for _, event := range events {
		ref := "participant-observation:" + event.Participant + ":" + event.Episode + ":" + event.Instance
		if event.Type != termObservationEmitted || observed != ref || participantText(event.Boundary) != p.boundary {
			continue
		}
		if realization["occurrence_ref"] != ref+":order-"+strconv.FormatInt(order, 10) ||
			!decisionSameRefs(decisionStrings(realization["evidence_refs"]), observationEvidence(event)) ||
			!decisionSameRefs(decisionStrings(realization["provenance_refs"]), []string{participantText(event.Actor)}) {
			return false
		}
		matching++
	}
	return matching == 1
}

func observationEvidence(event participantHistoryEvent) []string {
	out := slices.Clone(event.details.evidence)
	if event.Result != nil {
		out = append(out, event.Result.EvidenceRefs...)
		for _, row := range event.Result.Preconditions {
			out = append(out, row.EvidenceRefs...)
		}
		for _, row := range event.Result.Effects {
			out = append(out, row.EvidenceRefs...)
		}
	}
	for _, row := range event.Attributions {
		out = append(out, row.Evidence...)
	}
	return out
}

func decisionSameRefs(left, right []string) bool {
	return len(left) > 0 && participantUniqueStrings(left) && len(participantStringDifference(left, right))+len(participantStringDifference(right, left)) == 0
}
