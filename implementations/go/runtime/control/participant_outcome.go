package control

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/address"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// maxOutcomeExclusions bounds the observation references that one correction excludes.
const maxOutcomeExclusions = 4096

// ParticipantOutcomeRequest asks for the interpretation of one recorded state cut.
// ExpectedRevision names the outcome predecessor revision. ExpectedSnapshotRevision
// names the committed snapshot revision.
type ParticipantOutcomeRequest struct {
	ParticipantAddress, EpisodeID, OutcomeID, EventID, RuleAddress string
	ExpectedRevision, ExpectedSnapshotRevision                     int64
	ExcludedObservationRefs                                        []string
	CorrectionBasis                                                *string
}

func outcomeUnavailable() error {
	return fault.New(fault.Conflict, "runtime-participant-outcome-unavailable", nil)
}

func validOutcomeRequest(request ParticipantOutcomeRequest) bool {
	if !address.Valid(request.ParticipantAddress) || !address.Valid(request.RuleAddress) || request.ExpectedRevision < 0 ||
		request.ExpectedSnapshotRevision < 0 || len(request.ExcludedObservationRefs) > maxOutcomeExclusions ||
		request.CorrectionBasis != nil && !validReference(*request.CorrectionBasis) {
		return false
	}
	for _, text := range []string{request.EpisodeID, request.OutcomeID, request.EventID} {
		if !validReference(text) {
			return false
		}
	}
	for _, ref := range request.ExcludedObservationRefs {
		if !validReference(ref) {
			return false
		}
	}
	return true
}

// outcomeRequestDocument is the committed form of one outcome request.
type outcomeRequestDocument struct {
	Participant      string   `json:"participant_address"`
	Episode          string   `json:"episode_id"`
	OutcomeID        string   `json:"outcome_id"`
	EventID          string   `json:"event_id"`
	Rule             string   `json:"rule_address"`
	Revision         int64    `json:"expected_revision"`
	SnapshotRevision int64    `json:"expected_snapshot_revision"`
	Excluded         []string `json:"excluded_observation_refs"`
	CorrectionBasis  *string  `json:"correction_basis"`
}

func (request ParticipantOutcomeRequest) document() (map[string]any, error) {
	raw, err := json.Marshal(outcomeRequestDocument{
		Participant: request.ParticipantAddress, Episode: request.EpisodeID, OutcomeID: request.OutcomeID,
		EventID: request.EventID, Rule: request.RuleAddress, Revision: request.ExpectedRevision,
		SnapshotRevision: request.ExpectedSnapshotRevision, Excluded: append([]string{}, request.ExcludedObservationRefs...),
		CorrectionBasis: request.CorrectionBasis,
	})
	if err != nil {
		return nil, invalidCommand()
	}
	return transportObject(json.RawMessage(raw))
}

// RecordParticipantOutcome produces one local outcome report at the committed
// cut and commits it through the participant outcome history head. A retry of
// the same event identity returns the retained receipt.
func (p *runtimeOwner) RecordParticipantOutcome(ctx context.Context, identity Identity, request ParticipantOutcomeRequest) (binding.OperationReceiptV1, error) {
	return valueFree(p.recordParticipantOutcome(ctx, identity, request))
}

func (p *runtimeOwner) recordParticipantOutcome(ctx context.Context, identity Identity, request ParticipantOutcomeRequest) (binding.OperationReceiptV1, error) {
	if err := p.authorize(ctx, identity, participantControlKind); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	request.ExcludedObservationRefs = slices.Clone(request.ExcludedObservationRefs)
	if request.CorrectionBasis != nil {
		request.CorrectionBasis = new(*request.CorrectionBasis)
	}
	if !validOutcomeRequest(request) {
		return binding.OperationReceiptV1{}, invalidCommand()
	}
	rule, err := p.authorizedOutcomeRule(identity, request)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if !tryLockUntilCanceled(ctx, p.controlSubmissions.TryRLock) {
		return binding.OperationReceiptV1{}, ctx.Err()
	}
	defer p.controlSubmissions.RUnlock()
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	candidate, err := p.outcomeCandidate(identity, request, baseline)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	prior, err := p.providerReplay(ctx, candidate, "")
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if prior != nil {
		return prior.Receipt(), nil
	}
	return p.commitOutcome(ctx, identity, request, rule, baseline, candidate)
}

// commitOutcome produces and commits the report of a new request at the
// exact snapshot revision that the request names.
func (p *runtimeOwner) commitOutcome(ctx context.Context, identity Identity, request ParticipantOutcomeRequest, rule outcomeRule,
	baseline provider.SnapshotState, candidate provider.OperationRecord) (binding.OperationReceiptV1, error) {
	if request.ExpectedSnapshotRevision != baseline.Revision {
		return binding.OperationReceiptV1{}, provider.ErrStaleBaseSnapshot
	}
	if outcomeEventRecorded(baseline.Snapshot, request.EventID) {
		return binding.OperationReceiptV1{}, provider.ErrConflict
	}
	// A stored history that does not replay is an integrity failure. It
	// refuses each write.
	if err := requireOutcomeHistory(baseline.Snapshot); err != nil {
		return binding.OperationReceiptV1{}, fault.New(fault.EvidenceIntegrity, "runtime-participant-outcome-history-invalid", nil)
	}
	timestamp, _ := provider.OperationData(candidate).Status.UpdatedAt.Value()
	report, err := p.produceParticipantOutcome(baseline.Snapshot, rule, request,
		outcomeProduction{timestamp: timestamp, actor: identity.ActorRef(), scope: identity.ScopeRef()})
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	following, err := appendOutcomeReport(baseline.Snapshot, request.ParticipantAddress, report)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	// The stored history replays, so a following history that does not replay
	// has a report that does not follow its predecessor.
	if err = requireOutcomeHistory(following); err != nil {
		return binding.OperationReceiptV1{}, provider.ErrConflict
	}
	return p.publishOutcome(ctx, baseline, candidate, request.ParticipantAddress, following)
}

// outcomeEventRecorded reports whether any stored report holds the event identity.
func outcomeEventRecorded(snapshot binding.RuntimeSnapshotV1, event string) bool {
	histories, _ := snapshot.ParticipantOutcomeHistory.Value()
	for _, reports := range histories {
		for _, report := range reports {
			if id, _ := report.EventId.Value(); id == event {
				return true
			}
		}
	}
	return false
}

func appendOutcomeReport(snapshot binding.RuntimeSnapshotV1, participant string, report map[string]any) (binding.RuntimeSnapshotV1, error) {
	following, err := isolatedSnapshot(snapshot)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, err
	}
	histories, _ := following.ParticipantOutcomeHistory.Value()
	wire := make(map[string]any, len(histories)+1)
	for key, reports := range histories {
		wire[key] = reports
	}
	reports := []any{}
	for _, retained := range histories[participant] {
		reports = append(reports, retained)
	}
	wire[participant] = append(reports, report)
	err = setField(&following.ParticipantOutcomeHistory, wire)
	return following, err
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (p *runtimeOwner) outcomeCandidate(identity Identity, request ParticipantOutcomeRequest, baseline provider.SnapshotState) (provider.OperationRecord, error) {
	document, err := request.document()
	if err != nil {
		return nil, err
	}
	commitment, err := p.requestCommitment(participantControlKind, document, nil)
	if err != nil {
		return nil, err
	}
	claim, err := p.bindClaim(identity, participantControlKind, "outcome:"+request.EventID, commitment)
	if err != nil {
		return nil, err
	}
	claim.domain = participantDomain
	candidate, err := p.newClaim(claim, stateRunning)
	if err != nil {
		return nil, err
	}
	head, err := provider.HistoryHead(baseline.Snapshot, outcomeHistory, request.ParticipantAddress)
	if err != nil {
		return nil, err
	}
	data := provider.OperationData(candidate)
	data.DecisionHistoryHeads = map[string]*string{outcomeHistory + ":" + request.ParticipantAddress: head}
	return provider.NewOperationRecord(data)
}

func (p *runtimeOwner) publishOutcome(ctx context.Context, baseline provider.SnapshotState, candidate provider.OperationRecord,
	participant string, following binding.RuntimeSnapshotV1) (binding.OperationReceiptV1, error) {
	data := provider.OperationData(candidate)
	if err := setField(&data.Status.State, stateSucceeded); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if err := setField(&data.Status.ChangedAddresses, []string{participant}); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	key := outcomeHistory + ":" + participant
	head, err := provider.HistoryHead(following, outcomeHistory, participant)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	data.ResultHistoryHeads = map[string]*string{key: head}
	record, err := provider.NewOperationRecord(data)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	audit := invocationAudit(p, record, "record_participant_outcome", record.AdmissionContext().ActorID)
	audit.Timestamp, _ = data.Status.UpdatedAt.Value()
	audit.Reason = "accepted"
	transition := provider.Transition{ParticipantAddress: participant, ExpectedHead: data.DecisionHistoryHeads[key],
		ExpectedHistoryHeads: data.DecisionHistoryHeads, ExpectedRevision: baseline.Revision, Snapshot: following, Record: record, Audit: audit}
	retained, err := p.commitParticipantWrite(ctx, baseline, transition)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	return retained.Receipt(), nil
}

// authorizedOutcomeRule requires a participant-bound identity and a rule that
// an applicable behavior specification declares for the participant.
func (p *runtimeOwner) authorizedOutcomeRule(identity Identity, request ParticipantOutcomeRequest) (outcomeRule, error) {
	if !hasParticipantScope(identityScopes(identity), request.ParticipantAddress) {
		return outcomeRule{}, fault.New(fault.Authorization, "runtime-participant-controller-forbidden", nil)
	}
	if !componentPresent(p.participantModel) {
		return outcomeRule{}, outcomeUnavailable()
	}
	resources := p.participantModel.View().ParticipantResources
	var participant struct {
		Role    string   `json:"role"`
		Actions []string `json:"action_contract_addresses"`
	}
	var rule outcomeRule
	foundParticipant, err := modelResource(resources, "participant-behavior", request.ParticipantAddress, &participant)
	if err != nil {
		return outcomeRule{}, err
	}
	foundRule, err := modelResource(resources, "outcome-interpretation-rule", request.RuleAddress, &rule)
	if err != nil {
		return outcomeRule{}, err
	}
	if !foundParticipant || !foundRule {
		return outcomeRule{}, provider.ErrConflict
	}
	rule.Address = request.RuleAddress
	return rule, requireDeclaredOutcomeRule(resources, request.ParticipantAddress, participant.Role, participant.Actions, rule)
}

// requireDeclaredOutcomeRule requires one behavior specification that selects
// the participant and declares the rule. Each action source must be a
// participant action.
func requireDeclaredOutcomeRule(resources []processor.Resource, participant, role string, actions []string, rule outcomeRule) error {
	declared, err := outcomeRuleDeclared(resources, participant, role, rule.Address)
	if err != nil {
		return err
	}
	if !declared {
		return provider.ErrConflict
	}
	if len(rule.SourceLayers) != len(rule.SourceRefs) {
		return outcomeInvalid()
	}
	for index, layer := range rule.SourceLayers {
		if layer == "participant_action_outcome" && !slices.Contains(actions, rule.SourceRefs[index]) {
			return provider.ErrConflict
		}
	}
	return nil
}

// outcomeRuleDeclared reports whether a behavior specification that applies
// to the participant or its role declares the rule.
func outcomeRuleDeclared(resources []processor.Resource, participant, role, rule string) (bool, error) {
	for _, resource := range resources {
		if resource.Kind != behaviorSpecificationKind {
			continue
		}
		var specification struct {
			Participants []string `json:"participant_addresses"`
			Roles        []string `json:"participant_role_refs"`
			Rules        []string `json:"outcome_interpretation_rule_addresses"`
		}
		if json.Unmarshal(resource.Payload.JSON(), &specification) != nil {
			return false, outcomeInvalid()
		}
		if slices.Contains(specification.Rules, rule) &&
			(slices.Contains(specification.Participants, participant) || role != "" && slices.Contains(specification.Roles, role)) {
			return true, nil
		}
	}
	return false, nil
}

// modelResource decodes the one compiled resource of a kind and address.
func modelResource(resources []processor.Resource, kind, address string, output any) (bool, error) {
	for _, resource := range resources {
		if resource.Kind == kind && resource.Address == address {
			if json.Unmarshal(resource.Payload.JSON(), output) != nil {
				return false, outcomeInvalid()
			}
			return true, nil
		}
	}
	return false, nil
}
