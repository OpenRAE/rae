package control

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type workerAuthority struct {
	owner    *runtimeOwner
	identity Identity
}

//nolint:ireturn // The approved runtime API exposes this interface.
func (p *runtimeOwner) WorkerAuthority(ctx context.Context, identity Identity) (execution.WorkerAuthority, error) {
	return valueFree(p.workerAuthority(ctx, identity))
}

//nolint:ireturn // The approved runtime API exposes this interface.
func (p *runtimeOwner) workerAuthority(ctx context.Context, identity Identity) (execution.WorkerAuthority, error) {
	if err := p.authorizeBackendWorker(ctx, identity); err != nil {
		return nil, err
	}
	if p.workerID != identity.ActorRef() && !p.hasSequenceWorker(identity.ActorRef()) {
		return nil, workerForbidden()
	}
	return valueFreeWorker{&workerAuthority{p, identity}}, nil
}

// valueFreeWorker is the worker authority that leaves the runtime. Each
// method makes its error value-free, because a store or backend failure
// can carry foreign text.
type valueFreeWorker struct{ authority *workerAuthority }

func (w valueFreeWorker) Request(ctx context.Context, reference execution.EngineReference) (binding.BackendOperationRequestV1, error) {
	return valueFree(w.authority.Request(ctx, reference))
}

func (w valueFreeWorker) Claim(ctx context.Context, reference execution.EngineReference, capabilities binding.BackendOperationCapabilitiesV1,
	approval binding.BackendOperationResponseV1) (execution.InvocationGrant, error) {
	return valueFree(w.authority.Claim(ctx, reference, capabilities, approval))
}

func (w valueFreeWorker) Observation(ctx context.Context, reference execution.EngineReference) (execution.ControlDeliveryGrant, error) {
	return valueFree(w.authority.Observation(ctx, reference))
}

func (w valueFreeWorker) ClaimControl(ctx context.Context, reference execution.EngineReference, id string) (execution.ControlDeliveryGrant, error) {
	return valueFree(w.authority.ClaimControl(ctx, reference, id))
}

func (w valueFreeWorker) Publish(ctx context.Context, reference execution.EngineReference,
	response binding.BackendOperationResponseV1) (binding.OperationStatusV1, error) {
	return valueFree(w.authority.Publish(ctx, reference, response))
}

func (w valueFreeWorker) Indeterminate(ctx context.Context, reference execution.EngineReference) (binding.OperationStatusV1, error) {
	return valueFree(w.authority.Indeterminate(ctx, reference))
}

func (w valueFreeWorker) AdvanceRuntime(ctx context.Context, reference execution.RuntimeSequenceReference) (string, error) {
	return valueFree(w.authority.AdvanceRuntime(ctx, reference))
}

func workerForbidden() error { return fault.New(fault.Authorization, "runtime-worker-forbidden", nil) }

func (p *runtimeOwner) authorizeWorker(ctx context.Context, identity Identity) error {
	if err := p.authorizeBackendWorker(ctx, identity); err != nil {
		return err
	}
	if p.workerID == "" || p.workerID != identity.ActorRef() {
		return workerForbidden()
	}
	return nil
}

func (p *runtimeOwner) authorizeBackendWorker(ctx context.Context, identity Identity) error {
	if err := p.authorize(ctx, identity, "worker_authority"); err != nil {
		return err
	}
	if !slices.Contains(identityScopes(identity), backendScope) {
		return workerForbidden()
	}
	return nil
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (w *workerAuthority) invocation(ctx context.Context, reference execution.EngineReference) (
	provider.OperationRecord, *provider.InvocationState, error) {
	p := w.owner
	if err := p.authorizeWorker(ctx, w.identity); err != nil {
		return nil, nil, err
	}
	if !validReference(reference.OperationID) || reference.WorkerID != p.workerID {
		return nil, nil, workerForbidden()
	}
	return w.retainedInvocation(ctx, reference)
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (w *workerAuthority) retainedInvocation(ctx context.Context, reference execution.EngineReference) (
	provider.OperationRecord, *provider.InvocationState, error) {
	p := w.owner
	records, err := storeCall(ctx, p, p.store.LoadRecords)
	if err != nil {
		return nil, nil, err
	}
	record := records[reference.OperationID]
	if record == nil {
		return nil, nil, workerForbidden()
	}
	scope := record.AdmissionContext()
	invocation := provider.OperationData(record).Invocation
	if invocation == nil || invocation.Delivery == nil || invocation.Delivery.Reference != reference ||
		scope.TargetScope != p.targetRef() || scope.RunScope != p.scope {
		return nil, nil, workerForbidden()
	}
	return record, invocation, nil
}

func (w *workerAuthority) Request(ctx context.Context, reference execution.EngineReference) (binding.BackendOperationRequestV1, error) {
	_, invocation, err := w.invocation(ctx, reference)
	if err != nil {
		return binding.BackendOperationRequestV1{}, err
	}
	return invocation.Request, nil
}

func (w *workerAuthority) Claim(ctx context.Context, reference execution.EngineReference, capabilities binding.BackendOperationCapabilitiesV1,
	approval binding.BackendOperationResponseV1) (execution.InvocationGrant, error) {
	p := w.owner
	record, invocation, err := w.invocation(ctx, reference)
	if err != nil {
		return execution.InvocationGrant{}, err
	}
	if reference.OwnerGeneration != p.generation || reference.DeploymentID != p.deployment {
		return execution.InvocationGrant{}, provider.ErrConflict
	}
	value, ok := p.deliveries.Load(reference.OperationID)
	pending, valid := value.(providerDelivery)
	state, _ := record.Status().State.Value()
	if !ok || !valid || invocation.Consumed || !invocation.Reserved || state != stateAccepted || pending.attempt.remaining() <= 0 {
		return execution.InvocationGrant{}, provider.ErrConflict
	}
	request, err := json.Marshal(invocation.Request)
	if err != nil {
		return execution.InvocationGrant{}, err
	}
	accepted, err := p.checkProviderWillingness(request, capabilities, approval, pending.attempt.command)
	if err != nil || accepted.capabilityDigest != pending.initially {
		return execution.InvocationGrant{}, provider.ErrConflict
	}
	consumed, err := p.consumeProviderClaim(ctx, pending.attempt, pending.claim, accepted.response)
	if err != nil {
		return execution.InvocationGrant{}, err
	}
	if !consumed {
		return execution.InvocationGrant{}, provider.ErrConflict
	}
	if err := p.readyForRequest(ctx); err != nil {
		return execution.InvocationGrant{}, err
	}
	remaining := pending.attempt.remaining()
	if remaining < time.Millisecond {
		return execution.InvocationGrant{}, provider.ErrConflict
	}
	return execution.InvocationGrant{Request: invocation.Request, RemainingBudget: remaining}, nil
}

func (w *workerAuthority) Publish(ctx context.Context, reference execution.EngineReference,
	response binding.BackendOperationResponseV1) (binding.OperationStatusV1, error) {
	p := w.owner
	_, _, err := w.invocation(ctx, reference)
	if err != nil {
		return binding.OperationStatusV1{}, err
	}
	message, detached, err := workerResponse(response)
	if err != nil {
		return binding.OperationStatusV1{}, err
	}
	record, err := w.retainWorkerResponse(ctx, reference, message, detached)
	if err != nil {
		return binding.OperationStatusV1{}, err
	}
	pending, live := p.deliveries.Load(reference.OperationID)
	state, _ := record.Status().State.Value()
	if !live || state != stateRunning {
		return record.Status(), nil
	}
	delivery, ok := pending.(providerDelivery)
	if !ok {
		return binding.OperationStatusV1{}, provider.ErrConflict
	}
	switch {
	case message.Kind == responseAcknowledgement && message.Disposition == "refused":
		if expireErr := p.expireProviderDelivery(context.WithoutCancel(ctx), delivery); expireErr != nil {
			return binding.OperationStatusV1{}, expireErr
		}
	case message.Kind == responseOutcome:
		outcome := p.admitProviderOutcome(ctx, delivery.effect, delivery.attempt, detached)
		if settleErr := p.settleProvider(ctx, delivery.attempt, delivery.claim, outcome); settleErr != nil {
			return binding.OperationStatusV1{}, settleErr
		}
		p.deliveries.Delete(reference.OperationID)
	default:
		return record.Status(), nil
	}
	current, err := p.currentProviderClaim(context.WithoutCancel(ctx), record)
	if err != nil {
		return binding.OperationStatusV1{}, err
	}
	return current.Status(), nil
}

func workerResponse(response binding.BackendOperationResponseV1) (supervisionMessage, binding.BackendOperationResponseV1, error) {
	var detached binding.BackendOperationResponseV1
	if admission.CheckTransport(response, snapshotLimits()) != nil || encodeTo(response, &detached) != nil {
		return supervisionMessage{}, detached, invalidCommand()
	}
	message, valid := supervisionResponseMessage(detached)
	if !valid || !slices.Contains([]string{responseAcknowledgement, stateProgress, responseOutcome, controlPhase, reconciliationAction}, message.Kind) {
		return supervisionMessage{}, detached, invalidCommand()
	}
	return message, detached, nil
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (w *workerAuthority) retainWorkerResponse(ctx context.Context, reference execution.EngineReference, message supervisionMessage,
	response binding.BackendOperationResponseV1) (provider.OperationRecord, error) {
	p := w.owner
	p.mutation.Lock()
	defer p.mutation.Unlock()
	record, invocation, err := w.retainedInvocation(ctx, reference)
	if err != nil {
		return nil, err
	}
	if !invocation.Consumed || message.ControlID != "" && !slices.Contains(invocation.Delivered, message.ControlID) {
		return nil, provider.ErrConflict
	}
	state, _ := record.Status().State.Value()
	if state != stateRunning && message.Kind != controlPhase && message.Kind != reconciliationAction {
		return record, nil
	}
	count := len(invocation.Responses)
	if !appendProviderResponse(invocation, response) {
		return nil, provider.ErrConflict
	}
	if count == len(invocation.Responses) {
		return record, nil
	}
	data := provider.OperationData(record)
	data.Invocation = invocation
	next, err := provider.NewOperationRecord(data)
	if err != nil {
		return nil, err
	}
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	return p.persistInvocation(ctx, baseline, record, next, invocationAudit(p, next, "operation_worker_response", w.identity.ActorRef()))
}

func (w *workerAuthority) Indeterminate(ctx context.Context, reference execution.EngineReference) (binding.OperationStatusV1, error) {
	p := w.owner
	record, invocation, err := w.invocation(ctx, reference)
	if err != nil {
		return binding.OperationStatusV1{}, err
	}
	state, _ := record.Status().State.Value()
	if !invocation.Consumed && state != stateAccepted && state != stateCancelled {
		return binding.OperationStatusV1{}, provider.ErrConflict
	}
	if value, live := p.deliveries.Load(reference.OperationID); live {
		pending, ok := value.(providerDelivery)
		if !ok {
			return binding.OperationStatusV1{}, provider.ErrConflict
		}
		if expireErr := p.expireProviderDelivery(context.WithoutCancel(ctx), pending); expireErr != nil {
			return binding.OperationStatusV1{}, expireErr
		}
		record, err = p.currentProviderClaim(context.WithoutCancel(ctx), record)
		if err != nil {
			return binding.OperationStatusV1{}, err
		}
	}
	return record.Status(), nil
}

func (w *workerAuthority) AdvanceRuntime(ctx context.Context, reference execution.RuntimeSequenceReference) (string, error) {
	return w.owner.AdvanceSequence(ctx, w.identity, reference)
}
