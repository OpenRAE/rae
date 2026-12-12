package control

import (
	"context"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func (p *runtimeOwner) StopAdmission(ctx context.Context, identity Identity) error {
	return valueFreeError(p.stopAdmission(ctx, identity))
}

func (p *runtimeOwner) stopAdmission(ctx context.Context, identity Identity) error {
	if err := p.authorize(ctx, identity, "stop_effect_admission"); err != nil {
		return err
	}
	if !slices.Contains(identityScopes(identity), operatorScope) {
		return supervisionForbidden()
	}
	p.directory.gate.Lock()
	defer p.directory.gate.Unlock()
	p.mutation.Lock()
	defer p.mutation.Unlock()
	event := provider.AuditEvent{
		Timestamp: referenceTimestamp(clock.Read(p.clock)), Action: "stop_effect_admission",
		Identity: identity.ActorRef(), Allowed: true, Target: p.targetRef(),
	}
	_, err := storeCall(ctx, p, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, p.store.StopEffectAdmission(ctx, event)
	})
	return err
}

func (p *runtimeOwner) ResolveIndeterminateOperation(ctx context.Context, identity Identity, request ResolutionRequest) (binding.OperationReceiptV1, error) {
	return valueFree(p.resolveIndeterminateOperation(ctx, identity, request))
}

func (p *runtimeOwner) resolveIndeterminateOperation(ctx context.Context, identity Identity, request ResolutionRequest) (binding.OperationReceiptV1, error) {
	if request.Disposition != AcceptCurrentSnapshot || !validReference(request.OperationID) || request.IdempotencyKey == "" {
		return binding.OperationReceiptV1{}, invalidCommand()
	}
	if err := p.authorize(ctx, identity, "resolve_indeterminate_operation"); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if !slices.Contains(identityScopes(identity), operatorScope) {
		return binding.OperationReceiptV1{}, supervisionForbidden()
	}
	p.mutation.Lock()
	defer p.mutation.Unlock()
	records, err := storeCall(ctx, p, p.store.LoadRecords)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	parent := retainedOperationAt(records, request.OperationID)
	if parent == nil {
		return binding.OperationReceiptV1{}, fault.New(fault.NotFound, "runtime-resolution-parent-not-found", nil)
	}
	if authorizeErr := p.authorizeResolutionParent(identity, request, parent); authorizeErr != nil {
		return binding.OperationReceiptV1{}, authorizeErr
	}
	candidate, err := p.resolutionClaim(identity, request, parent)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	blocked := hasMatchingResolution(parent, candidate.AdmissionContext().RequestCommitment, records) || p.inFlight
	return p.publishResolution(ctx, candidate, blocked)
}

func supervisionForbidden() error {
	return fault.New(fault.Authorization, "runtime-supervision-forbidden", nil)
}

func (p *runtimeOwner) authorizeResolutionParent(identity Identity, request ResolutionRequest, parent provider.OperationRecord) error {
	scope := parent.AdmissionContext()
	if scope.TargetScope != p.targetRef() || scope.RunScope != p.scope {
		return supervisionForbidden()
	}
	if !resolutionCoversParticipantScope(identityScopes(identity), scope.AuthorizationScope) {
		return supervisionForbidden()
	}
	state, _ := parent.Status().State.Value()
	data := provider.OperationData(parent)
	if state != stateIndeterminate || data.IdempotencyKey == request.IdempotencyKey || resolutionParentBlocked(data) {
		return provider.ErrConflict
	}
	return nil
}

func resolutionCoversParticipantScope(supplied, required []string) bool {
	return !slices.ContainsFunc(required, func(subject string) bool {
		return strings.HasPrefix(subject, "participant-control:") && !slices.Contains(supplied, subject)
	})
}

func resolutionParentBlocked(data provider.OperationRecordData) bool {
	return data.Invocation != nil && data.Invocation.Reserved || hasMixedHistoryCut(data.DecisionHistoryHeads)
}

func hasMixedHistoryCut(heads map[string]*string) bool {
	for history := range heads {
		if strings.HasPrefix(history, "mixed_composition_history:") {
			return true
		}
	}
	return false
}

func resolutionRequestCommitment(disposition ResolutionDisposition) (string, error) {
	return commitmentOf(map[string]any{
		keyDomain:  "raes.runtime.control-plane.indeterminate-resolution.request-commitment/v1",
		keyRequest: map[string]any{keyDisposition: string(disposition)}, keyBaseSnapshot: nil,
	})
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (p *runtimeOwner) resolutionClaim(identity Identity, request ResolutionRequest, parent provider.OperationRecord) (provider.OperationRecord, error) {
	commitment, err := resolutionRequestCommitment(request.Disposition)
	if err != nil {
		return nil, err
	}
	claim, err := p.bindClaim(identity, indeterminateResolutionKind, request.IdempotencyKey, requestCommitment{valueFree: commitment})
	if err != nil {
		return nil, err
	}
	domain, _ := parent.Receipt().Domain.Value()
	claim.domain = string(domain)
	claim.scope.ParentOperationID = new(request.OperationID)
	return p.newClaim(claim, stateRunning)
}

// publishResolution claims a resolution child and commits its success. A
// blocked new claim leaves only the replay of a retained claim.
func (p *runtimeOwner) publishResolution(ctx context.Context, candidate provider.OperationRecord, blocked bool) (binding.OperationReceiptV1, error) {
	options := provider.ClaimOptions{}
	if blocked {
		options.NewClaimBlocked = provider.BlockCurrentState
	}
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	record, err := storeCall(ctx, p, func(ctx context.Context) (provider.OperationRecord, error) {
		return p.store.ClaimRecord(ctx, candidate, options)
	})
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if record == nil {
		return binding.OperationReceiptV1{}, provider.ErrConflict
	}
	expected, _ := candidate.Receipt().OperationId.Value()
	actual, _ := record.Receipt().OperationId.Value()
	if expected != actual {
		if err := provider.ValidateIdempotencyReplay(record, candidate, ""); err != nil {
			return binding.OperationReceiptV1{}, err
		}
		return record.Receipt(), nil
	}
	if options.NewClaimBlocked != provider.ClaimAllowed || !provider.RecordsEqual(candidate, record) {
		p.poisoned.Store(true)
		return binding.OperationReceiptV1{}, provider.ErrConflict
	}
	if _, err := p.commit(ctx, baseline, record, settlement{state: stateSucceeded}); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	return record.Receipt(), nil
}

func hasMatchingResolution(parent provider.OperationRecord, commitment string, records map[string]provider.OperationRecord) bool {
	parentID, _ := parent.Receipt().OperationId.Value()
	target := parent.AdmissionContext()
	excludedKey := parent.ClaimIdentity().IdempotencyKey
	for id := range records {
		record := retainedOperationAt(records, id)
		if record == nil {
			continue
		}
		scope := record.AdmissionContext()
		state, _ := record.Status().State.Value()
		key := record.ClaimIdentity().IdempotencyKey
		if scope.OperationKind == indeterminateResolutionKind && state == stateSucceeded && scope.ParentOperationID != nil &&
			*scope.ParentOperationID == parentID && scope.TargetScope == target.TargetScope &&
			scope.RunScope == target.RunScope && scope.RequestCommitment == commitment &&
			key != "" && key != excludedKey && slices.Contains(scope.AuthorizationScope, operatorScope) &&
			resolutionCoversParticipantScope(scope.AuthorizationScope, target.AuthorizationScope) {
			return true
		}
	}
	return false
}
