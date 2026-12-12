package control

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

const injectDeliveryContract = "participant-inject-delivery-v1"

type injectDeliverySpec struct {
	Specification  string             `json:"behavior_specification_address"`
	Participant    string             `json:"participant_address"`
	Inject         string             `json:"inject_address"`
	Event          string             `json:"event_address"`
	Script         string             `json:"script_address"`
	Story          string             `json:"story_address"`
	ResultItem     string             `json:"result_item_address"`
	Observation    string             `json:"observation_boundary_address"`
	Audience       string             `json:"audience_scope_ref"`
	Projection     string             `json:"disclosure_basis_ref"`
	Policy         string             `json:"policy_ref"`
	PolicyRevision string             `json:"policy_revision"`
	Kind           string             `json:"delivery_kind"`
	Temporal       []string           `json:"temporal_constraint_addresses"`
	Requirements   []string           `json:"evidence_requirement_addresses"`
	Spec           json.RawMessage    `json:"spec"`
	Control        *injectControlSpec `json:"control"`
	fragment       admission.Fragment
}

func (p *runtimeOwner) DeliverParticipantInject(ctx context.Context, identity Identity, application binding.ParticipantInjectApplicationV1) (binding.ParticipantInjectDeliveryReceiptV1, error) {
	return valueFree(p.deliverParticipantInject(ctx, identity, application))
}

func (p *runtimeOwner) deliverParticipantInject(ctx context.Context, identity Identity, application binding.ParticipantInjectApplicationV1) (binding.ParticipantInjectDeliveryReceiptV1, error) {
	var receipt binding.ParticipantInjectDeliveryReceiptV1
	if err := p.authorize(ctx, identity, participantCrossingKind); err != nil {
		return receipt, err
	}
	spec, err := p.authorizedDeliverySpec(identity, application)
	if err != nil {
		return receipt, err
	}
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return receipt, err
	}
	key, _ := application.RequestKey.Value()
	commitment, err := p.requestCommitment(participantCrossingKind, application, nil)
	if err != nil {
		return receipt, err
	}
	claim, err := p.bindClaim(identity, participantCrossingKind, key, commitment)
	if err != nil {
		return receipt, err
	}
	claim.domain = participantDomain
	candidate, err := p.projectionCandidate(claim, baseline, spec.Participant)
	if err != nil {
		return receipt, err
	}
	if retained, err := p.crossingReplay(ctx, baseline.Snapshot, spec.Participant, candidate, ""); err != nil || retained != nil {
		if err != nil {
			return receipt, err
		}
		body, operation, err := projectionResult(retained, injectDeliveryContract)
		return p.injectDeliveryReceipt(body, operation, err)
	}
	return p.deliverFreshInject(ctx, identity, baseline, application, spec, candidate)
}

func (p *runtimeOwner) authorizedDeliverySpec(identity Identity, application binding.ParticipantInjectApplicationV1) (injectDeliverySpec, error) {
	scopes := identityScopes(identity)
	if !slices.Contains(scopes, operatorScope) && !slices.Contains(scopes, backendScope) {
		return injectDeliverySpec{}, fault.New(fault.Authorization, "runtime-participant-audience-forbidden", nil)
	}
	if p.delivery == nil || admission.CheckTransport(application, snapshotLimits()) != nil {
		return injectDeliverySpec{}, invalidCommand()
	}
	raw, err := json.Marshal(application)
	if err != nil || p.validator.CheckPortable("participant-inject-application-v1", raw, snapshotLimits()) != nil {
		return injectDeliverySpec{}, invalidCommand()
	}
	compiled := p.delivery.model.Document()
	deliveries, _ := compiled["participant_inject_deliveries"].(map[string]any)
	address, _ := application.DeliveryAddress.Value()
	participant, _ := application.ParticipantAddress.Value()
	var spec injectDeliverySpec
	if encodeErr := encodeTo(deliveries[address], &spec); encodeErr != nil || spec.Participant != participant {
		return injectDeliverySpec{}, provider.ErrConflict
	}
	if !participantAudienceAllows(identity, participant, spec.Audience) {
		return injectDeliverySpec{}, fault.New(fault.Authorization, "runtime-participant-audience-forbidden", nil)
	}
	canonical, err := canonjson.JCS(spec.Spec)
	pinned, _ := application.DeliveryDigest.Value()
	if err != nil || digest.SHA256(canonical) != pinned {
		return injectDeliverySpec{}, provider.ErrConflict
	}
	specifications, _ := compiled["behavior_specifications"].(map[string]any)
	specification, _ := specifications[spec.Specification].(map[string]any)
	addresses, _ := specification["participant_inject_delivery_addresses"].([]any)
	if !slices.Contains(addresses, any(address)) {
		return injectDeliverySpec{}, provider.ErrConflict
	}
	spec.fragment, err = admission.AdmitFragment(p.validator, admission.ParticipantInjectDelivery, deliveries[address], snapshotLimits())
	return spec, err
}

func (p *runtimeOwner) deliverFreshInject(ctx context.Context, identity Identity, baseline provider.SnapshotState,
	application binding.ParticipantInjectApplicationV1, spec injectDeliverySpec, candidate provider.OperationRecord) (binding.ParticipantInjectDeliveryReceiptV1, error) {
	if err := p.checkDeliveryCut(baseline, application, spec); err != nil {
		return binding.ParticipantInjectDeliveryReceiptV1{}, err
	}
	correlation, err := p.deliveryCorrelation(ctx, identity, application, spec)
	if err != nil {
		return binding.ParticipantInjectDeliveryReceiptV1{}, err
	}
	if err = p.requireUnclaimedDelivery(ctx, application, *correlation); err != nil {
		return binding.ParticipantInjectDeliveryReceiptV1{}, err
	}
	resolved, err := boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) (InjectResolution, error) {
		var detached binding.ParticipantInjectApplicationV1
		if encodeErr := encodeTo(application, &detached); encodeErr != nil {
			return InjectResolution{}, encodeErr
		}
		var witness binding.InjectOccurrenceCorrelationV1
		if encodeErr := encodeTo(correlation, &witness); encodeErr != nil {
			return InjectResolution{}, encodeErr
		}
		snapshot, snapshotErr := isolatedSnapshot(baseline.Snapshot)
		if snapshotErr != nil {
			return InjectResolution{}, snapshotErr
		}
		return p.delivery.resolver.ResolveDelivery(ctx, spec.fragment, detached, witness, snapshot)
	})
	if err != nil {
		return binding.ParticipantInjectDeliveryReceiptV1{}, fault.New(fault.Conflict, "runtime-inject-delivery-unavailable", nil)
	}
	intent, raw, err := p.admitDeliveryProjection(baseline, application, spec, *correlation, resolved)
	if err != nil {
		return binding.ParticipantInjectDeliveryReceiptV1{}, err
	}
	if spec.Control != nil {
		if controlErr := p.requireDeliveryControl(ctx, identity, baseline.Snapshot, application, spec, intent.EffectiveOrder, nil); controlErr != nil {
			return binding.ParticipantInjectDeliveryReceiptV1{}, controlErr
		}
	}
	retained, receipt, err := p.deliverCrossingProjection(ctx, identity, baseline, intent, candidate, participantProjection{Contract: injectDeliveryContract, Payload: raw}, &spec)
	return p.injectDeliveryReceipt(retained, receipt, err)
}

func (p *runtimeOwner) checkDeliveryCut(baseline provider.SnapshotState, application binding.ParticipantInjectApplicationV1, spec injectDeliverySpec) error {
	revision, _ := application.ExpectedSnapshotRevision.Value()
	expected, err := revision.Int64()
	if err != nil || expected != baseline.Revision {
		return provider.ErrStaleBaseSnapshot
	}
	episodes, _ := baseline.Snapshot.ParticipantEpisodeResults.Value()
	state := episodes[spec.Participant]
	episode, _ := application.EpisodeId.Value()
	current, _ := state.EpisodeId.Value()
	status, _ := state.Status.Value()
	if current != episode || status != stateRunning {
		return provider.ErrConflict
	}
	_, hasControl := application.Control.Value()
	if spec.Kind == disclosureKind && hasControl || spec.Kind != disclosureKind && (!hasControl || spec.Control == nil || p.mixed == nil) {
		return fault.New(fault.Conflict, "runtime-inject-delivery-control-unavailable", nil)
	}
	return p.requireDeliveryTime(baseline.Snapshot, spec.Temporal)
}

func (p *runtimeOwner) deliveryCorrelation(ctx context.Context, identity Identity, application binding.ParticipantInjectApplicationV1,
	spec injectDeliverySpec) (*binding.InjectOccurrenceCorrelationV1, error) {
	worldID, _ := application.WorldOperationId.Value()
	world, err := p.injectRecord(ctx, identity, worldID)
	if err != nil || world.Inject == nil {
		return nil, provider.ErrConflict
	}
	view := p.delivery.model.View()
	scenarioDigest, err := sdl.CanonicalDigest(view.Original)
	scenario, _ := world.Inject.Scenario.Value()
	artifact, _ := scenario.ArtifactId.Value()
	checksum, _ := scenario.Digest.Value()
	contract, _ := scenario.ContractId.Value()
	request, _ := world.Inject.Request.Value()
	inject, _ := request.Inject.Value()
	placement, _ := request.Placement.Value()
	anchor, errAnchor := decodeInjectSchedule(placement)
	if err != nil || contract != "instantiated-scenario-v1" || artifact != view.Name || checksum != scenarioDigest ||
		inject != spec.Inject || errAnchor != nil || anchor != (injectSchedule{injectScheduleKind, spec.Event, spec.Script, spec.Story}) {
		return nil, provider.ErrConflict
	}
	for _, demand := range view.ObservationDemands {
		policy, _ := demand.Demand.Document().(map[string]any)
		if policy["required"] == true && (world.InjectEvidence == nil || world.InjectEvidence.CaptureState != stateSucceeded) {
			return nil, provider.ErrConflict
		}
	}
	correlation, err := p.InjectCorrelation(ctx, identity, worldID)
	if err != nil || correlation == nil {
		return nil, provider.ErrConflict
	}
	return correlation, nil
}

func (p *runtimeOwner) admitDeliveryProjection(baseline provider.SnapshotState, application binding.ParticipantInjectApplicationV1,
	spec injectDeliverySpec, correlation binding.InjectOccurrenceCorrelationV1, resolved InjectResolution) (CrossingIntent, []byte, error) {
	if admission.CheckTransport(resolved.Content, snapshotLimits()) != nil || admission.CheckFragment(resolved.Evidence, admission.ParticipantCrossingEvidence) != nil {
		return CrossingIntent{}, nil, invalidCommand()
	}
	raw, err := json.Marshal(resolved.Content)
	if err != nil || p.validator.CheckPortable(injectDeliveryContract, raw, snapshotLimits()) != nil {
		return CrossingIntent{}, nil, invalidCommand()
	}
	doc, err := transportObject(resolved.Content)
	if err != nil {
		return CrossingIntent{}, nil, err
	}
	contentApplication, _ := resolved.Content.Application.Value()
	contentCorrelation, _ := resolved.Content.Correlation.Value()
	item, _ := resolved.Content.DisclosedItem.Value()
	itemID, _ := item.ArtifactId.Value()
	requestKey, _ := application.RequestKey.Value()
	if !sameCarrier(application, contentApplication) || !sameCarrier(correlation, contentCorrelation) ||
		doc["visibility_projection_ref"] != spec.Projection || doc["observation_boundary_ref"] != spec.Observation || itemID != spec.ResultItem ||
		resolved.Cut.RequestRef != requestKey || resolved.Cut.EffectiveOrder < 0 || resolved.Cut.EffectiveOrder > 1<<53-4 {
		return CrossingIntent{}, nil, provider.ErrConflict
	}
	evidence, err := resolvedDeliveryEvidence(resolved.Evidence)
	if err != nil || evidence.AudienceScopeRef != spec.Audience || !containsReferences(evidence.RequiredEvidenceRefs, spec.Requirements) {
		return CrossingIntent{}, nil, provider.ErrConflict
	}
	episode, _ := application.EpisodeId.Value()
	viewID, _ := resolved.Content.ViewId.Value()
	subject, err := crossingSubject(p, injectDeliveryContract, viewID, spec.Participant, episode, doc)
	if err != nil {
		return CrossingIntent{}, nil, err
	}
	intent, err := projectionIntent(baseline.Snapshot, spec.Participant, episode, spec.Projection, subject, evidence)
	intent.EffectiveOrder = resolved.Cut.EffectiveOrder
	return intent, raw, err
}

func resolvedDeliveryEvidence(fragment admission.Fragment) (CrossingEvidence, error) {
	var wire struct {
		Audience    string   `json:"audience_scope_ref"`
		Scope       string   `json:"authorization_scope"`
		Required    []string `json:"required_evidence_refs"`
		Provenance  []string `json:"provenance_refs"`
		Evidence    []string `json:"evidence_refs"`
		Markings    []string `json:"object_marking_refs"`
		Limitations []string `json:"loss_and_limitations"`
	}
	if err := encodeTo(fragment.Document(), &wire); err != nil {
		return CrossingEvidence{}, err
	}
	return CrossingEvidence{AudienceScopeRef: wire.Audience, AuthorizationScope: wire.Scope, RequiredEvidenceRefs: wire.Required,
		ProvenanceRefs: wire.Provenance, EvidenceRefs: wire.Evidence, ObjectMarkingRefs: wire.Markings, LossAndLimitations: wire.Limitations}, nil
}

func (p *runtimeOwner) requireDeliveryTime(snapshot binding.RuntimeSnapshotV1, required []string) error {
	if p.delivery.declaration == nil {
		return timeUnavailable()
	}
	state, err := p.timeState(snapshot)
	if err != nil {
		return err
	}
	model := p.delivery.model.View().TimeModel
	clocks, valid := timeStateMatchesDeclaration(state, *p.delivery.declaration, model.Clocks, model.ProgressionPolicies)
	if !valid {
		return timeEvidenceMismatch()
	}
	for _, needed := range required {
		index := slices.IndexFunc(model.Constraints, func(candidate processor.TemporalConstraint) bool { return candidate.Address == needed })
		if index < 0 || !deliveryWindowContains(model.Constraints[index], clocks) {
			return fault.New(fault.Conflict, "runtime-inject-delivery-outside-window", nil)
		}
	}
	return nil
}

type declaredClockState struct {
	TimeDomain string  `json:"time_domain_address"`
	Authority  string  `json:"authority_kind"`
	Owner      string  `json:"authority_ref"`
	Policy     *string `json:"progression_policy_address"`
	Coordinate struct {
		Segment   int64 `json:"segment"`
		Tick      int64 `json:"tick"`
		Microstep int64 `json:"microstep"`
	} `json:"coordinate"`
}

func timeStateMatchesDeclaration(state binding.TimeRuntimeStateV1, declaration binding.TimeModelV1, declared []processor.Clock,
	policies []processor.TimePolicy) (map[string]declaredClockState, bool) {
	version, _ := state.DeclarationDigest.Value()
	raw, err := json.Marshal(declaration)
	if err != nil {
		return nil, false
	}
	canonical, err := canonjson.Sorted(raw, true)
	if err != nil || digest.SHA256(canonical) != version {
		return nil, false
	}
	clocks, _ := state.Clocks.Value()
	if len(clocks) != len(declared) {
		return nil, false
	}
	policyAddresses := make(map[string]string, len(policies))
	for _, policy := range policies {
		policyAddresses[policy.ClockAddress] = policy.Address
	}
	result := make(map[string]declaredClockState, len(clocks))
	for _, clock := range declared {
		var cut declaredClockState
		if json.Unmarshal(clocks[clock.Address], &cut) != nil || cut.TimeDomain != clock.TimeDomainAddress ||
			cut.Authority != clock.AuthorityKind || cut.Owner != clock.AuthorityRef {
			return nil, false
		}
		policy := policyAddresses[clock.Address]
		if cut.Policy == nil && policy != "" || cut.Policy != nil && *cut.Policy != policy {
			return nil, false
		}
		result[clock.Address] = cut
	}
	return result, true
}

func deliveryWindowContains(window processor.TemporalConstraint, clocks map[string]declaredClockState) bool {
	clock, found := clocks[window.ClockAddress]
	if !found || clock.Coordinate.Segment != 0 || window.Kind != "window" || window.StartTick == nil || window.EndTick == nil {
		return false
	}
	start, startValid := compareWindowBound(clock.Coordinate.Tick, clock.Coordinate.Microstep, *window.StartTick, window.StartMicrostep)
	end, endValid := compareWindowBound(clock.Coordinate.Tick, clock.Coordinate.Microstep, *window.EndTick, window.EndMicrostep)
	return startValid && endValid && start >= 0 && end <= 0
}

func compareWindowBound(tick, microstep int64, boundTick json.Number, boundMicrostep *json.Number) (int, bool) {
	bound, err := boundTick.Int64()
	if err != nil {
		return 0, false
	}
	if tick != bound {
		return cmp.Compare(tick, bound), true
	}
	var step int64
	if boundMicrostep != nil {
		step, err = boundMicrostep.Int64()
	}
	return cmp.Compare(microstep, step), err == nil
}

func containsReferences(available, required []string) bool {
	for _, ref := range required {
		if !slices.Contains(available, ref) {
			return false
		}
	}
	return true
}

func sameCarrier(left, right any) bool {
	a, err := commitmentOf(left)
	b, other := commitmentOf(right)
	return err == nil && other == nil && a == b
}

func (p *runtimeOwner) injectDeliveryReceipt(raw []byte, receipt binding.OperationReceiptV1, refusal error) (binding.ParticipantInjectDeliveryReceiptV1, error) {
	var output binding.ParticipantInjectDeliveryReceiptV1
	if refusal != nil {
		return output, refusal
	}
	operation, _ := receipt.OperationId.Value()
	wire, err := json.Marshal(map[string]any{keySchemaVersion: "participant-inject-delivery-receipt/v1", keyOperationID: operation, "delivery": json.RawMessage(raw)})
	if err != nil || p.validator.CheckPortable("participant-inject-delivery-receipt-v1", wire, snapshotLimits()) != nil {
		return output, fault.New(fault.EvidenceIntegrity, "runtime-inject-delivery-receipt-invalid", nil)
	}
	err = json.Unmarshal(wire, &output)
	return output, err
}

func (p *runtimeOwner) InjectDelivery(ctx context.Context, identity Identity, id string) (*binding.ParticipantInjectDeliveryV1, error) {
	return valueFree(p.injectDelivery(ctx, identity, id))
}

func (p *runtimeOwner) injectDelivery(ctx context.Context, identity Identity, id string) (*binding.ParticipantInjectDeliveryV1, error) {
	data, err := p.injectRecord(ctx, identity, id)
	if err != nil || data.ParticipantResult == nil {
		return nil, err
	}
	var stored participantProjection
	if decodeErr := json.Unmarshal(data.ParticipantResult, &stored); decodeErr != nil || stored.Contract != injectDeliveryContract {
		return nil, nil //nolint:nilerr,nilnil // Only an admitted delivery carrier is visible to this caller.
	}
	var result binding.ParticipantInjectDeliveryV1
	if decodeErr := json.Unmarshal(stored.Payload, &result); decodeErr != nil {
		return nil, fault.New(fault.EvidenceIntegrity, "runtime-inject-delivery-invalid", nil)
	}
	var application binding.ParticipantInjectApplicationV1
	source, _ := result.Application.Value()
	if encodeErr := encodeTo(source, &application); encodeErr != nil {
		return nil, encodeErr
	}
	spec, err := p.authorizedDeliverySpec(identity, application)
	if err != nil {
		return nil, err
	}
	if spec.Control != nil {
		state, err := p.loadSnapshot(ctx)
		if err != nil {
			return nil, err
		}
		if _, _, err := deliveryControlOccurrence(state.Snapshot, application); err != nil {
			return nil, err
		}
	}
	return &result, nil
}
