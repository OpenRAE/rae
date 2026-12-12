package control

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const unboundController = "runtime.unbound-participant-controller"

func deliveryToolConflict(code string) error { return fault.New(fault.Conflict, code, nil) }

// toolBinding checks the exact invocation, the unique compiled relation, its
// boundary and targets and the unique installed execution offer.
func (port *deliveryToolPort) toolBinding(request runtimecontract.ToolActionRequest) (*invocationToolBinding, string) {
	invocation := port.invocation
	if request.InvocationActionInstanceID != invocation.id || request.ParticipantAddress != invocation.participant || request.EpisodeID != invocation.episode ||
		request.ParticipantImplementationRef != invocation.implementation || request.ExecutionScopeRef != invocation.scope || request.ExecutionGeneration != invocation.generation {
		return nil, refuseMismatch
	}
	var matches []*invocationToolBinding
	for i := range port.bindings {
		binding := &port.bindings[i]
		if binding.Affordance == request.ToolAffordanceAddress && binding.Action == request.ActionContractAddress && slices.Contains(binding.Participants, request.ParticipantAddress) {
			matches = append(matches, binding)
		}
	}
	switch {
	case len(matches) == 0:
		return nil, refuseBindingUnknown
	case len(matches) > 1:
		return nil, refuseBindingAmbiguous
	case !slices.Contains(matches[0].Boundaries, request.ObservationBoundaryAddress):
		return nil, refuseBoundaryUnbound
	case !subset(request.TargetAddresses, matches[0].Targets):
		return nil, refuseTargetUnbound
	}
	if _, refusal := port.executionOffer(request); refusal != "" {
		return nil, refusal
	}
	return matches[0], ""
}

// executionOffer returns the one installed offer for the action, the
// selected implementation, the targets and the bound temporal contracts.
func (port *deliveryToolPort) executionOffer(request runtimecontract.ToolActionRequest) (deliveryToolOffer, string) {
	offers := matchingDeliveryToolOffers(port.configuration.offers, port.temporal, request.ActionContractAddress, port.invocation.implementation, request.TargetAddresses)
	switch len(offers) {
	case 0:
		return deliveryToolOffer{}, refuseOfferMissing
	case 1:
		return offers[0], ""
	default:
		return deliveryToolOffer{}, refuseOfferAmbiguous
	}
}

// matchingDeliveryToolOffers ports Python matching_delivery_tool_offers.
func matchingDeliveryToolOffers(offers []deliveryToolOffer, temporal []map[string]any, action, implementation string, targets []string) []deliveryToolOffer {
	digests := []string{}
	for _, binding := range temporal {
		if binding[keyActionContractAddress] == action {
			if digest, ok := binding["contract_digest"].(string); ok {
				digests = append(digests, digest)
			}
		}
	}
	matched := []deliveryToolOffer{}
	for _, offer := range offers {
		if offer.Action == action && offer.Implementation == implementation && subset(targets, offer.Targets) && subset(digests, offer.Digests) {
			matched = append(matched, offer)
		}
	}
	return matched
}

// actionAdmission binds each shared-time guarantee of the action to the
// current clock and admits the request with the invocation's selection.
//
//nolint:ireturn // The admitted request is the portable role interface of contract/runtime.
func (port *deliveryToolPort) actionAdmission(request runtimecontract.ToolActionRequest, binding *invocationToolBinding, id string, baseline provider.SnapshotState) (runtimecontract.ParticipantActionRequest, error) {
	p, invocation := port.owner, port.invocation
	contexts := []admission.Fragment{}
	for _, compiled := range port.temporal {
		if compiled[keyActionContractAddress] != request.ActionContractAddress {
			continue
		}
		address, _ := compiled[keyClockAddress].(string)
		clockState, err := schedulingClock(baseline.Snapshot, address)
		if err != nil {
			return nil, deliveryToolConflict("runtime-participant-tool-clock-unavailable")
		}
		scope := sharedTimeScope{participant: invocation.participant, episode: invocation.episode, instance: id, policy: invocation.scope, generation: invocation.generation, clock: clockState}
		document, err := transportObject(sharedTimeContext(compiled, scope))
		if err != nil {
			return nil, err
		}
		context, err := admission.AdmitFragment(p.validator, admission.ParticipantTemporalContext, document, snapshotLimits())
		if err != nil {
			return nil, err
		}
		contexts = append(contexts, context)
	}
	manifest, _ := invocation.context.ImplementationManifest.Value()
	selection, _ := invocation.context.ImplementationSelection.Value()
	var document any
	if err := json.Unmarshal(selection, &document); err != nil {
		return nil, invalidCommand()
	}
	selected, err := admission.AdmitFragment(p.validator, admission.ParticipantImplementationSelection, document, snapshotLimits())
	if err != nil {
		return nil, err
	}
	input := runtimecontract.ParticipantActionInput{
		ParticipantAddress: request.ParticipantAddress, ActionContractAddress: request.ActionContractAddress, ObservationBoundaryAddress: request.ObservationBoundaryAddress,
		ActionInstanceID: id, ImplementationSelection: selected, ObservationBoundaryEvidenceRefs: binding.evidenceFor(request.ObservationBoundaryAddress),
		TemporalContexts: contexts, StateTransitionKind: "participant_action_admitted", RequiresTerminalOutcome: true, TargetAddresses: slices.Clone(request.TargetAddresses),
		ExecutionScopeRef: new(invocation.scope), ExecutionGeneration: new(invocation.generation),
	}
	if err = encodeTo(manifest, &input.ImplementationManifest); err != nil {
		return nil, err
	}
	return runtimecontract.BindParticipantAction(input)
}

func admissionWire(request runtimecontract.ParticipantActionRequest) (map[string]any, error) {
	raw, err := runtimecontract.MarshalParticipantAction(request)
	if err != nil {
		return nil, err
	}
	var wire map[string]any
	return wire, json.Unmarshal(raw, &wire)
}

func sameAdmission(left, right runtimecontract.ParticipantActionRequest) (bool, error) {
	first, err := admissionWire(left)
	if err != nil {
		return false, err
	}
	second, err := admissionWire(right)
	return err == nil && sameWire(first, second), err
}

// commitAdmissionCrossing claims the crossing operation, then publishes the
// permitted crossing with its succeeded record. A retained claim of another
// record is a conflict.
func (port *deliveryToolPort) commitAdmissionCrossing(ctx context.Context, baseline provider.SnapshotState, cut CrossingCut) error {
	p, participant := port.owner, cut.Intent.ParticipantAddress
	data := provider.OperationData(cut.Record)
	if err := setField(&data.Status.State, stateSucceeded); err != nil {
		return err
	}
	if err := setField(&data.Status.ChangedAddresses, []string{participant}); err != nil {
		return err
	}
	data.DecisionHistoryHeads = cut.ExpectedHistoryHeads
	record, err := provider.NewOperationRecord(data)
	if err != nil {
		return err
	}
	audit := invocationAudit(p, record, "record_participant_crossing", cut.Identity.ActorRef())
	audit.Details = maps.Clone(cut.Audit.Details)
	audit.Timestamp, _ = data.Status.UpdatedAt.Value()
	audit.Allowed, audit.Reason = true, controlDrainAuthorized
	claim, err := participantWriteClaim(record)
	if err != nil {
		return err
	}
	stopped, err := p.directory.effectAdmissionStopped(ctx, p)
	if err != nil {
		return err
	}
	options := provider.ClaimOptions{}
	if stopped || !p.directory.permits(p) {
		options.NewClaimBlocked = provider.BlockCurrentState
	}
	claimed, err := storeCall(ctx, p, func(ctx context.Context) (provider.OperationRecord, error) {
		return p.store.ClaimRecord(ctx, claim, options)
	})
	if err != nil {
		return err
	}
	if !provider.RecordsEqual(claimed, claim) {
		return deliveryToolConflict("runtime-participant-tool-crossing-retry")
	}
	p.mutation.Lock()
	defer p.mutation.Unlock()
	return p.publishParticipantWrite(ctx, provider.Transition{ParticipantAddress: participant, ExpectedRevision: baseline.Revision, Snapshot: cut.NextSnapshot,
		ExpectedHistoryHeads: cut.ExpectedHistoryHeads, ExpectedHead: cut.ExpectedHistoryHeads[crossingHistory+":"+participant], Record: record, Audit: audit})
}

// governedToolRequest applies the governed action, boundary and targets to a request.
func governedToolRequest(request runtimecontract.ToolActionRequest, governed runtimecontract.ParticipantActionRequest) runtimecontract.ToolActionRequest {
	input := governed.Input()
	request.ActionContractAddress, request.ObservationBoundaryAddress, request.TargetAddresses = input.ActionContractAddress, input.ObservationBoundaryAddress, slices.Clone(input.TargetAddresses)
	return request
}

// prepareCrossing ports Python prepare_tool_crossing. It resolves the live
// cut, proposes the staged ingress crossing and admits its sinks and
// controls. A refused policy, sink or control returns a nil cut. The
// governed admission must keep the runtime-owned coordinates.
//
//nolint:ireturn // The admitted action request type is sealed.
func (port *deliveryToolPort) prepareCrossing(ctx context.Context, request runtimecontract.ToolActionRequest, admitted runtimecontract.ParticipantActionRequest,
	evidence admission.Fragment, stage string) (*CrossingCut, runtimecontract.ParticipantActionRequest, provider.SnapshotState, error) {
	if evidence == nil || admission.CheckFragment(evidence, admission.ParticipantCrossingEvidence) != nil {
		return nil, nil, provider.SnapshotState{}, deliveryToolConflict("runtime-participant-tool-crossing-evidence")
	}
	carrier, err := resolvedDeliveryEvidence(evidence)
	if err != nil {
		return nil, nil, provider.SnapshotState{}, err
	}
	live, anchors, baseline, err := port.liveCut(ctx, admitted)
	if err != nil {
		return nil, nil, provider.SnapshotState{}, err
	}
	intent, err := port.crossingIntent(admitted, carrier, anchors, live.EffectiveOrder, stage, baseline.Snapshot)
	if err != nil {
		return nil, nil, provider.SnapshotState{}, err
	}
	cut, allowed, err := port.stagedCrossing(ctx, admitted, intent, stage, baseline)
	if err != nil || !allowed {
		return nil, nil, baseline, err
	}
	return port.governCrossing(ctx, request, admitted, intent, cut, baseline)
}

// governCrossing applies a policy transformation, admits the sinks and
// controls and checks that the governed admission keeps its coordinates at
// an unchanged revision.
//
//nolint:ireturn // The admitted action request type is sealed.
func (port *deliveryToolPort) governCrossing(ctx context.Context, request runtimecontract.ToolActionRequest, admitted runtimecontract.ParticipantActionRequest,
	intent CrossingIntent, cut CrossingCut, baseline provider.SnapshotState) (*CrossingCut, runtimecontract.ParticipantActionRequest, provider.SnapshotState, error) {
	p := port.owner
	governed := admitted
	var err error
	if !sameWire(intent.Subject.Document(), cut.GovernedSubject.Document()) {
		if governed, err = port.transformAdmission(ctx, cut, admitted); err != nil {
			return nil, nil, baseline, err
		}
	}
	cut, allowed, err := p.finishActionCrossingAdmission(ctx, baseline, cut)
	if err != nil || !allowed {
		return nil, nil, baseline, err
	}
	if _, refusal := port.toolBinding(governedToolRequest(request, governed)); refusal != "" || !sameCoordinates(admitted, governed) {
		return nil, nil, baseline, deliveryToolConflict("runtime-participant-tool-governed-binding")
	}
	current, err := p.loadSnapshot(ctx)
	if err != nil {
		return nil, nil, baseline, err
	}
	if port.Closed() || current.Revision != baseline.Revision {
		return nil, nil, baseline, deliveryToolConflict("runtime-participant-tool-policy-cut")
	}
	return &cut, governed, baseline, nil
}

// liveCut ports Python _live_tool_cut. The invocation must be live at an
// unchanged revision, the cut must name this action and its authority must
// cover the behavior anchors and the targets.
func (port *deliveryToolPort) liveCut(ctx context.Context, admitted runtimecontract.ParticipantActionRequest) (LiveCut, []string, provider.SnapshotState, error) {
	p, invocation := port.owner, port.invocation
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return LiveCut{}, nil, baseline, err
	}
	if err = port.requireLive(ctx, baseline.Snapshot); err != nil {
		return LiveCut{}, nil, baseline, err
	}
	resolver, _ := p.delivery.resolver.(InvocationCutResolver)
	cut, err := boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) (LiveCut, error) {
		var detached binding.ParticipantDeliveryInvocationContextV1
		if encodeErr := encodeTo(invocation.context, &detached); encodeErr != nil {
			return LiveCut{}, encodeErr
		}
		snapshot, snapshotErr := isolatedSnapshot(baseline.Snapshot)
		if snapshotErr != nil {
			return LiveCut{}, snapshotErr
		}
		return resolver.ResolveInvocationCut(ctx, detached, admitted, snapshot)
	})
	if err != nil || !componentPresent(resolver) {
		return LiveCut{}, nil, baseline, deliveryToolConflict("runtime-participant-tool-authority-unavailable")
	}
	current, err := p.loadSnapshot(ctx)
	if err != nil || port.Closed() || current.Revision != baseline.Revision {
		return LiveCut{}, nil, baseline, deliveryToolConflict("runtime-participant-tool-authority-cut")
	}
	input := admitted.Input()
	if port.spec.Control != nil {
		if err = p.requireDeliveryControl(ctx, port.identity, baseline.Snapshot, invocation.application, port.spec, cut.EffectiveOrder,
			&suppliedControlCut{cut: cut, requestRef: input.ActionInstanceID}); err != nil {
			return LiveCut{}, nil, baseline, err
		}
	}
	anchors := deliveryAuthority(p.delivery.model.Document(), invocation.participant)
	if cut.RequestRef != input.ActionInstanceID || cut.EffectiveOrder < 0 || cut.EffectiveOrder > 1<<53-4 || len(anchors) == 0 ||
		!subset(anchors, cut.ActiveAuthorityBasisRefs) || !subset(input.TargetAddresses, cut.AuthorizedScopeRefs) {
		return LiveCut{}, nil, baseline, deliveryToolConflict("runtime-participant-tool-authority-unavailable")
	}
	return cut, anchors, baseline, nil
}

// requireLive ports Python require_live_invocation.
func (port *deliveryToolPort) requireLive(ctx context.Context, snapshot binding.RuntimeSnapshotV1) error {
	episodes, _ := snapshot.ParticipantEpisodeResults.Value()
	live := episodes[port.invocation.participant]
	episode, _ := live.EpisodeId.Value()
	status, _ := live.Status.Value()
	if episode != port.invocation.episode || status != stateRunning || port.owner.generation != port.invocation.generation || port.ledger.refusal(ctx) != "" {
		return deliveryToolConflict("runtime-participant-tool-invocation-not-live")
	}
	return nil
}

// deliveryAuthority returns the compiled authority anchors of one participant behavior.
func deliveryAuthority(model map[string]any, participant string) []string {
	behaviors, _ := model["participant_behaviors"].(map[string]any)
	var behavior struct {
		Addresses []string `json:"authority_anchor_addresses"`
		Refs      []string `json:"authority_anchor_refs"`
	}
	if encodeTo(behaviors[participant], &behavior) != nil {
		return nil
	}
	return preferredReferences(behavior.Addresses, behavior.Refs)
}

// crossingIntent ports Python action_crossing_intent with the staged subject
// reference: admission and dispatch authorize immutable carrier values.
func (port *deliveryToolPort) crossingIntent(admitted runtimecontract.ParticipantActionRequest, evidence CrossingEvidence, anchors []string,
	order int64, stage string, snapshot binding.RuntimeSnapshotV1) (CrossingIntent, error) {
	p, input := port.owner, admitted.Input()
	controller, err := deliveryController(port.identity, input.ParticipantAddress)
	if err != nil {
		return CrossingIntent{}, err
	}
	subject, err := port.actionSubject(admitted, "")
	if err != nil {
		return CrossingIntent{}, err
	}
	document := asObject(subject.Document())
	document[keySubjectRef] = textOf(document[keySubjectRef]) + ":" + stage + ":" + textOf(document[keySubjectDigest])
	if subject, err = admission.AdmitFragment(p.validator, admission.CrossingSubject, document, snapshotLimits()); err != nil {
		return CrossingIntent{}, err
	}
	intent, err := projectionIntent(snapshot, input.ParticipantAddress, port.invocation.episode, input.ActionContractAddress, subject, evidence)
	if err != nil {
		return CrossingIntent{}, err
	}
	intent.Direction, intent.InteractionKind, intent.RequestedOperation = ingressDirection, interactionActionProposal, admissionOperation
	intent.ControllerRef, intent.AuthorityBasisRefs, intent.EffectiveOrder = controller, slices.Clone(anchors), order
	return intent, nil
}

// actionSubject ports Python action_subject. An empty ref uses the stable action ref.
//
//nolint:ireturn // Crossing subjects are sealed admission fragments.
func (port *deliveryToolPort) actionSubject(request runtimecontract.ParticipantActionRequest, ref string) (admission.Fragment, error) {
	input := request.Input()
	wire, err := admissionWire(request)
	if err != nil {
		return nil, err
	}
	digest, err := commitmentOf(wire)
	if err != nil {
		return nil, err
	}
	if ref == "" {
		ref = "participant-action-admission:" + input.ParticipantAddress + ":" + port.invocation.episode + ":" + input.ActionInstanceID
	}
	return admission.AdmitFragment(port.owner.validator, admission.CrossingSubject, map[string]any{
		keySubjectKind: "participant-action-admission", keyContractID: "participant-action-admission-v1", keySubjectRef: ref,
		keySubjectDigest: digest, keyParticipantAddress: input.ParticipantAddress, keyEpisodeID: port.invocation.episode,
	}, snapshotLimits())
}

// deliveryController returns the one controller binding of the identity for
// the participant, or the unbound controller.
func deliveryController(identity Identity, participant string) (string, error) {
	controller := ""
	for _, scope := range identityScopes(identity) {
		ref, matches := strings.CutPrefix(scope, "participant-control:"+participant+":")
		if !matches {
			continue
		}
		if controller != "" || !validReference(ref) {
			return "", fault.New(fault.Authorization, "runtime-participant-controller-forbidden", nil)
		}
		controller = ref
	}
	if controller == "" {
		return unboundController, nil
	}
	return controller, nil
}

// stagedCrossing claims and evaluates the crossing of one stage. Its retry
// key names the action and the stage.
func (port *deliveryToolPort) stagedCrossing(ctx context.Context, admitted runtimecontract.ParticipantActionRequest, intent CrossingIntent,
	stage string, baseline provider.SnapshotState) (CrossingCut, bool, error) {
	p := port.owner
	wire, err := admissionWire(admitted)
	if err != nil {
		return CrossingCut{}, false, err
	}
	commitment, err := p.requestCommitment(participantCrossingKind, map[string]any{"delivery_tool_action": wire, "stage": stage}, nil)
	if err != nil {
		return CrossingCut{}, false, err
	}
	claim, err := p.bindClaim(port.identity, participantCrossingKind, admitted.Input().ActionInstanceID+":"+stage, commitment)
	if err != nil {
		return CrossingCut{}, false, err
	}
	claim.domain = participantDomain
	candidate, err := p.projectionCandidate(claim, baseline, intent.ParticipantAddress)
	if err != nil {
		return CrossingCut{}, false, err
	}
	return p.prepareActionCrossing(ctx, port.identity, baseline, candidate, intent)
}

// transformAdmission asks the policy owner for the governed carrier. Its
// digest, kind, contract, participant and episode must describe the result.
//
//nolint:ireturn // The admitted request is the portable role interface of contract/runtime.
func (port *deliveryToolPort) transformAdmission(ctx context.Context, cut CrossingCut, admitted runtimecontract.ParticipantActionRequest) (runtimecontract.ParticipantActionRequest, error) {
	p := port.owner
	transformer, ok := p.crossing.(CrossingActionTransformer)
	if !ok || !componentPresent(transformer) {
		return nil, crossingTransformUnavailable()
	}
	governed, err := boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) (runtimecontract.ParticipantActionRequest, error) {
		return transformer.TransformAction(ctx, copyCrossingIntent(cut.Intent), cut.GovernedSubject, admitted)
	})
	if err != nil {
		return nil, crossingTransformUnavailable()
	}
	if _, err = runtimecontract.ParticipantActionInputFor(governed); err != nil {
		return nil, crossingTransformUnavailable()
	}
	expected := asObject(cut.GovernedSubject.Document())
	actual, err := port.actionSubject(governed, textOf(expected[keySubjectRef]))
	if err != nil || !sameWire(actual.Document(), expected) {
		return nil, crossingTransformUnavailable()
	}
	return governed, nil
}

// sameCoordinates ports Python _require_same_governed_binding.
func sameCoordinates(admitted, governed runtimecontract.ParticipantActionRequest) bool {
	first, second := admitted.Input(), governed.Input()
	project := func(input runtimecontract.ParticipantActionInput) map[string]any {
		return map[string]any{"id": input.ActionInstanceID, participantDomain: input.ParticipantAddress, keyScope: input.ExecutionScopeRef, executionPhase: input.ExecutionGeneration,
			"manifest": input.ImplementationManifest, "selection": input.ImplementationSelection.Document(), "contexts": fragmentDocuments(input.TemporalContexts),
			"proofs": fragmentDocuments(input.TemporalEvidence)}
	}
	return sameWire(project(first), project(second))
}

func fragmentDocuments(fragments []admission.Fragment) []any {
	documents := make([]any, len(fragments))
	for i, fragment := range fragments {
		documents[i] = fragment.Document()
	}
	return documents
}

// invalidDispatchTime ports Python _invalid_dispatch_time. The clock must
// stay in the submitted segment. A deadline must not be past its bound; any
// other guarantee must be met before dispatch.
func (port *deliveryToolPort) invalidDispatchTime(governed runtimecontract.ParticipantActionRequest, baseline provider.SnapshotState) (bool, error) {
	input := governed.Input()
	for _, context := range sharedTimeContexts(input) {
		shared := asObject(asObject(context.Document())["shared_time"])
		address, _ := asObject(shared[keyBinding])[keyClockAddress].(string)
		clockState, err := schedulingClock(baseline.Snapshot, address)
		if err != nil {
			return true, err
		}
		coordinate := asObject(clockState["coordinate"])
		// Coordinate members default to zero, as in the published coordinate model.
		invalid := coordinateMember(coordinate, "segment") != coordinateMember(asObject(shared["submitted_at"]), "segment")
		if sharedTimeKind(shared) == "deadline" {
			invalid = invalid || coordinateAfter(coordinate, asObject(shared["bound_end"]))
		} else {
			assessment, assessErr := admission.AssessParticipantTemporalGuarantee(port.owner.validator, context, input.TemporalEvidence, input.ObservationBoundaryAddress, baseline.Snapshot, false)
			if assessErr != nil {
				return true, assessErr
			}
			invalid = invalid || assessment[keyStatus] != temporalMet
		}
		if invalid {
			return true, nil
		}
	}
	return false, nil
}

// coordinateAfter compares superdense coordinates by segment, tick and microstep.
func coordinateAfter(left, right map[string]any) bool {
	for _, key := range []string{"segment", "tick", "microstep"} {
		a, b := coordinateMember(left, key), coordinateMember(right, key)
		if a != b {
			return a > b
		}
	}
	return false
}

func coordinateMember(coordinate map[string]any, key string) int64 {
	number, _ := coordinate[key].(json.Number)
	value, _ := number.Int64()
	return value
}
