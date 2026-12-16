package control

import (
	"context"
	"encoding/json"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/internal/runtime/crossingtrace"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func (p *runtimeOwner) submitGovernedParticipantAction(ctx context.Context, identity Identity, command governedParticipantActionCommand,
	key string, base *binding.RuntimeSnapshotV1, expected map[string]*string) (binding.OperationReceiptV1, error) {
	ctx = crossingtrace.Begin(ctx)
	crossingtrace.Record(ctx, crossingtrace.Event{Phase: crossingTraceTextCrossingRequest})
	// The reference claims governed action ingress as one participant crossing.
	if err := p.authorize(ctx, identity, participantCrossingKind); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	input, err := runtimecontract.ParticipantActionInputFor(command.action)
	if err != nil || !p.governedActionConfigured(input) {
		return binding.OperationReceiptV1{}, invalidCommand()
	}
	participant := input.ParticipantAddress
	controller, err := actionController(identity, participant, command.evidence.AudienceScopeRef)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if p.governedMixedControlRequiresApproval(input, baseline.Snapshot) {
		return binding.OperationReceiptV1{}, invalidCommand()
	}
	_, arguments, apply, err := p.participantAction(command.action)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	intent, err := p.governedActionIntent(baseline.Snapshot, input, arguments, controller, command.evidence)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	crossingtrace.Record(ctx, crossingtrace.Event{Phase: crossingTraceTextInternalValidate, Revision: baseline.Revision})
	commitment, err := p.requestCommitment(participantCrossingKind, map[string]any{
		keyParticipantCommand: "governed-action", keyArguments: arguments, keyEpisodeID: intent.EpisodeID,
		keyAudienceScopeRef: intent.AudienceScopeRef, keyControllerRef: intent.ControllerRef, keyAuthorityBasisRefs: intent.AuthorityBasisRefs,
		keyRequiredEvidenceRefs: intent.RequiredEvidenceRefs, keyProvenanceRefs: intent.ProvenanceRefs, keyEvidenceRefs: intent.EvidenceRefs,
		keyObjectMarkingRefs: intent.ObjectMarkingRefs, keyAuthorizationScope: intent.AuthorizationScope, keyLossAndLimitations: intent.LossAndLimitations,
	}, base)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	claim, err := p.bindClaim(identity, participantCrossingKind, key, commitment)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	claim.domain = participantDomain
	candidate, err := p.governedActionCandidate(claim, baseline, participant, expected)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	prior, err := p.crossingReplay(ctx, baseline.Snapshot, participant, candidate, commitment.exact)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if prior != nil {
		return prior.Receipt(), nil
	}
	effect := effectRequest{kind: participantCrossingKind, revision: &baseline.Revision, base: base, key: key, commitment: commitment, apply: apply}
	return p.applyGovernedParticipantAction(ctx, identity, baseline, candidate, intent, effect, command.action)
}

//nolint:ireturn // Only the provider owner mints the sealed operation record.
func (p *runtimeOwner) governedActionCandidate(claim operationClaim, baseline provider.SnapshotState, participant string, expected map[string]*string) (provider.OperationRecord, error) {
	candidate, err := p.projectionCandidate(claim, baseline, participant)
	if err != nil {
		return nil, err
	}
	if expected != nil && !sameWire(expected, candidate.DecisionHistoryHeads()) {
		return nil, provider.ErrConflict
	}
	return p.withMixedDecisionHead(candidate, baseline.Snapshot)
}

// admitGovernedCrossing prepares the crossing of the action, transforms the
// action to its governed carrier and finishes the crossing admission. The
// governed carrier is the action that every later boundary admits.
//
//nolint:ireturn // The governed carrier is the sealed participant action request.
func (p *runtimeOwner) admitGovernedCrossing(ctx context.Context, identity Identity, baseline provider.SnapshotState, candidate provider.OperationRecord,
	intent CrossingIntent, effect *effectRequest, action runtimecontract.ParticipantActionRequest) (CrossingCut, runtimecontract.ParticipantActionRequest, bool, error) {
	cut, allowed, err := p.prepareActionCrossing(ctx, identity, baseline, candidate, intent)
	if err != nil || !allowed {
		return cut, action, allowed, err
	}
	governed := action
	if !sameWire(intent.Subject.Document(), cut.GovernedSubject.Document()) {
		if governed, effect.apply, err = p.transformCrossingAction(ctx, cut, action); err != nil {
			return cut, action, allowed, err
		}
	}
	cut, allowed, err = p.finishActionCrossingAdmission(ctx, baseline, cut)
	return cut, governed, allowed, err
}

// dispatchGovernedMixed dispatches the governed action to an installed mixed
// backend and records the consumed invocation grant in the candidate. A
// refused dispatch returns the unchanged candidate for its audited refusal.
//
//nolint:ireturn // Store records use the provider-owned sealed interface.
func (p *runtimeOwner) dispatchGovernedMixed(ctx context.Context, baseline provider.SnapshotState, cut CrossingCut, candidate provider.OperationRecord,
	governed runtimecontract.ParticipantActionRequest) (CrossingCut, provider.OperationRecord, *mixedInvocation, bool, error) {
	cut, invocation, refused, err := p.dispatchMixedAction(ctx, baseline, cut, governed)
	if err != nil || refused || invocation == nil {
		return cut, candidate, invocation, refused, err
	}
	claimed, err := invocation.claimed(candidate)
	if err != nil {
		return cut, candidate, invocation, false, err
	}
	return cut, claimed, invocation, false, nil
}

func (p *runtimeOwner) applyGovernedParticipantAction(ctx context.Context, identity Identity, baseline provider.SnapshotState,
	candidate provider.OperationRecord, intent CrossingIntent, effect effectRequest, action runtimecontract.ParticipantActionRequest) (binding.OperationReceiptV1, error) {
	cut, governed, allowed, err := p.admitGovernedCrossing(ctx, identity, baseline, candidate, intent, &effect, action)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	var invocation *mixedInvocation
	if allowed {
		var refused bool
		if cut, candidate, invocation, refused, err = p.dispatchGovernedMixed(ctx, baseline, cut, candidate, governed); refused {
			return p.rejectMixedAdmission(ctx, candidate)
		}
		if err != nil {
			return binding.OperationReceiptV1{}, err
		}
	}
	record, _, replay, err := p.claimEffect(ctx, candidate, &effect)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if replay {
		if err = p.verifyLiveCrossingReplayOpacity(ctx, intent.ParticipantAddress, record); err != nil {
			return binding.OperationReceiptV1{}, err
		}
		return record.Receipt(), nil
	}
	if invocation != nil {
		invocation.original, invocation.action = record, governed
	}
	return p.executeGovernedParticipantAction(ctx, baseline, cut, record, effect, allowed, invocation)
}

func (p *runtimeOwner) executeGovernedParticipantAction(ctx context.Context, baseline provider.SnapshotState,
	cut CrossingCut, record provider.OperationRecord, effect effectRequest, allowed bool, invocation *mixedInvocation) (binding.OperationReceiptV1, error) {
	defer func() {
		p.mutation.Lock()
		p.inFlight = false
		p.mutation.Unlock()
	}()
	if err := p.publishActionCrossing(ctx, baseline, cut); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if allowed {
		authorized := provider.SnapshotState{Snapshot: cut.NextSnapshot, Revision: baseline.Revision + 1}
		if invocation != nil {
			// A portable edge runs its invocation and admits only its verified native result.
			result := p.runMixedAction(ctx, authorized.Snapshot, effect, cut.Intent.ParticipantAddress, invocation)
			p.mutation.Lock()
			defer p.mutation.Unlock()
			if err := p.finishMixedAction(ctx, authorized, cut, invocation, result); err != nil {
				return binding.OperationReceiptV1{}, err
			}
			return record.Receipt(), nil
		}
		outcome := p.executeEffect(ctx, authorized.Snapshot, effect)
		p.mutation.Lock()
		defer p.mutation.Unlock()
		if err := p.finishParticipantAction(ctx, authorized, cut, outcome); err != nil {
			return binding.OperationReceiptV1{}, err
		}
	}
	return record.Receipt(), nil
}

func (p *runtimeOwner) finishActionCrossingAdmission(ctx context.Context, baseline provider.SnapshotState, cut CrossingCut) (CrossingCut, bool, error) {
	flow := p.resolveCrossingFlow(ctx, baseline, cut, "action-argument")
	cut.Audit.Details = flow.details()
	if !flow.permitted {
		denial, err := p.finalizeProjectionCut(cut, stateFailed, participantProjection{})
		return denial, false, err
	}
	cut, reason, err := p.evaluateCrossingControl(ctx, baseline, cut, "action-argument")
	if err != nil {
		return CrossingCut{}, false, err
	}
	if reason != "" {
		cut.Audit.Reason = reason
		denial, finalizeErr := p.finalizeProjectionCut(cut, stateFailed, participantProjection{})
		return denial, false, finalizeErr
	}
	data := provider.OperationData(cut.Record)
	data.ResultHistoryHeads, err = participantHistoryHeads(cut.NextSnapshot, cut.Intent.ParticipantAddress)
	if err != nil {
		return CrossingCut{}, false, err
	}
	cut.Record, err = provider.NewOperationRecord(data)
	if err != nil {
		return CrossingCut{}, false, err
	}
	controlDetails, err := crossingAuditDetails(cut)
	if err != nil {
		return CrossingCut{}, false, err
	}
	cut.Audit = invocationAudit(p, cut.Record, "authorize_participant_action", cut.Identity.ActorRef())
	cut.Audit.Details = maps.Clone(controlDetails)
	cut.Audit.Timestamp, _ = data.Status.UpdatedAt.Value()
	cut.Audit.Allowed, cut.Audit.Reason = true, "authorized"
	return cut, true, nil
}

func actionController(identity Identity, participant, audience string) (string, error) {
	prefix := "participant-control:" + participant + ":"
	var controller string
	for _, scope := range identityScopes(identity) {
		ref, matches := strings.CutPrefix(scope, prefix)
		if !matches {
			continue
		}
		if controller != "" || !validReference(ref) {
			return "", fault.New(fault.Authorization, "runtime-participant-controller-forbidden", nil)
		}
		controller = ref
	}
	if controller == "" || !participantAudienceAllows(identity, participant, audience) {
		return "", fault.New(fault.Authorization, "runtime-participant-controller-forbidden", nil)
	}
	return controller, nil
}

func (p *runtimeOwner) governedActionIntent(snapshot binding.RuntimeSnapshotV1, input runtimecontract.ParticipantActionInput,
	arguments any, controller string, evidence CrossingEvidence) (CrossingIntent, error) {
	participant := input.ParticipantAddress
	episodes, _ := snapshot.ParticipantEpisodeResults.Value()
	live := episodes[participant]
	episode, _ := live.EpisodeId.Value()
	status, _ := live.Status.Value()
	if !validReference(episode) || status != stateRunning || !componentPresent(p.participantModel) {
		return CrossingIntent{}, provider.ErrConflict
	}
	authority := p.actionAuthority(input)
	if len(authority) == 0 {
		return CrossingIntent{}, provider.ErrConflict
	}
	digest, err := commitmentOf(arguments)
	if err != nil {
		return CrossingIntent{}, err
	}
	ref := "participant-action-admission:" + participant + ":" + episode + ":" + input.ActionInstanceID
	subject, err := admission.AdmitFragment(p.validator, admission.CrossingSubject, map[string]any{
		keySubjectKind: "participant-action-admission", keyContractID: "participant-action-admission-v1",
		keySubjectRef: ref, keySubjectDigest: digest, keyParticipantAddress: participant, keyEpisodeID: episode,
	}, snapshotLimits())
	if err != nil {
		return CrossingIntent{}, err
	}
	intent, err := projectionIntent(snapshot, participant, episode, input.ActionContractAddress, subject, evidence)
	if err != nil {
		return CrossingIntent{}, err
	}
	intent.Direction, intent.InteractionKind, intent.RequestedOperation = ingressDirection, "action-proposal", admissionOperation
	if input.ValidatedSelection != nil {
		intent.InteractionKind = "candidate-selection"
	}
	intent.ControllerRef, intent.AuthorityBasisRefs = controller, authority
	return intent, nil
}

func (p *runtimeOwner) actionAuthority(input runtimecontract.ParticipantActionInput) []string {
	for _, resource := range p.participantModel.View().ParticipantResources {
		if resource.Address != input.ParticipantAddress || resource.Kind != "participant-behavior" {
			continue
		}
		var behavior struct {
			Actions    []string `json:"action_contract_addresses"`
			Boundaries []string `json:"observation_boundary_addresses"`
			Addresses  []string `json:"authority_anchor_addresses"`
			Refs       []string `json:"authority_anchor_refs"`
		}
		if json.Unmarshal(resource.Payload.JSON(), &behavior) != nil {
			return nil
		}
		if !slices.Contains(behavior.Actions, input.ActionContractAddress) || !slices.Contains(behavior.Boundaries, input.ObservationBoundaryAddress) {
			return nil
		}
		return preferredReferences(behavior.Addresses, behavior.Refs)
	}
	return nil
}

func (p *runtimeOwner) prepareActionCrossing(ctx context.Context, identity Identity, baseline provider.SnapshotState,
	candidate provider.OperationRecord, intent CrossingIntent) (CrossingCut, bool, error) {
	policy, err := p.resolveCrossing(ctx, baseline, intent)
	if err != nil {
		return CrossingCut{}, false, err
	}
	stages, err := p.crossingStages(ctx, baseline, intent, policy, identity.ActorRef())
	if err != nil {
		return CrossingCut{}, false, err
	}
	next, err := p.appendCrossing(ctx, baseline.Snapshot, intent.ParticipantAddress, stages.rows...)
	if err != nil {
		return CrossingCut{}, false, err
	}
	if _, snapshotErr := p.checkedSnapshot(next); snapshotErr != nil || baseline.Revision == math.MaxInt64 {
		return CrossingCut{}, false, provider.ErrConflict
	}
	crossingtrace.Record(ctx, crossingtrace.Event{Phase: crossingTraceTextInternalPrepareRecord, Revision: baseline.Revision})
	cut := CrossingCut{Intent: intent, Identity: identity, NextSnapshot: next, ExpectedHistoryHeads: candidate.DecisionHistoryHeads(),
		Record: candidate, Decision: &stages.decision, Disposition: &stages.disposition, GovernedSubject: stages.subject}
	allowed := stages.disposition == policyPermit
	if !allowed {
		denial, settleErr := p.finalizeProjectionCut(cut, stateFailed, participantProjection{})
		return denial, false, settleErr
	}
	return cut, true, nil
}

func (p *runtimeOwner) publishActionCrossing(ctx context.Context, baseline provider.SnapshotState, cut CrossingCut) error {
	p.mutation.Lock()
	defer p.mutation.Unlock()
	err := p.publishParticipantWrite(ctx, provider.Transition{
		ParticipantAddress: cut.Intent.ParticipantAddress, ExpectedRevision: baseline.Revision, Snapshot: cut.NextSnapshot,
		ExpectedHistoryHeads: cut.ExpectedHistoryHeads, ExpectedHead: cut.ExpectedHistoryHeads[crossingHistory+":"+cut.Intent.ParticipantAddress],
		Record: cut.Record, Audit: cut.Audit,
	})
	if err == nil {
		crossingtrace.Record(ctx, crossingtrace.Event{Phase: crossingTraceTextInternalAtomicCommit, Revision: baseline.Revision + 1})
	}
	return err
}

// Selected mixed-control actions need a live proposal authorizer. Installed
// approval authority is checked again after loading the snapshot.
func (p *runtimeOwner) governedActionConfigured(input runtimecontract.ParticipantActionInput) bool {
	return p.participantInstalled() && (p.mixed == nil || input.ValidatedSelection == nil)
}
