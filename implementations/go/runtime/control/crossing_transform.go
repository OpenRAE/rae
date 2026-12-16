package control

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"strconv"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/internal/runtime/crossingtrace"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const crossingTransform = "transform"

// CrossingActionTransformer resolves the governed action carrier.
type CrossingActionTransformer interface {
	TransformAction(ctx context.Context, intent CrossingIntent, subject admission.Fragment, incumbent runtimecontract.ParticipantActionRequest) (runtimecontract.ParticipantActionRequest, error)
}

// CrossingControlTransformer resolves the governed control intent.
type CrossingControlTransformer interface {
	TransformControl(ctx context.Context, intent CrossingIntent, subject, incumbent admission.Fragment) (admission.Fragment, error)
}

// CrossingView carries exactly one participant-directed wire form.
type CrossingView struct {
	Status  *binding.ParticipantStatusViewV1
	Context *binding.ParticipantContextViewV1
	History *binding.ParticipantHistoryViewV1
	Inject  *binding.ParticipantInjectDeliveryV1
}

// CrossingViewTransformer resolves the governed view without disclosing it.
type CrossingViewTransformer interface {
	TransformView(ctx context.Context, intent CrossingIntent, subject admission.Fragment, incumbent CrossingView) (CrossingView, error)
}

func crossingTransformOperation(operation string) bool {
	switch operation {
	case projectionOperation, "masking", "redaction", "transformation", declassification:
		return true
	}
	return false
}

func validCrossingTransformation(intent CrossingIntent, resolution CrossingResolution) bool {
	transformation := resolution.Transformation
	if transformation == nil || resolution.RequiredOperation == nil || !crossingTransformOperation(*resolution.RequiredOperation) ||
		admission.CheckFragment(transformation.ResultSubject, admission.CrossingSubject) != nil ||
		!validReference(transformation.RuleRef) || !validReference(transformation.RuleRevision) ||
		len(transformation.ResultMarkingRefs) > 4096 || len(transformation.Losses) > 4096 {
		return false
	}
	if *resolution.RequiredOperation == declassification && (transformation.DeclassificationBasisRef == nil ||
		!validReference(*transformation.DeclassificationBasisRef)) {
		return false
	}
	result, _ := transformation.ResultSubject.Document().(map[string]any)
	source, _ := intent.Subject.Document().(map[string]any)
	return result[keyParticipantAddress] == intent.ParticipantAddress && result[keyEpisodeID] == intent.EpisodeID &&
		result[keyContractID] == source[keyContractID] && result[keySubjectKind] == source[keySubjectKind] && result[keySubjectRef] != source[keySubjectRef]
}

type crossingSequence struct {
	rows        []binding.ParticipantCrossingOccurrenceV1
	decision    binding.ParticipantCrossingOccurrenceV1
	transformed *binding.ParticipantCrossingOccurrenceV1
	subject     admission.Fragment
	disposition string
}

func (p *runtimeOwner) crossingStages(ctx context.Context, baseline provider.SnapshotState, intent CrossingIntent,
	policy crossingPolicyCut, actor string) (crossingSequence, error) {
	if intent.EffectiveOrder > math.MaxInt64-5 {
		return crossingSequence{}, invalidCommand()
	}
	initial, err := p.crossingEvents(intent, policy, actor, "")
	if err != nil {
		return crossingSequence{}, err
	}
	result := crossingSequence{rows: initial[:], decision: initial[1], subject: intent.Subject, disposition: policy.disposition}
	if policy.disposition != crossingTransform {
		return result, nil
	}
	transformed, err := crossingTransformationEvent(intent, policy, initial[1])
	if err != nil {
		return crossingSequence{}, err
	}
	phase := "crossing.transform"
	if policy.resolution.RequiredOperation != nil && *policy.resolution.RequiredOperation == declassification {
		phase = "crossing.declassify"
	}
	crossingtrace.Record(ctx, crossingtrace.Event{Phase: phase, Decision: crossingTransform, Revision: baseline.Revision})
	result.rows = append(result.rows, transformed)
	result.transformed = &transformed
	transformation := policy.resolution.Transformation
	result.subject = transformation.ResultSubject
	if intent.Direction != ingressDirection {
		return result, nil
	}
	fresh := copyCrossingIntent(intent)
	fresh.Subject, fresh.RequestedOperation, fresh.EffectiveOrder = result.subject, admissionOperation, intent.EffectiveOrder+3
	subject, _ := result.subject.Document().(map[string]any)
	fresh.ActionOrProjectionRef, _ = subject[keySubjectRef].(string)
	fresh.ObjectMarkingRefs = slices.Clone(transformation.ResultMarkingRefs)
	resolved, err := p.resolveCrossing(ctx, baseline, fresh)
	if err != nil {
		return crossingSequence{}, err
	}
	predecessor, _ := transformed.EventId.Value()
	verified, err := p.crossingEvents(fresh, resolved, actor, predecessor)
	if err != nil {
		return crossingSequence{}, err
	}
	result.rows = append(result.rows, verified[:]...)
	result.decision, result.disposition = verified[1], resolved.disposition
	return result, nil
}

func crossingTransformationEvent(intent CrossingIntent, policy crossingPolicyCut, decision binding.ParticipantCrossingOccurrenceV1) (binding.ParticipantCrossingOccurrenceV1, error) {
	var result binding.ParticipantCrossingOccurrenceV1
	envelope, err := transportObject(decision)
	if err != nil {
		return result, err
	}
	detail, _ := envelope["occurrence"].(map[string]any)
	previous := detail["decision_id"]
	for _, key := range []string{"decision_id", "decision_revision", "request_ref", "gates", keyDisposition, "reason_code", "required_operation", keyRequiredEvidenceRefs} {
		delete(detail, key)
	}
	transformation := policy.resolution.Transformation
	order := intent.EffectiveOrder + 2
	detail["stage"], detail["effective_order"], detail["decision_ref"] = crossingTransformed, order, previous
	detail["transformation_id"], detail["operation"] = "crossing-transformation."+operationID(), *policy.resolution.RequiredOperation
	detail["source_subject"], detail["result_subject"] = intent.Subject.Document(), transformation.ResultSubject.Document()
	detail[keySubject] = detail["result_subject"]
	detail["rule_ref"], detail["rule_revision"] = transformation.RuleRef, transformation.RuleRevision
	detail["source_marking_refs"] = append([]string{}, intent.ObjectMarkingRefs...)
	detail["result_marking_refs"] = append([]string{}, transformation.ResultMarkingRefs...)
	detail["losses"] = append([]map[string]string{}, transformation.Losses...)
	if transformation.DeclassificationBasisRef != nil {
		detail["declassification_basis_ref"] = *transformation.DeclassificationBasisRef
	}
	cut, _ := detail["policy"].(map[string]any)["decision_cut_ref"].(string)
	envelope["logical_order_ref"] = cut + ":order:" + strconv.FormatInt(order, 10)
	envelope[keyObjectMarkingRefs] = detail["result_marking_refs"]
	envelope["predecessor_event_refs"], envelope[keyEventID] = []any{envelope[keyEventID]}, "crossing-occurrence.transformed."+operationID()
	err = encodeTo(envelope, &result)
	return result, err
}

// transformCrossingAction gives the governed action carrier and its effect.
//
//nolint:ireturn // The admitted action request type is sealed.
func (p *runtimeOwner) transformCrossingAction(ctx context.Context, cut CrossingCut,
	action runtimecontract.ParticipantActionRequest) (runtimecontract.ParticipantActionRequest, applyEffect, error) {
	transformer, ok := p.crossing.(CrossingActionTransformer)
	if !ok || !componentPresent(transformer) {
		return nil, nil, crossingTransformUnavailable()
	}
	governed, err := boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) (runtimecontract.ParticipantActionRequest, error) {
		return transformer.TransformAction(ctx, copyCrossingIntent(cut.Intent), cut.GovernedSubject, action)
	})
	input, inputErr := runtimecontract.ParticipantActionInputFor(governed)
	if err != nil || inputErr != nil || input.ParticipantAddress != cut.Intent.ParticipantAddress || len(p.actionAuthority(input)) == 0 {
		return nil, nil, crossingTransformUnavailable()
	}
	_, arguments, apply, err := p.participantAction(governed)
	if err != nil {
		return nil, nil, err
	}
	value, err := commitmentOf(arguments)
	if err != nil || !matchesCrossingCarrier(cut.GovernedSubject, value,
		"participant-action-admission:"+input.ParticipantAddress+":"+cut.Intent.EpisodeID+":"+input.ActionInstanceID) {
		return nil, nil, crossingTransformUnavailable()
	}
	return governed, apply, nil
}

func matchesCrossingCarrier(subject admission.Fragment, hash, ref string) bool {
	doc, _ := subject.Document().(map[string]any)
	return doc[keySubjectDigest] == hash && doc[keySubjectRef] == ref
}

func (p *runtimeOwner) transformCrossingControl(ctx context.Context, cut CrossingCut, input map[string]any) (map[string]any, error) {
	transformer, ok := p.crossing.(CrossingControlTransformer)
	if !ok || !componentPresent(transformer) {
		return nil, crossingTransformUnavailable()
	}
	incumbent, err := admission.AdmitFragment(p.validator, admission.ParticipantControlIntent, input, snapshotLimits())
	if err != nil {
		return nil, err
	}
	governed, err := boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) (admission.Fragment, error) {
		return transformer.TransformControl(ctx, copyCrossingIntent(cut.Intent), cut.GovernedSubject, incumbent)
	})
	if err != nil || admission.CheckFragment(governed, admission.ParticipantControlIntent) != nil {
		return nil, crossingTransformUnavailable()
	}
	doc, _ := governed.Document().(map[string]any)
	for _, key := range []string{keyEpisodeID, keyKind, keyDeclarationRef, keyControlApplication} {
		if !sameWire(doc[key], input[key]) {
			return nil, crossingTransformUnavailable()
		}
	}
	value, err := commitmentOf(doc)
	correlation, _ := doc["client_correlation_id"].(string)
	if err != nil || !matchesCrossingCarrier(cut.GovernedSubject, value, "participant-control-intent:"+cut.Intent.ParticipantAddress+":"+correlation) {
		return nil, crossingTransformUnavailable()
	}
	return doc, nil
}

func crossingTransformUnavailable() error {
	return fault.New(fault.Conflict, "runtime-crossing-transformation-unavailable", nil)
}

func (p *runtimeOwner) transformCrossingView(ctx context.Context, cut CrossingCut, view participantProjection) (participantProjection, error) {
	transformer, ok := p.crossing.(CrossingViewTransformer)
	if !ok || !componentPresent(transformer) {
		return participantProjection{}, crossingTransformUnavailable()
	}
	incumbent, err := crossingViewCarrier(view)
	if err != nil {
		return participantProjection{}, err
	}
	governed, err := boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) (CrossingView, error) {
		return transformer.TransformView(ctx, copyCrossingIntent(cut.Intent), cut.GovernedSubject, incumbent)
	})
	if err != nil {
		return participantProjection{}, crossingTransformUnavailable()
	}
	carrier, err := governed.single(view.Contract)
	if err != nil {
		return participantProjection{}, err
	}
	doc, err := transportObject(carrier)
	if err != nil {
		return participantProjection{}, err
	}
	return p.checkTransformedView(cut, view, doc)
}

func crossingViewCarrier(view participantProjection) (CrossingView, error) {
	var result CrossingView
	var destination any
	switch view.Contract {
	case statusViewContract:
		result.Status = new(binding.ParticipantStatusViewV1)
		destination = result.Status
	case contextViewContract:
		result.Context = new(binding.ParticipantContextViewV1)
		destination = result.Context
	case historyViewContract:
		result.History = new(binding.ParticipantHistoryViewV1)
		destination = result.History
	case injectDeliveryContract:
		result.Inject = new(binding.ParticipantInjectDeliveryV1)
		destination = result.Inject
	default:
		return CrossingView{}, crossingTransformUnavailable()
	}
	if json.Unmarshal(view.Payload, destination) != nil {
		return CrossingView{}, crossingTransformUnavailable()
	}
	return result, nil
}

func (view CrossingView) single(contract string) (any, error) {
	var result any
	for _, candidate := range []struct {
		contract string
		value    any
	}{
		{statusViewContract, view.Status}, {contextViewContract, view.Context},
		{historyViewContract, view.History}, {injectDeliveryContract, view.Inject},
	} {
		if !componentPresent(candidate.value) {
			continue
		}
		if candidate.contract != contract {
			return nil, crossingTransformUnavailable()
		}
		result = candidate.value
	}
	if result == nil {
		return nil, crossingTransformUnavailable()
	}
	return result, nil
}

func (p *runtimeOwner) checkTransformedView(cut CrossingCut, original participantProjection, doc map[string]any) (participantProjection, error) {
	var incumbent map[string]json.RawMessage
	if json.Unmarshal(original.Payload, &incumbent) != nil || doc[keyParticipantAddress] != cut.Intent.ParticipantAddress {
		return participantProjection{}, crossingTransformUnavailable()
	}
	for _, key := range []string{keyEpisodeID, "source_snapshot_ref"} {
		member, err := json.Marshal(doc[key])
		if err != nil || !sameWire(incumbent[key], json.RawMessage(member)) {
			return participantProjection{}, crossingTransformUnavailable()
		}
	}
	raw, err := json.Marshal(doc)
	if err != nil || p.validator.CheckPortable(original.Contract, raw, snapshotLimits()) != nil {
		return participantProjection{}, crossingTransformUnavailable()
	}
	viewID, _ := doc["view_id"].(string)
	subject, err := crossingSubjectWithRevisions(p, original.Contract, viewID, cut.Intent.ParticipantAddress, cut.Intent.EpisodeID, doc, original.revisionPaths)
	if err != nil || !sameWire(subject.Document(), cut.GovernedSubject.Document()) {
		return participantProjection{}, crossingTransformUnavailable()
	}
	return participantProjection{Contract: original.Contract, Payload: raw, revisionPaths: original.revisionPaths}, nil
}
