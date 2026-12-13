package control

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const (
	controlEffectPrefix      = "control-effect:"
	controlEffectOwnerPrefix = "control-effect-owner:"
)

type controlEffectIdentity struct {
	actor, target, parent string
	scopes                []string
	audiences             []ParticipantAudienceBinding
	causal                *controlEffectCausalParent
}

type controlEffectCausalParent struct {
	run, root string
	depth     int64
}

func (i controlEffectIdentity) ActorRef() string  { return i.actor }
func (i controlEffectIdentity) TargetRef() string { return i.target }
func (i controlEffectIdentity) ScopeRef() string {
	if len(i.scopes) > 0 {
		return i.scopes[0]
	}
	return ""
}
func (i controlEffectIdentity) AuthorizationScopes() []string { return slices.Clone(i.scopes) }
func (i controlEffectIdentity) ParticipantAudienceSubjects() []ParticipantAudienceBinding {
	return slices.Clone(i.audiences)
}

func controlEffectPrincipal(origin provider.OperationAdmissionContext, participant, parent string) controlEffectIdentity {
	grant := controlEffectIdentity{actor: origin.ActorID, target: origin.TargetScope, parent: parent}
	controller, audience := "participant-control:"+participant+":", "participant-audience:"+participant+":"
	for _, scope := range origin.AuthorizationScope {
		if ref, ok := strings.CutPrefix(scope, audience); ok && validReference(ref) {
			grant.audiences = append(grant.audiences, ParticipantAudienceBinding{participant, ref})
		}
		if strings.HasPrefix(scope, controller) || strings.HasPrefix(scope, audience) || scope == operatorScope || scope == backendScope || scope == auditorScope {
			grant.scopes = append(grant.scopes, scope)
		}
	}
	return grant
}

type boundControlEffect struct {
	operation EffectOperation
	scope     map[string]any
	target    map[string]any
	cut       *provider.SnapshotState
	v2        bool
}

func (p *runtimeOwner) bindControlEffect(ctx context.Context, evaluation controlEvaluation, participant string,
	document map[string]any) (boundControlEffect, error) {
	v2 := evaluation.Version == controlEvaluationV2Wire
	profile := admission.ParticipantControlEffectRequest
	if v2 {
		profile = admission.ParticipantControlEffectRequestV2
	}
	fragment, err := admission.AdmitFragment(p.validator, profile, document, snapshotLimits())
	if err != nil {
		return boundControlEffect{}, err
	}
	request, _ := evaluation.request.Document().(map[string]any)
	scope, _ := request[keyContext].(map[string]any)
	target, _ := document["target"].(map[string]any)
	origin := evaluation.origin.AdmissionContext()
	if target[keyParticipantAddress] != participant && target[keyKind] != string(InterruptEffect) || scope[keyParticipantAddress] != participant ||
		v2 && document["originating_principal_ref"] != origin.ActorID {
		return boundControlEffect{}, provider.ErrConflict
	}
	operation, err := boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) (EffectOperation, error) {
		witness, witnessErr := evaluation.resolver.ValidationContext(ctx, evaluation.request)
		if witnessErr != nil || !componentPresent(witness) {
			return EffectOperation{}, provider.ErrConflict
		}
		resolved, operationErr := evaluation.resolver.EffectOperation(ctx, fragment, witness)
		if operationErr != nil || resolved == nil {
			return EffectOperation{}, provider.ErrConflict
		}
		return copyEffectOperation(*resolved)
	})
	if err != nil {
		return boundControlEffect{}, err
	}
	bound := boundControlEffect{operation: operation, scope: scope, target: target, v2: v2}
	if !p.controlEffectMatches(ctx, bound, controlEffectPrincipal(origin, participant, "")) {
		return boundControlEffect{}, provider.ErrConflict
	}
	return bound, nil
}

func copyEffectOperation(input EffectOperation) (EffectOperation, error) {
	out := input
	if input.CrossingEvidence != nil {
		e := *input.CrossingEvidence
		e.RequiredEvidenceRefs, e.ProvenanceRefs, e.EvidenceRefs = slices.Clone(e.RequiredEvidenceRefs), slices.Clone(e.ProvenanceRefs), slices.Clone(e.EvidenceRefs)
		e.ObjectMarkingRefs, e.LossAndLimitations = slices.Clone(e.ObjectMarkingRefs), slices.Clone(e.LossAndLimitations)
		out.CrossingEvidence = &e
	}
	if input.ParticipantAddress != nil {
		out.ParticipantAddress = new(*input.ParticipantAddress)
	}
	if err := copyEffectCarrier(input.View, &out.View); err != nil {
		return EffectOperation{}, err
	}
	if err := copyEffectCarrier(input.InjectApplication, &out.InjectApplication); err != nil {
		return EffectOperation{}, err
	}
	if err := copyEffectCarrier(input.InjectRequest, &out.InjectRequest); err != nil {
		return EffectOperation{}, err
	}
	return out, nil
}

func copyEffectCarrier[T any](input *T, out **T) error {
	if input == nil {
		return nil
	}
	raw, err := json.Marshal(input)
	if err != nil || len(raw) > maxControlEvaluationBytes {
		return invalidCommand()
	}
	var detached T
	if err := json.Unmarshal(raw, &detached); err != nil {
		return err
	}
	*out = &detached
	return nil
}

func (p *runtimeOwner) controlEffectMatches(ctx context.Context, effect boundControlEffect, principal controlEffectIdentity) bool {
	op, scope, target := effect.operation, effect.scope, effect.target
	if target[keyKind] != string(op.Kind) {
		return false
	}
	if effect.v2 && op.Kind == InjectEffect {
		return p.controlWorldInjectMatches(effect)
	}
	if op.CrossingEvidence == nil || op.CrossingEvidence.AudienceScopeRef != scope["audience_ref"] {
		return false
	}
	switch op.Kind {
	case InjectEffect:
		if op.InjectApplication != nil {
			return controlDeliveryMatches(effect)
		}
		if op.View == nil {
			return false
		}
		view, err := transportObject(*op.View)
		cut, _ := scope["state_cut"].(map[string]any)
		disclosure, _ := target["disclosure_ref"].(map[string]any)
		return err == nil && target[keyParticipantAddress] == view[keyParticipantAddress] && target[keyEpisodeID] == view[keyEpisodeID] &&
			target["result_item_ref"] == view["view_id"] && cut["cut_ref"] == view["source_snapshot_ref"] && disclosure[keyReference] == view["visibility_projection_ref"]
	case HandoffEffect, InterruptEffect:
		return p.controlInterventionMatches(ctx, effect, principal)
	default:
		return false
	}
}

func controlDeliveryMatches(effect boundControlEffect) bool {
	app := effect.operation.InjectApplication
	if app == nil {
		return false
	}
	participant, _ := app.ParticipantAddress.Value()
	episode, _ := app.EpisodeId.Value()
	address, _ := app.DeliveryAddress.Value()
	digest, _ := app.DeliveryDigest.Value()
	target := effect.target
	ref, _ := target["delivery_ref"].(map[string]any)
	return target[keyParticipantAddress] == participant && target[keyEpisodeID] == episode && ref[keyReference] == address && ref[keyDigest] == digest
}

func (p *runtimeOwner) controlWorldInjectMatches(effect boundControlEffect) bool {
	op, target := effect.operation, effect.target
	if op.InjectRequest == nil || p.inject == nil || !componentPresent(p.target.components.Orchestrator) {
		return false
	}
	request, err := transportObject(*op.InjectRequest)
	if err != nil || !sameWire(request, target["world_request"]) {
		return false
	}
	placement, _ := request["placement"].(map[string]any)
	return (op.InjectApplication == nil || controlDeliveryMatches(effect)) && placement[keyKind] == injectScheduleKind &&
		request["inject"] == target["inject_ref"] && placement["event"] == target["event_ref"] &&
		placement["script"] == target["script_ref"] && placement["story"] == target["story_ref"]
}

func (p *runtimeOwner) controlInterventionMatches(ctx context.Context, effect boundControlEffect, identity controlEffectIdentity) bool {
	op, scope, target := effect.operation, effect.scope, effect.target
	if p.mixed == nil || admission.CheckFragment(op.Intent, admission.ParticipantControlIntent) != nil {
		return false
	}
	intent, _ := op.Intent.Document().(map[string]any)
	participant, _ := scope[keyParticipantAddress].(string)
	spec, transition, prior, err := p.selectControlTransition(identity, participant, intent)
	if err != nil || scope[keyEpisodeID] != intent[keyEpisodeID] {
		return false
	}
	if op.Kind == InterruptEffect {
		return effect.v2 && controlCancellationMatches(effect, intent, participant)
	}
	declaration, _ := target[keyTransition].(map[string]any)
	completion, _ := target["completion_obligation"].(map[string]any)
	if intent[keyKind] != string(HandoffEffect) || intent[keyDeclarationRef] != declaration[keyReference] || intent["completion_evidence_ref"] != completion[keyReference] ||
		target[keyEpisodeID] != intent[keyEpisodeID] || target[keyParticipantAddress] != participant ||
		!sameWire(target["expected_state_revision"], intent["expected_state_revision"]) {
		return false
	}
	return !effect.v2 || p.controlHandoffOwnersMatch(ctx, spec, transition, prior, effect, identity, participant)
}

func (p *runtimeOwner) controlHandoffOwnersMatch(ctx context.Context, spec controlSpecification, edge controlTransition, source controllerState,
	effect boundControlEffect, identity controlEffectIdentity, participant string) bool {
	if spec.Participant != participant {
		return false
	}
	_, destination, _ := controlEdgeStates(spec, edge)
	intent, _ := effect.operation.Intent.Document().(map[string]any)
	if intent[keyControlApplication] != nil {
		plan, err := p.loadControlApplicationPlan(ctx, controlRecordRequest{identity: identity, participant: participant}, spec, effect.operation.Intent)
		if err != nil {
			return false
		}
		edge, source, destination = plan.transition.edge, plan.transition.source, plan.transition.target
	}
	target := effect.target
	return edge.Address == controlChild(target, keyTransition)[keyReference] && source.Controller == target["prior_controller_ref"] &&
		destination.Controller == target["resulting_controller_ref"]
}

func controlCancellationMatches(effect boundControlEffect, intent map[string]any, participant string) bool {
	op, target := effect.operation, effect.target
	application, _ := intent[keyControlApplication].(map[string]any)
	authority, _ := target["lifecycle_authority"].(map[string]any)
	revision, _ := intent["target_revision"].(json.Number)
	return op.ParticipantAddress != nil && *op.ParticipantAddress == participant && intent[keyKind] == cancellationAction &&
		target["operation"] == "cancel" && target["target_kind"] == executionPhase && intent["target_kind"] == attemptKind &&
		intent["target_ref"] == target["target_ref"] && string(revision) == target["expected_revision"] && application["policy_ref"] == authority[keyReference]
}
