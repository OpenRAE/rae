package control

import (
	"context"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/internal/runtime/delivery"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/runtime/result"
)

// citedAbsence is the retained reconciliation that one absence resolution
// cites, and the evidence owner of its original invocation.
type citedAbsence struct {
	operation string
	request   binding.BackendOperationRequestV1
	response  binding.BackendOperationResponseV1
	claim     operationClaim
	evidence  result.EvidenceResolver
}

// ResolveBackendAbsence records an operator resolution child of an
// indeterminate invocation. The child cites the latest reconciliation
// response to the operator's own control. The evidence owner of the original
// invocation must verify it. The parent record and its reservation stay
// unchanged. A valid child releases the reservation for later admission.
func (p *runtimeOwner) ResolveBackendAbsence(ctx context.Context, identity Identity, id, controlID, key string) (binding.OperationReceiptV1, error) {
	return valueFree(p.resolveBackendAbsence(ctx, identity, id, controlID, key))
}

func (p *runtimeOwner) resolveBackendAbsence(ctx context.Context, identity Identity, id, controlID, key string) (binding.OperationReceiptV1, error) {
	if !validReference(id) || !validReference(controlID) {
		return binding.OperationReceiptV1{}, invalidCommand()
	}
	if err := p.authorizeSupervisor(ctx, identity); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if key == "" {
		// The reference requires an operator and a fresh resolution identity.
		return binding.OperationReceiptV1{}, supervisionForbidden()
	}
	cited, err := p.citeAbsence(ctx, identity, id, controlID, key)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if err = p.verifyAbsence(ctx, cited); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	return p.recordAbsence(ctx, cited)
}

// citeAbsence reads the scoped reconciliation evidence of a supervised parent.
func (p *runtimeOwner) citeAbsence(ctx context.Context, identity Identity, id, controlID, key string) (citedAbsence, error) {
	p.mutation.Lock()
	defer p.mutation.Unlock()
	parent, invocation, err := p.invocationForSupervision(ctx, identity, id)
	if err != nil {
		return citedAbsence{}, err
	}
	if invocation == nil {
		return citedAbsence{}, fault.New(fault.NotFound, "runtime-supervision-operation-not-found", nil)
	}
	index := slices.IndexFunc(invocation.Controls, func(control binding.BackendOperationControlV1) bool {
		retained, _ := control.ControlId.Value()
		return retained == controlID
	})
	response := latestReconciliation(invocation, controlID)
	if index < 0 || response == nil || !issuedBy(invocation.Controls[index], identity) {
		return citedAbsence{}, fault.New(fault.Authorization, "runtime-reconciliation-authority-unavailable", nil)
	}
	// The sealed record already joins each retained response to its request
	// and control. The commitment also requires scoped absence and cessation.
	commitment, err := delivery.AbsenceResolutionCommitment(invocation.Request, invocation.Controls[index], *response)
	if err != nil {
		return citedAbsence{}, fault.New(fault.EvidenceIntegrity, "runtime-reconciliation-absence-unestablished", nil)
	}
	// The claim checks the key bounds before the external verification.
	claim, err := p.bindClaim(identity, indeterminateResolutionKind, key, requestCommitment{valueFree: commitment})
	if err != nil {
		return citedAbsence{}, err
	}
	evidence, err := p.absenceEvidence(invocation)
	if state, _ := parent.Status().State.Value(); err != nil || state != stateIndeterminate {
		return citedAbsence{}, provider.ErrConflict
	}
	return citedAbsence{operation: id, request: invocation.Request, response: *response, claim: claim, evidence: evidence}, nil
}

// latestReconciliation gives the last retained reconciliation response to one control.
func latestReconciliation(invocation *provider.InvocationState, controlID string) *binding.BackendOperationResponseV1 {
	for _, response := range slices.Backward(invocation.Responses) {
		message, valid := supervisionResponseMessage(response)
		if valid && message.Kind == reconciliationAction && message.ControlID == controlID {
			return &response
		}
	}
	return nil
}

// issuedBy reports whether the identity issued the control with its present scopes.
func issuedBy(control binding.BackendOperationControlV1, identity Identity) bool {
	actor, _ := control.ActorId.Value()
	scope, _ := control.AuthorizationScope.Value()
	return actor == identity.ActorRef() && slices.Equal(scope, identityScopes(identity))
}

// absenceEvidence gives the evidence owner of the original invocation. A
// mixed invocation uses its own installation, never the current phase.
//
//nolint:ireturn // The installed evidence owner is a consumer interface.
func (p *runtimeOwner) absenceEvidence(invocation *provider.InvocationState) (result.EvidenceResolver, error) {
	if invocation.MixedBinding == nil {
		if !componentPresent(p.evidence) {
			return nil, provider.ErrConflict
		}
		return p.evidence, nil
	}
	if p.mixedRuntime == nil {
		return nil, provider.ErrConflict
	}
	id, _ := invocation.MixedBinding.BindingId.Value()
	native := p.mixedRuntime.backends[id]
	if native == nil || !sameWire(native.binding, *invocation.MixedBinding) {
		return nil, provider.ErrConflict
	}
	return native.evidence, nil
}

// verifyAbsence asks the evidence owner to verify the cited response. The
// call runs without the mutation lock under the observation budget.
func (p *runtimeOwner) verifyAbsence(ctx context.Context, cited citedAbsence) error {
	verified, err := boundedCall(ctx, p, execution.Control, p.supervision.Observation, func(ctx context.Context) (bool, error) {
		request, response, err := detachProviderEvidence(cited.request, cited.response)
		if err != nil {
			return false, err
		}
		return cited.evidence.ValidateEffects(ctx, request, response)
	})
	if err != nil {
		return fault.New(fault.Operational, "runtime-reconciliation-evidence-unavailable", nil)
	}
	if !verified {
		return fault.New(fault.EvidenceIntegrity, "runtime-reconciliation-evidence-unverified", nil)
	}
	return nil
}

// recordAbsence claims and commits the resolution child when the parent cut
// still retains the verified response.
func (p *runtimeOwner) recordAbsence(ctx context.Context, cited citedAbsence) (binding.OperationReceiptV1, error) {
	p.mutation.Lock()
	defer p.mutation.Unlock()
	records, err := storeCall(ctx, p, p.store.LoadRecords)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	parent := retainedOperationAt(records, cited.operation)
	if parent == nil {
		return binding.OperationReceiptV1{}, provider.ErrConflict
	}
	data := provider.OperationData(parent)
	state, _ := data.Status.State.Value()
	if state != stateIndeterminate || data.Invocation == nil ||
		!slices.ContainsFunc(data.Invocation.Responses, func(response binding.BackendOperationResponseV1) bool {
			return sameWire(response, cited.response)
		}) || cited.claim.key == data.IdempotencyKey {
		return binding.OperationReceiptV1{}, provider.ErrConflict
	}
	claim := cited.claim
	domain, _ := data.Receipt.Domain.Value()
	claim.domain = string(domain)
	claim.scope.ParentOperationID = new(cited.operation)
	candidate, err := p.newClaim(claim, stateRunning)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	return p.publishResolution(ctx, candidate, p.inFlight)
}

// absenceResolved reports whether a retained child discharges a reserved
// parent with verified absence. The child must be the successful operator
// resolution of the same target and run. Its commitment must cite a retained
// reconciliation response to a control that the child's actor issued with
// the child's scopes. The child needs a fresh idempotency key.
func absenceResolved(parent provider.OperationRecord, records map[string]provider.OperationRecord) bool {
	data := provider.OperationData(parent)
	parentID, _ := data.Receipt.OperationId.Value()
	state, _ := data.Status.State.Value()
	if data.Invocation == nil || state != stateIndeterminate {
		return false
	}
	target := parent.AdmissionContext()
	for id := range records {
		child := retainedOperationAt(records, id)
		if child == nil {
			continue
		}
		scope := child.AdmissionContext()
		childState, _ := child.Status().State.Value()
		key := child.ClaimIdentity().IdempotencyKey
		if scope.OperationKind == indeterminateResolutionKind && childState == stateSucceeded && scope.ParentOperationID != nil &&
			*scope.ParentOperationID == parentID && scope.TargetScope == target.TargetScope && scope.RunScope == target.RunScope &&
			slices.Contains(scope.AuthorizationScope, operatorScope) && key != "" && key != data.IdempotencyKey &&
			citesAbsence(data.Invocation, scope) {
			return true
		}
	}
	return false
}

// citesAbsence reports whether the child commitment cites one retained
// reconciliation of a control that the child's authority issued.
func citesAbsence(invocation *provider.InvocationState, scope provider.OperationAdmissionContext) bool {
	for _, control := range invocation.Controls {
		actor, _ := control.ActorId.Value()
		authority, _ := control.AuthorizationScope.Value()
		controlID, _ := control.ControlId.Value()
		if actor != scope.ActorID || !slices.Equal(authority, scope.AuthorizationScope) {
			continue
		}
		for _, response := range invocation.Responses {
			message, valid := supervisionResponseMessage(response)
			if !valid || message.Kind != reconciliationAction || message.ControlID != controlID {
				continue
			}
			commitment, err := delivery.AbsenceResolutionCommitment(invocation.Request, control, response)
			if err == nil && commitment == scope.RequestCommitment {
				return true
			}
		}
	}
	return false
}
