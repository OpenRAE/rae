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
	return p.publishResolution(ctx, candidate, records)
}

func supervisionForbidden() error {
	return fault.New(fault.Authorization, "runtime-supervision-forbidden", nil)
}

func (p *runtimeOwner) authorizeResolutionParent(identity Identity, request ResolutionRequest, parent provider.OperationRecord) error {
	scope := parent.AdmissionContext()
	if scope.TargetScope != p.targetRef() || scope.RunScope != p.scope {
		return supervisionForbidden()
	}
	supplied := identityScopes(identity)
	for _, subject := range scope.AuthorizationScope {
		if strings.HasPrefix(subject, "participant-control:") && !slices.Contains(supplied, subject) {
			return supervisionForbidden()
		}
	}
	state, _ := parent.Status().State.Value()
	data := provider.OperationData(parent)
	if state != stateIndeterminate || data.IdempotencyKey == request.IdempotencyKey || data.Invocation != nil && data.Invocation.Reserved {
		return provider.ErrConflict
	}
	for history := range data.DecisionHistoryHeads {
		if strings.HasPrefix(history, "mixed_composition_history:") {
			return provider.ErrConflict
		}
	}
	return nil
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (p *runtimeOwner) resolutionClaim(identity Identity, request ResolutionRequest, parent provider.OperationRecord) (provider.OperationRecord, error) {
	commitment, err := commitmentOf(map[string]any{
		keyDomain:  "raes.runtime.control-plane.indeterminate-resolution.request-commitment/v1",
		keyRequest: map[string]any{keyDisposition: string(request.Disposition)}, keyBaseSnapshot: nil,
	})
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

func (p *runtimeOwner) publishResolution(ctx context.Context, candidate provider.OperationRecord, records map[string]provider.OperationRecord) (binding.OperationReceiptV1, error) {
	options := provider.ClaimOptions{}
	if alreadyResolved(candidate, records) || p.inFlight {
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

func alreadyResolved(candidate provider.OperationRecord, records map[string]provider.OperationRecord) bool {
	target := candidate.AdmissionContext()
	for _, record := range records {
		if record == nil {
			continue
		}
		scope := record.AdmissionContext()
		state, _ := record.Status().State.Value()
		if scope.OperationKind == target.OperationKind && state == stateSucceeded && scope.ParentOperationID != nil &&
			*scope.ParentOperationID == *target.ParentOperationID && scope.TargetScope == target.TargetScope &&
			scope.RunScope == target.RunScope && scope.RequestCommitment == target.RequestCommitment &&
			slices.Contains(scope.AuthorizationScope, operatorScope) {
			return true
		}
	}
	return false
}
