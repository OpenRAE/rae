package control

import (
	"context"
	"slices"
	"time"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type workerControlKey struct{ operation, control string }

func (p *runtimeOwner) reserveWorkerControl(key workerControlKey, remaining func() time.Duration) bool {
	active := 0
	p.controlCuts.Range(func(index, value any) bool {
		budget, ok := value.(func() time.Duration)
		if !ok || budget() <= 0 {
			p.controlCuts.Delete(index)
		} else {
			active++
		}
		return true
	})
	if active >= 256 || remaining() <= 0 {
		return false
	}
	_, exists := p.controlCuts.LoadOrStore(key, remaining)
	return !exists
}

func (w *workerAuthority) Observation(ctx context.Context, reference execution.EngineReference) (execution.ControlDeliveryGrant, error) {
	return w.observation(ctx, reference, nil)
}

func (w *workerAuthority) observation(ctx context.Context, reference execution.EngineReference, supplied *binding.BackendOperationControlV1) (execution.ControlDeliveryGrant, error) {
	if _, _, err := w.invocation(ctx, reference); err != nil {
		return execution.ControlDeliveryGrant{}, err
	}
	p := w.owner
	p.mutation.Lock()
	defer p.mutation.Unlock()
	record, invocation, err := w.retainedInvocation(ctx, reference)
	if err != nil {
		return execution.ControlDeliveryGrant{}, err
	}
	raw, _ := p.deliveries.Load(reference.OperationID)
	pending, held := raw.(providerDelivery)
	state, _ := record.Status().State.Value()
	if !held || state != stateRunning || !invocation.Consumed || !invocation.Reserved {
		return execution.ControlDeliveryGrant{}, provider.ErrConflict
	}
	proposal, err := workerObservationProposal(invocation, supplied)
	if err != nil {
		return execution.ControlDeliveryGrant{}, err
	}
	id := proposal.id

	control, err := p.newSupervisionControl(w.identity, proposal, invocation.Request)
	if err != nil {
		return execution.ControlDeliveryGrant{}, err
	}
	budget, err := p.supervisionBudget(control)
	if err != nil {
		return execution.ControlDeliveryGrant{}, err
	}
	remaining := func() time.Duration { return min(budget(), pending.attempt.remaining(), reference.ControlBudget) }
	if remaining() < time.Millisecond {
		return execution.ControlDeliveryGrant{}, provider.ErrConflict
	}
	invocation.Controls = append(invocation.Controls, control)
	invocation.Automatic = append(invocation.Automatic, id)
	invocation.Delivered = append(invocation.Delivered, id)
	if commitErr := w.commitWorkerControl(ctx, record, invocation, "operation_supervision"); commitErr != nil {
		return execution.ControlDeliveryGrant{}, commitErr
	}
	return remainingControlGrant(control, remaining())
}

func workerObservationProposal(invocation *provider.InvocationState, supplied *binding.BackendOperationControlV1) (supervisionProposal, error) {
	if supplied == nil {
		return supervisionProposal{id: operationID(), action: Observe}, nil
	}
	id, _ := supplied.ControlId.Value()
	action, _ := supplied.Action.Value()
	if !validReference(id) || action != string(Observe) && action != string(Reconcile) {
		return supervisionProposal{}, workerForbidden()
	}
	for _, prior := range invocation.Controls {
		priorID, _ := prior.ControlId.Value()
		if priorID == id {
			return supervisionProposal{}, provider.ErrConflict
		}
	}
	return supervisionProposal{id: id, action: SupervisionAction(action), carrier: supplied}, nil
}

func (w *workerAuthority) ClaimControl(ctx context.Context, reference execution.EngineReference, id string) (execution.ControlDeliveryGrant, error) {
	if !validReference(id) {
		return execution.ControlDeliveryGrant{}, invalidCommand()
	}
	if _, _, err := w.invocation(ctx, reference); err != nil {
		return execution.ControlDeliveryGrant{}, err
	}
	p := w.owner
	p.mutation.Lock()
	defer p.mutation.Unlock()
	record, invocation, err := w.retainedInvocation(ctx, reference)
	if err != nil {
		return execution.ControlDeliveryGrant{}, err
	}
	key := workerControlKey{reference.OperationID, id}
	raw, _ := p.controlCuts.Load(key)
	budget, admitted := raw.(func() time.Duration)
	if !admitted || !invocation.Consumed || !invocation.Reserved || slices.Contains(invocation.Delivered, id) {
		return execution.ControlDeliveryGrant{}, provider.ErrConflict
	}
	for _, control := range invocation.Controls {
		controlID, _ := control.ControlId.Value()
		if controlID != id {
			continue
		}
		if budget() < time.Millisecond {
			return execution.ControlDeliveryGrant{}, provider.ErrConflict
		}
		invocation.Delivered = append(invocation.Delivered, id)
		commitErr := w.commitWorkerControl(ctx, record, invocation, "operation_worker_control")
		p.controlCuts.Delete(key)
		if commitErr != nil {
			return execution.ControlDeliveryGrant{}, commitErr
		}
		return remainingControlGrant(control, min(budget(), reference.ControlBudget))
	}
	return execution.ControlDeliveryGrant{}, provider.ErrConflict
}

func remainingControlGrant(control binding.BackendOperationControlV1, left time.Duration) (execution.ControlDeliveryGrant, error) {
	left = left.Truncate(time.Millisecond)
	if left <= 0 {
		return execution.ControlDeliveryGrant{}, provider.ErrConflict
	}
	return execution.ControlDeliveryGrant{Control: control, RemainingBudget: left}, nil
}

func (w *workerAuthority) commitWorkerControl(ctx context.Context, record provider.OperationRecord, invocation *provider.InvocationState,
	action string) error {
	p := w.owner
	data := provider.OperationData(record)
	data.Invocation = invocation
	next, err := provider.NewOperationRecord(data)
	if err != nil {
		return err
	}
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return err
	}
	audit := invocationAudit(p, next, action, w.identity.ActorRef())
	_, err = p.persistInvocation(ctx, baseline, record, next, audit)
	return err
}
