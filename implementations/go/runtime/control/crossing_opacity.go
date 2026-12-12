package control

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const (
	runtimeOpacityProfile = "participant-opacity-runtime-reference-v1"
	crossingRequested     = "requested"
	crossingDecided       = "decided"
	crossingTransformed   = "transformed"
)

func (p *runtimeOwner) crossingValidation(ctx context.Context, snapshot binding.RuntimeSnapshotV1, participant string) (CrossingValidation, error) {
	if !componentPresent(p.crossing) {
		return CrossingValidation{}, opacityUnavailable()
	}
	detached, err := isolatedSnapshot(snapshot)
	if err != nil {
		return CrossingValidation{}, err
	}
	return boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) (CrossingValidation, error) {
		return p.crossing.ValidationContext(ctx, detached, participant)
	})
}

func (p *runtimeOwner) bindCrossingOpacity(ctx context.Context, snapshot binding.RuntimeSnapshotV1, participant string,
	resolution CrossingResolution) (CrossingResolution, error) {
	trusted, err := p.crossingValidation(ctx, snapshot, participant)
	if err != nil {
		return CrossingResolution{}, err
	}
	support := trusted.OpacityEnforcementSupports
	if len(support) == 0 && resolution.OpacityEnforcement == nil {
		return resolution, nil
	}
	binding, err := selectCrossingOpacity(support, resolution.OpacityEnforcement)
	if err != nil {
		return CrossingResolution{}, err
	}
	admitted, err := admission.AdmitFragment(p.validator, admission.OpacityEnforcement, binding, snapshotLimits())
	if err != nil {
		return CrossingResolution{}, opacityUnavailable()
	}
	resolution.OpacityEnforcement = admitted
	resolution.Gates = CrossingGates{ParticipantAuthority: policyDeny, ActionAdmission: policyDeny, Visibility: policyDeny,
		MarkingAuthorization: policyDeny, Declassification: policyDeny, TransformationValidity: policyDeny}
	resolution.ReasonCode = "participant-opacity-contained"
	resolution.RequiredOperation, resolution.Transformation, resolution.AllowedDowngrades = nil, nil, nil
	resolution.DowngradePolicyRef, resolution.DowngradeProvenanceRef = nil, nil
	return resolution, nil
}

func selectCrossingOpacity(support []admission.Fragment, explicit admission.Fragment) (map[string]any, error) {
	if len(support) > 64 || explicit == nil && len(support) != 1 ||
		explicit != nil && admission.CheckFragment(explicit, admission.OpacityEnforcement) != nil {
		return nil, opacityUnavailable()
	}
	for _, candidate := range support {
		if admission.CheckFragment(candidate, admission.OpacitySupport) != nil {
			return nil, opacityUnavailable()
		}
		known, _ := candidate.Document().(map[string]any)
		binding, _ := known[keyBinding].(map[string]any)
		if binding[keyProfileID] != runtimeOpacityProfile {
			continue
		}
		if explicit != nil && !sameWire(explicit.Document(), binding) {
			continue
		}
		return binding, nil
	}
	return nil, opacityUnavailable()
}

func newCrossingBindsOpacity(snapshot binding.RuntimeSnapshotV1, participant string, history []json.RawMessage) bool {
	retained, _ := snapshot.ParticipantCrossingHistory.Value()
	for _, row := range history[len(retained[participant]):] {
		var occurrence struct {
			Detail struct {
				Stage   string           `json:"stage"`
				Opacity *json.RawMessage `json:"opacity_enforcement"`
			} `json:"occurrence"`
		}
		if json.Unmarshal(row, &occurrence) != nil || occurrence.Detail.Stage == crossingDecided && occurrence.Detail.Opacity == nil {
			return false
		}
	}
	return true
}

func opacityUnavailable() error {
	return fault.New(fault.Conflict, "runtime-crossing-opacity-unavailable", nil)
}

//nolint:ireturn // The store returns the sealed operation record.
func (p *runtimeOwner) crossingReplay(ctx context.Context, snapshot binding.RuntimeSnapshotV1, participant string,
	candidate provider.OperationRecord, exact string) (provider.OperationRecord, error) {
	record, err := p.providerReplay(ctx, candidate, exact)
	if err != nil || record == nil {
		return record, err
	}
	if err = p.verifyCrossingReplayOpacity(ctx, snapshot, participant, record); err != nil {
		return nil, err
	}
	return record, nil
}

func (p *runtimeOwner) verifyLiveCrossingReplayOpacity(ctx context.Context, participant string, record provider.OperationRecord) error {
	cut, err := p.loadSnapshot(ctx)
	if err != nil {
		return err
	}
	return p.verifyCrossingReplayOpacity(ctx, cut.Snapshot, participant, record)
}

func (p *runtimeOwner) verifyCrossingReplayOpacity(ctx context.Context, snapshot binding.RuntimeSnapshotV1, participant string,
	record provider.OperationRecord) error {
	retained, err := retainedCrossingOpacity(snapshot, participant, record)
	if err != nil {
		return err
	}
	if len(retained) == 0 {
		return p.rejectReplayBeforeOpacityAdmission(ctx, snapshot, participant)
	}
	for _, decision := range retained {
		if err := p.verifyRetainedCrossingOpacity(ctx, snapshot, participant, decision); err != nil {
			return err
		}
	}
	return nil
}

func (p *runtimeOwner) verifyRetainedCrossingOpacity(ctx context.Context, snapshot binding.RuntimeSnapshotV1, participant string,
	retained crossingReplayOpacity) error {
	if len(retained.binding) == 0 {
		return p.rejectReplayBeforeOpacityAdmission(ctx, snapshot, participant)
	}
	intent, err := p.retainedCrossingIntent(retained.request)
	if err != nil || intent.ParticipantAddress != participant {
		return crossingHistoryUnverified()
	}
	document, err := transportObject(retained.binding)
	if err != nil {
		return crossingHistoryUnverified()
	}
	resolution, err := p.resolveCrossingPolicy(ctx, snapshot, intent)
	if err != nil {
		return provider.ErrIdempotencyConflict
	}
	resolution, err = p.bindCrossingOpacity(ctx, snapshot, participant, resolution)
	if err != nil || resolution.OpacityEnforcement == nil {
		return provider.ErrIdempotencyConflict
	}
	if !sameWire(document, resolution.OpacityEnforcement.Document()) {
		return provider.ErrIdempotencyConflict
	}
	return nil
}

func (p *runtimeOwner) rejectReplayBeforeOpacityAdmission(ctx context.Context, snapshot binding.RuntimeSnapshotV1, participant string) error {
	trusted, err := p.crossingValidation(ctx, snapshot, participant)
	if err != nil {
		return err
	}
	if len(trusted.OpacityEnforcementSupports) != 0 {
		return provider.ErrIdempotencyConflict
	}
	return nil
}

type crossingReplayOpacity struct {
	request binding.ParticipantCrossingOccurrenceV1
	binding json.RawMessage
}

type crossingReplayStage struct {
	Kind       string          `json:"stage"`
	RequestID  string          `json:"request_id"`
	RequestRef string          `json:"request_ref"`
	Opacity    json.RawMessage `json:"opacity_enforcement"`
}

func (stage crossingReplayStage) startsRequest(pendingID, priorStage string) bool {
	return pendingID == "" && validReference(stage.RequestID) && (priorStage == "" || priorStage == crossingTransformed)
}

func readCrossingReplayStage(occurrence binding.ParticipantCrossingOccurrenceV1, priorEvent string) (crossingReplayStage, error) {
	raw, _ := occurrence.Occurrence.Value()
	parents, _ := occurrence.PredecessorEventRefs.Value()
	var stage crossingReplayStage
	if json.Unmarshal(raw, &stage) != nil || priorEvent != "" && !slices.Equal(parents, []string{priorEvent}) {
		return crossingReplayStage{}, crossingHistoryUnverified()
	}
	return stage, nil
}

func retainedCrossingOpacity(snapshot binding.RuntimeSnapshotV1, participant string, record provider.OperationRecord) ([]crossingReplayOpacity, error) {
	key := crossingHistory + ":" + participant
	previous, current := record.DecisionHistoryHeads()[key], record.ResultHistoryHeads()[key]
	if current == nil || previous != nil && *previous == *current {
		return nil, nil
	}
	histories, _ := snapshot.ParticipantCrossingHistory.Value()
	rows := histories[participant]
	if len(rows) > maxCrossingHistory {
		return nil, crossingHistoryUnverified()
	}
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i], _ = row.EventId.Value()
	}
	end := slices.Index(ids, *current)
	start := 0
	if previous != nil {
		start = slices.Index(ids, *previous) + 1
		if start == 0 {
			return nil, crossingHistoryUnverified()
		}
	}
	if end < start {
		return nil, crossingHistoryUnverified()
	}
	occurrences := make([]binding.ParticipantCrossingOccurrenceV1, 0, end-start+1)
	for _, row := range rows[start : end+1] {
		var occurrence binding.ParticipantCrossingOccurrenceV1
		if err := encodeTo(row, &occurrence); err != nil {
			return nil, crossingHistoryUnverified()
		}
		occurrences = append(occurrences, occurrence)
	}
	return crossingDecisionOpacity(occurrences)
}

func crossingDecisionOpacity(occurrences []binding.ParticipantCrossingOccurrenceV1) ([]crossingReplayOpacity, error) {
	var retained []crossingReplayOpacity
	var pending binding.ParticipantCrossingOccurrenceV1
	var requestID, priorEvent, priorStage string
	for _, occurrence := range occurrences {
		stage, err := readCrossingReplayStage(occurrence, priorEvent)
		if err != nil {
			return nil, err
		}
		switch stage.Kind {
		case crossingRequested:
			if !stage.startsRequest(requestID, priorStage) {
				return nil, crossingHistoryUnverified()
			}
			pending, requestID = occurrence, stage.RequestID
		case crossingDecided:
			if priorStage != crossingRequested || stage.RequestRef != requestID {
				return nil, crossingHistoryUnverified()
			}
			retained = append(retained, crossingReplayOpacity{pending, stage.Opacity})
			requestID = ""
		}
		priorEvent, _ = occurrence.EventId.Value()
		priorStage = stage.Kind
	}
	if len(retained) == 0 || requestID != "" {
		return nil, crossingHistoryUnverified()
	}
	return retained, nil
}

func (p *runtimeOwner) retainedCrossingIntent(request binding.ParticipantCrossingOccurrenceV1) (CrossingIntent, error) {
	raw, _ := request.Occurrence.Value()
	var detail struct {
		Subject            json.RawMessage `json:"subject"`
		Direction          string          `json:"direction"`
		InteractionKind    string          `json:"interaction_kind"`
		AudienceScopeRef   string          `json:"audience_scope_ref"`
		ControllerRef      string          `json:"controller_ref"`
		AuthorityBasisRefs []string        `json:"authority_basis_refs"`
		RequestedOperation string          `json:"requested_operation"`
		ProjectedRef       string          `json:"action_or_projection_ref"`
		RequiredEvidence   []string        `json:"required_evidence_refs"`
		EffectiveOrder     int64           `json:"effective_order"`
		OrderModel         string          `json:"order_model"`
		Losses             []string        `json:"loss_and_limitations"`
	}
	if err := json.Unmarshal(raw, &detail); err != nil {
		return CrossingIntent{}, err
	}
	document, err := transportObject(detail.Subject)
	if err != nil {
		return CrossingIntent{}, err
	}
	subject, err := admission.AdmitFragment(p.validator, admission.CrossingSubject, document, snapshotLimits())
	if err != nil {
		return CrossingIntent{}, err
	}
	participant, _ := request.ParticipantAddress.Value()
	episode, _ := request.EpisodeId.Value()
	provenance, _ := request.ProvenanceRefs.Value()
	evidence, _ := request.EvidenceRefs.Value()
	markings, _ := request.ObjectMarkingRefs.Value()
	scope, _ := request.AuthorizationScope.Value()
	return CrossingIntent{
		ParticipantAddress: participant, EpisodeID: episode, Subject: subject, Direction: detail.Direction,
		InteractionKind: detail.InteractionKind, AudienceScopeRef: detail.AudienceScopeRef, ControllerRef: detail.ControllerRef,
		AuthorityBasisRefs: detail.AuthorityBasisRefs, RequestedOperation: detail.RequestedOperation, ActionOrProjectionRef: detail.ProjectedRef,
		RequiredEvidenceRefs: detail.RequiredEvidence, EffectiveOrder: detail.EffectiveOrder, OrderModel: detail.OrderModel,
		ProvenanceRefs: provenance, EvidenceRefs: evidence, ObjectMarkingRefs: markings, AuthorizationScope: scope, LossAndLimitations: detail.Losses,
	}, nil
}
