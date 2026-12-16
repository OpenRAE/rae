package control

import (
	"context"
	"encoding/json"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/internal/runtime/crossingtrace"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const (
	crossingContract          = "participant-crossing-occurrence-v1"
	crossingHistory           = "participant_crossing_history"
	maxCrossingHistory        = 16384
	declassification          = "declassification"
	admissionOperation        = "admission"
	crossingPolicyUnavailable = "runtime-crossing-policy-unavailable"
)

type participantProjection struct {
	Contract      string          `json:"contract_id"`
	Payload       json.RawMessage `json:"payload"`
	revisionPaths participantRevisionPaths
}

type crossingPolicyCut struct {
	resolution           CrossingResolution
	disposition, posture string
	gates                map[string]string
	downgraded           []string
}

func admitCrossingConfiguration(validator *admission.Validator, manifest binding.BackendManifestV2, options Options) (bool, error) {
	crossingConfigured := componentPresent(options.CrossingPolicy)
	flowConfigured := componentPresent(options.FlowSink)
	requireFlow := crossingConfigured || flowConfigured
	if options.EnforceFinalSinkFlowControl != nil {
		requireFlow = *options.EnforceFinalSinkFlowControl
	}
	if crossingConfigured {
		if requireFlow && !flowConfigured {
			return false, fault.New(fault.InvalidInput, "runtime-flow-sink-resolver-required", nil)
		}
		return requireFlow, nil
	}
	capabilities, _ := manifest.Capabilities.Value()
	if !declared(capabilities.ParticipantRuntime) {
		return requireFlow, nil
	}
	features := []string{
		"participant_declassification", "participant_directed_inject_delivery", "participant_egress_projection",
		"participant_ingress_admission", "participant_intervention", "participant_transformation",
	}
	gaps, err := admission.ParticipantFeatureSupportGaps(validator, manifest, features, supportDisclosedWeak)
	if err != nil {
		return false, err
	}
	if len(gaps) < len(features) {
		return false, fault.New(fault.InvalidInput, "runtime-crossing-resolver-required", nil)
	}
	return requireFlow, nil
}

func (p *runtimeOwner) resolveCrossing(ctx context.Context, baseline provider.SnapshotState, intent CrossingIntent) (crossingPolicyCut, error) {
	resolution, err := p.resolveCrossingPolicy(ctx, baseline.Snapshot, intent)
	if err != nil {
		return crossingPolicyCut{}, err
	}
	if crossingtrace.Enabled(ctx) {
		current, observationErr := p.loadSnapshot(ctx)
		if observationErr != nil {
			crossingtrace.Invalidate(ctx)
		} else if current.Revision != baseline.Revision {
			crossingtrace.Record(ctx, crossingtrace.Event{Phase: "runtime.state-cut.changed", Revision: current.Revision})
		}
	}
	resolution, err = p.bindCrossingOpacity(ctx, baseline.Snapshot, intent.ParticipantAddress, resolution)
	if err != nil {
		return crossingPolicyCut{}, err
	}
	cut, err := p.crossingGates(baseline.Snapshot, intent, resolution)
	if err == nil {
		crossingtrace.Record(ctx, crossingtrace.Event{Phase: "internal.resolve-capability", Revision: baseline.Revision})
		phase := "crossing.decision.permit"
		if cut.disposition == policyDeny || cut.disposition == policyUnsupported {
			phase = "crossing.decision." + cut.disposition
		}
		crossingtrace.Record(ctx, crossingtrace.Event{Phase: phase, Decision: cut.disposition, Revision: baseline.Revision})
	}
	return cut, err
}

func (p *runtimeOwner) resolveCrossingPolicy(ctx context.Context, snapshot binding.RuntimeSnapshotV1, intent CrossingIntent) (CrossingResolution, error) {
	if !componentPresent(p.crossing) {
		return CrossingResolution{}, fault.New(fault.Conflict, "runtime-crossing-resolver-required", nil)
	}
	detached, err := isolatedSnapshot(snapshot)
	if err != nil {
		return CrossingResolution{}, err
	}
	resolution, err := boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) (CrossingResolution, error) {
		return p.crossing.Resolve(ctx, copyCrossingIntent(intent), detached)
	})
	if err != nil || admission.CheckFragment(resolution.Policy, admission.CrossingPolicy) != nil || !validReference(resolution.ReasonCode) {
		return CrossingResolution{}, fault.New(fault.Conflict, crossingPolicyUnavailable, nil)
	}
	document, _ := resolution.Policy.Document().(map[string]any)
	cut, _ := document["decision_cut_ref"].(string)
	crossingtrace.Record(ctx, crossingtrace.Event{Phase: "internal.resolve-policy-cut", Cut: cut})
	return resolution, nil
}

func copyCrossingIntent(intent CrossingIntent) CrossingIntent {
	intent.AuthorityBasisRefs = slices.Clone(intent.AuthorityBasisRefs)
	intent.RequiredEvidenceRefs = slices.Clone(intent.RequiredEvidenceRefs)
	intent.ProvenanceRefs = slices.Clone(intent.ProvenanceRefs)
	intent.EvidenceRefs = slices.Clone(intent.EvidenceRefs)
	intent.ObjectMarkingRefs = slices.Clone(intent.ObjectMarkingRefs)
	intent.LossAndLimitations = slices.Clone(intent.LossAndLimitations)
	return intent
}

func (p *runtimeOwner) crossingGates(snapshot binding.RuntimeSnapshotV1, intent CrossingIntent, resolution CrossingResolution) (crossingPolicyCut, error) {
	gates := resolution.Gates
	posture, downgraded := p.supportPosture(snapshot, intent, resolution)
	values := map[string]string{
		"caller_authorization": policyPermit, "target_authorization": policyPermit, "participant_authority": gates.ParticipantAuthority,
		"action_admission": gates.ActionAdmission, "visibility": gates.Visibility, "marking_authorization": gates.MarkingAuthorization,
		declassification: gates.Declassification, "transformation_validity": gates.TransformationValidity, "backend_support": policyPermit,
	}
	if posture == policyUnsupported {
		values["backend_support"] = policyUnsupported
	}
	for _, gate := range requiredCrossingGates(intent, resolution) {
		if values[gate] == "not-applicable" {
			values[gate] = policyUnknown
		}
	}
	if resolution.RequiredOperation != nil && !validCrossingTransformation(intent, resolution) {
		values["transformation_validity"] = policyUnknown
	}
	disposition, err := crossingDisposition(values, resolution.RequiredOperation != nil)
	return crossingPolicyCut{resolution, disposition, posture, values, downgraded}, err
}

func requiredCrossingGates(intent CrossingIntent, resolution CrossingResolution) []string {
	checks := []string{"participant_authority", "marking_authorization"}
	if intent.Direction == "egress" {
		checks = append(checks, "visibility")
	} else {
		checks = append(checks, "action_admission")
	}
	if crossingTransformOperation(intent.RequestedOperation) || resolution.RequiredOperation != nil {
		checks = append(checks, "transformation_validity")
	}
	if requiresCrossingDeclassification(intent, resolution) {
		checks = append(checks, declassification)
	}
	return checks
}

func requiresCrossingDeclassification(intent CrossingIntent, resolution CrossingResolution) bool {
	return intent.RequestedOperation == declassification || resolution.RequiredOperation != nil && *resolution.RequiredOperation == declassification
}

func crossingDisposition(values map[string]string, transforms bool) (string, error) {
	disposition := policyPermit
	for _, value := range values {
		switch value {
		case policyDeny:
			disposition = policyDeny
		case policyUnsupported, policyUnknown:
			if disposition != policyDeny {
				disposition = policyUnsupported
			}
		case policyPermit, "not-applicable":
		default:
			return "", invalidCommand()
		}
	}
	if disposition == policyPermit && transforms {
		disposition = crossingTransform
	}
	return disposition, nil
}

func crossingSupportFeatures(intent CrossingIntent, resolution CrossingResolution) []string {
	features := []string{"participant_egress_projection"}
	if intent.Direction == ingressDirection {
		features[0] = "participant_ingress_admission"
	}
	if crossingNeedsTransformSupport(intent.RequestedOperation) || resolution.RequiredOperation != nil && crossingNeedsTransformSupport(*resolution.RequiredOperation) {
		features = append(features, "participant_transformation")
	}
	if requiresCrossingDeclassification(intent, resolution) {
		features = append(features, "participant_declassification")
	}
	if intent.InteractionKind == "intervention" || intent.InteractionKind == handoffKind {
		features = append(features, "participant_intervention")
	}
	if intent.InteractionKind == participantInjectDeliveryKind {
		features = append(features, "participant_directed_inject_delivery")
	}
	return features
}

func (p *runtimeOwner) crossingPosture(intent CrossingIntent, resolution CrossingResolution) (string, []string) {
	levels := []string{supportExact, "bounded", supportDisclosedWeak}
	required := slices.Index(levels, resolution.RequiredSupportLevel)
	if required < 0 {
		return policyUnsupported, nil
	}
	features := crossingSupportFeatures(intent, resolution)
	if len(resolution.AllowedDowngrades) > 256 {
		return policyUnsupported, nil
	}
	if slices.ContainsFunc(features, func(feature string) bool {
		_, authorized := resolution.AllowedDowngrades[feature]
		return authorized
	}) {
		return p.crossingDowngradePosture(resolution, features, levels, required)
	}
	return p.strongestCrossingSupport(features, levels[:required+1]), nil
}

func (p *runtimeOwner) strongestCrossingSupport(features, levels []string) string {
	for _, candidate := range levels {
		gaps, err := admission.ParticipantFeatureSupportGaps(p.validator, p.target.manifest, features, candidate)
		if err == nil && len(gaps) == 0 {
			return candidate
		}
	}
	return policyUnsupported
}

func (p *runtimeOwner) crossingDowngradePosture(resolution CrossingResolution, features, levels []string, required int) (string, []string) {
	if resolution.DowngradePolicyRef == nil || resolution.DowngradeProvenanceRef == nil ||
		!validReference(*resolution.DowngradePolicyRef) || !validReference(*resolution.DowngradeProvenanceRef) {
		return policyUnsupported, nil
	}
	var downgraded []string
	weakest := 0
	for _, feature := range features {
		level := slices.Index(levels, p.strongestCrossingSupport([]string{feature}, levels))
		if level < 0 {
			return policyUnsupported, nil
		}
		if level > required {
			if resolution.AllowedDowngrades[feature] != levels[level] {
				return policyUnsupported, nil
			}
			downgraded = append(downgraded, feature)
		}
		weakest = max(weakest, level)
	}
	return levels[weakest], downgraded
}

func crossingNeedsTransformSupport(operation string) bool {
	return crossingTransformOperation(operation) && operation != declassification
}

func (p *runtimeOwner) crossingEvents(intent CrossingIntent, decision crossingPolicyCut, actor, predecessor string) ([2]binding.ParticipantCrossingOccurrenceV1, error) {
	var output [2]binding.ParticipantCrossingOccurrenceV1
	now := referenceTimestamp(clock.Read(p.clock))
	requestID := "crossing-request." + operationID()
	requestEvent := "crossing-occurrence.requested." + operationID()
	decisionID := "crossing-decision." + operationID()
	policy, _ := decision.resolution.Policy.Document().(map[string]any)
	cutRef, _ := policy["decision_cut_ref"].(string)
	intent = crossingSupportEvidence(intent, decision)
	base := map[string]any{
		"schema_name": "participant-crossing-occurrence", keySchemaVersion: crossingOccurrenceV1, keyEventType: "participant-crossing-occurrence",
		"extension_policy": "closed", keyParticipantAddress: intent.ParticipantAddress, keyEpisodeID: intent.EpisodeID,
		"occurred_at": now, "recorded_at": now, "ingested_at": now, keyClockAuthority: "runtime.control-plane.clock",
		"ordering_basis": intent.OrderModel, "actor_ref": actor, "producer_ref": "runtime.control-plane.participant-crossing",
		keyProvenanceRefs: append([]string{}, intent.ProvenanceRefs...), keyEvidenceRefs: append([]string{}, intent.EvidenceRefs...),
		keyObjectMarkingRefs: append([]string{}, intent.ObjectMarkingRefs...), keyAuthorizationScope: intent.AuthorizationScope,
	}
	common := map[string]any{
		keyDirection: intent.Direction, keyInteractionKind: intent.InteractionKind, keyAudienceScopeRef: intent.AudienceScopeRef,
		keySubject: intent.Subject.Document(), keyControllerRef: intent.ControllerRef, keyAuthorityBasisRefs: append([]string{}, intent.AuthorityBasisRefs...),
		"policy": policy, keyOrderModel: intent.OrderModel, "backend_posture": decision.posture,
		keyLossAndLimitations: append([]string{}, intent.LossAndLimitations...), keyRequiredEvidenceRefs: append([]string{}, intent.RequiredEvidenceRefs...),
	}
	request := maps.Clone(common)
	request["stage"], request["request_id"], request["effective_order"] = crossingRequested, requestID, intent.EffectiveOrder
	request["requested_operation"], request["action_or_projection_ref"] = intent.RequestedOperation, intent.ActionOrProjectionRef
	base[keyEventID], base["predecessor_event_refs"], base["occurrence"] = requestEvent, []string{}, request
	if predecessor != "" {
		base["predecessor_event_refs"] = []string{predecessor}
	}
	base["logical_order_ref"] = "runtime.crossing-order:" + strconv.FormatInt(intent.EffectiveOrder, 10)
	if err := encodeTo(base, &output[0]); err != nil {
		return output, err
	}
	common["stage"], common["request_ref"], common["effective_order"] = crossingDecided, requestID, intent.EffectiveOrder+1
	common["decision_id"], common["decision_revision"], common["gates"] = decisionID, 1, decision.gates
	common[keyDisposition], common["reason_code"] = decision.disposition, decision.resolution.ReasonCode
	if decision.posture == policyUnsupported {
		common["reason_code"] = "backend-feature-unsupported"
	}
	if decision.disposition == crossingTransform {
		common["required_operation"] = *decision.resolution.RequiredOperation
	}
	if decision.resolution.OpacityEnforcement != nil {
		common["opacity_enforcement"] = decision.resolution.OpacityEnforcement.Document()
	}
	base[keyEventID], base["predecessor_event_refs"], base["occurrence"] = "crossing-occurrence.decided."+operationID(), []string{requestEvent}, common
	base["logical_order_ref"] = cutRef + ":order:" + strconv.FormatInt(intent.EffectiveOrder+1, 10)
	err := encodeTo(base, &output[1])
	return output, err
}

func crossingSupportEvidence(intent CrossingIntent, decision crossingPolicyCut) CrossingIntent {
	if len(decision.downgraded) == 0 {
		return intent
	}
	intent = copyCrossingIntent(intent)
	policyRef, provenanceRef := *decision.resolution.DowngradePolicyRef, *decision.resolution.DowngradeProvenanceRef
	if !slices.Contains(intent.ProvenanceRefs, policyRef) {
		intent.ProvenanceRefs = append(intent.ProvenanceRefs, policyRef)
	}
	if !slices.Contains(intent.EvidenceRefs, provenanceRef) {
		intent.EvidenceRefs = append(intent.EvidenceRefs, provenanceRef)
	}
	for _, feature := range decision.downgraded {
		limitation := "limitation:" + feature + ":admitted-downgrade"
		if !slices.Contains(intent.LossAndLimitations, limitation) {
			intent.LossAndLimitations = append(intent.LossAndLimitations, limitation)
		}
	}
	return intent
}

func crossingDeliveryEvents(decision binding.ParticipantCrossingOccurrenceV1, transformed *binding.ParticipantCrossingOccurrenceV1, delivered bool) ([]binding.ParticipantCrossingOccurrenceV1, error) {
	envelope, err := transportObject(decision)
	if err != nil {
		return nil, err
	}
	previous, _ := envelope["occurrence"].(map[string]any)
	decisionID := previous["decision_id"]
	if transformed != nil {
		envelope, err = transportObject(*transformed)
		if err != nil {
			return nil, err
		}
		previous, _ = envelope["occurrence"].(map[string]any)
	}
	policy, _ := previous["policy"].(map[string]any)
	subject, _ := previous[keySubject].(map[string]any)
	number, _ := previous["effective_order"].(json.Number)
	order, err := number.Int64()
	if err != nil || order > math.MaxInt64-2 {
		return nil, invalidCommand()
	}
	cut, _ := policy["decision_cut_ref"].(string)
	detail := map[string]any{
		keyDirection: previous[keyDirection], keyInteractionKind: previous[keyInteractionKind], keyAudienceScopeRef: previous[keyAudienceScopeRef],
		keySubject: subject, keyControllerRef: previous[keyControllerRef], keyAuthorityBasisRefs: previous[keyAuthorityBasisRefs],
		"policy": policy, keyOrderModel: previous[keyOrderModel], "backend_posture": previous["backend_posture"],
		keyLossAndLimitations: previous[keyLossAndLimitations], "decision_ref": decisionID, "owning_occurrence_ref": subject[keySubjectRef],
	}
	build := func(stage string, position int64, fields map[string]any) (binding.ParticipantCrossingOccurrenceV1, error) {
		occurrence := maps.Clone(detail)
		maps.Copy(occurrence, fields)
		occurrence["stage"], occurrence["effective_order"] = stage, position
		envelope["logical_order_ref"] = cut + ":order:" + strconv.FormatInt(position, 10)
		envelope["predecessor_event_refs"] = []any{envelope[keyEventID]}
		envelope[keyEventID], envelope["occurrence"] = "crossing-occurrence."+stage+"."+operationID(), occurrence
		var event binding.ParticipantCrossingOccurrenceV1
		encodeErr := encodeTo(envelope, &event)
		return event, encodeErr
	}
	attemptID := "crossing-delivery-attempt." + operationID()
	disposition := controlEffectWithheld
	if delivered {
		disposition = "attempted"
	}
	attemptFields := map[string]any{keyAttemptID: attemptID, keyDisposition: disposition}
	if transformed != nil {
		attemptFields["transformation_ref"] = previous["transformation_id"]
	}
	attempt, err := build("delivery-attempted", order+1, attemptFields)
	if err != nil {
		return nil, err
	}
	if !delivered {
		return []binding.ParticipantCrossingOccurrenceV1{attempt}, nil
	}
	delivery, err := build(crossingTraceTextDelivered, order+2, map[string]any{"attempt_ref": attemptID,
		"delivery_id": "crossing-delivery." + operationID(), "delivery_order": order + 2, keyDisposition: crossingTraceTextDelivered})
	if err != nil {
		return nil, err
	}
	return []binding.ParticipantCrossingOccurrenceV1{attempt, delivery}, nil
}

type crossingHistoryContext struct {
	history, subjects, policies, opacity [][]byte
	evidence, authority                  []string
}

func (c crossingHistoryContext) CrossingOccurrences() [][]byte     { return c.history }
func (c crossingHistoryContext) CrossingSubjects() [][]byte        { return c.subjects }
func (c crossingHistoryContext) CrossingPolicies() [][]byte        { return c.policies }
func (c crossingHistoryContext) CrossingEvidenceRefs() []string    { return c.evidence }
func (c crossingHistoryContext) CrossingAuthorityRefs() []string   { return c.authority }
func (c crossingHistoryContext) CrossingOpacitySupports() [][]byte { return c.opacity }

func (p *runtimeOwner) appendCrossing(ctx context.Context, baseline binding.RuntimeSnapshotV1, address string,
	events ...binding.ParticipantCrossingOccurrenceV1) (binding.RuntimeSnapshotV1, error) {
	histories, _ := baseline.ParticipantCrossingHistory.Value()
	if len(events) == 0 || len(histories[address]) > maxCrossingHistory-len(events) {
		return binding.RuntimeSnapshotV1{}, invalidCommand()
	}
	history := make([]json.RawMessage, 0, len(histories[address])+len(events))
	history, err := appendCrossingRows(history, histories[address])
	if err != nil {
		return binding.RuntimeSnapshotV1{}, err
	}
	history, err = appendCrossingRows(history, events)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, err
	}
	if validateErr := p.validateCrossingHistory(ctx, baseline, address, history, true); validateErr != nil {
		return binding.RuntimeSnapshotV1{}, validateErr
	}
	// Preserve every untouched participant history.
	wire := map[string]any{}
	for key, retained := range histories {
		wire[key] = retained
	}
	wire[address] = history
	snapshot, err := isolatedSnapshot(baseline)
	if err != nil {
		return snapshot, err
	}
	err = setField(&snapshot.ParticipantCrossingHistory, wire)
	return snapshot, err
}

func (p *runtimeOwner) validateCrossingHistory(ctx context.Context, snapshot binding.RuntimeSnapshotV1, address string, history []json.RawMessage, appending bool) error {
	trusted, err := p.crossingValidation(ctx, snapshot, address)
	if err != nil || len(history) == 0 {
		return err
	}
	if appending && len(trusted.OpacityEnforcementSupports) != 0 && !newCrossingBindsOpacity(snapshot, address, history) {
		return opacityUnavailable()
	}
	authority := crossingHistoryContext{evidence: trusted.KnownEvidenceRefs, authority: trusted.KnownAuthorityBasisRefs}
	for _, row := range history {
		authority.history = append(authority.history, row)
	}
	authority.subjects, err = crossingFragments(trusted.KnownSubjects, admission.CrossingSubject)
	if err != nil {
		return err
	}
	authority.policies, err = crossingFragments(trusted.Policies, admission.CrossingPolicy)
	if err != nil {
		return err
	}
	authority.opacity, err = crossingFragments(trusted.OpacityEnforcementSupports, admission.OpacitySupport)
	if err != nil {
		return err
	}
	_, err = p.validator.Validate(crossingContract, history[len(history)-1], snapshotLimits(), authority)
	return err
}

func appendCrossingRows[T any](history []json.RawMessage, rows []T) ([]json.RawMessage, error) {
	for _, row := range rows {
		raw, err := json.Marshal(row)
		if err != nil {
			return nil, err
		}
		history = append(history, raw)
	}
	return history, nil
}

func crossingFragments(fragments []admission.Fragment, profile admission.FragmentProfile) ([][]byte, error) {
	if len(fragments) > 4096 || admission.CheckFragmentBudget(fragments, 64<<20) != nil {
		return nil, invalidCommand()
	}
	out := make([][]byte, 0, len(fragments))
	for _, fragment := range fragments {
		if admission.CheckFragment(fragment, profile) != nil {
			return nil, invalidCommand()
		}
		raw, err := json.Marshal(fragment.Document())
		if err != nil {
			return nil, err
		}
		out = append(out, raw)
	}
	return out, nil
}

//nolint:ireturn // Only the admission package mints the sealed fragment.
func crossingSubject(owner *runtimeOwner, contract, viewID, address, episode string, document map[string]any) (admission.Fragment, error) {
	return crossingSubjectWithRevisions(owner, contract, viewID, address, episode, document, participantRevisionPaths{})
}

//nolint:ireturn // Only the admission package mints the sealed fragment.
func crossingSubjectWithRevisions(owner *runtimeOwner, contract, viewID, address, episode string, document map[string]any,
	paths participantRevisionPaths) (admission.Fragment, error) {
	body := maps.Clone(document)
	if paths.observation || paths.sourceEvidence {
		var err error
		body, err = transportObject(document)
		if err != nil {
			return nil, err
		}
	}
	delete(body, "generated_at")
	if paths.contentAddressed {
		if err := normalizeParticipantRevisionPaths(body, paths); err != nil {
			return nil, err
		}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	canonical, err := canonjson.Sorted(raw, true)
	if err != nil {
		return nil, err
	}
	contentDigest := digest.SHA256(canonical)
	subjectRef := viewID
	if paths.contentAddressed {
		subjectRef = participantViewSubjectRef(contentDigest)
	}
	return admission.AdmitFragment(owner.validator, admission.CrossingSubject, map[string]any{
		keySubjectKind: contract[:len(contract)-3], keyContractID: contract, keySubjectRef: subjectRef,
		keySubjectDigest: contentDigest, keyParticipantAddress: address, keyEpisodeID: episode,
	}, snapshotLimits())
}

func participantViewSubjectRef(contentDigest string) string {
	return "runtime.participant-view.subject." + strings.TrimPrefix(contentDigest, digest.Prefix)
}
