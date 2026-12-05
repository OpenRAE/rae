package control

import (
	"context"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type providerDelivery struct {
	attempt   providerAttempt
	effect    effectRequest
	claim     provider.OperationRecord
	initially string
}

func (p *runtimeOwner) hasPendingDelivery() bool {
	pending := false
	p.deliveries.Range(func(_, _ any) bool {
		pending = true
		return false
	})
	return pending
}

func (p *runtimeOwner) bindDelivery(ctx context.Context, attempt providerAttempt) (execution.DeliveryBinding, error) {
	var detached binding.BackendOperationRequestV1
	if err := encodeTo(attempt.request, &detached); err != nil {
		return execution.DeliveryBinding{}, err
	}
	bound, err := boundedCall(ctx, p, execution.Control, min(attempt.remaining(), p.supervision.Admission),
		func(context.Context) (execution.DeliveryBinding, error) { return p.distributed.Binding(detached) })
	if err != nil {
		return execution.DeliveryBinding{}, err
	}
	if bound.Reference.ControlBudget > p.supervision.Observation {
		return execution.DeliveryBinding{}, invalidCommand()
	}
	return bound, nil
}

func (p *runtimeOwner) dispatchProviderDelivery(ctx context.Context, pending providerDelivery, bound execution.DeliveryBinding) error {
	attempt := pending.attempt
	id := bound.Reference.OperationID
	p.deliveries.Store(id, pending)
	left := attempt.remaining()
	settlementContext := context.WithoutCancel(ctx)
	if left <= 0 {
		return p.expireProviderDelivery(settlementContext, pending)
	}
	if err := p.adapter.ArmDeadline(id, left, func() {
		if err := p.expireProviderDelivery(settlementContext, pending); err != nil {
			p.poisoned.Store(true)
		}
	}, func() { p.poisoned.Store(true) }); err != nil {
		return p.expireProviderDelivery(settlementContext, pending)
	}
	var detached binding.BackendOperationRequestV1
	if err := encodeTo(attempt.request, &detached); err != nil {
		return p.expireProviderDelivery(settlementContext, pending)
	}
	acknowledged, err := boundedCall(ctx, p, execution.Effect, min(attempt.remaining(), p.supervision.Admission),
		func(ctx context.Context) (string, error) { return p.distributed.Submit(ctx, detached) })
	if err != nil || acknowledged != bound.WorkflowID {
		return p.expireProviderDelivery(settlementContext, pending)
	}
	return nil
}

func (p *runtimeOwner) expireProviderDelivery(ctx context.Context, pending providerDelivery) error {
	p.mutation.Lock()
	defer p.mutation.Unlock()
	id, _ := pending.claim.Receipt().OperationId.Value()
	if _, active := p.deliveries.Load(id); !active {
		return nil
	}
	current, err := p.currentProviderClaim(ctx, pending.claim)
	if err != nil {
		return err
	}
	state, _ := current.Status().State.Value()
	if state == stateAccepted || state == stateRunning {
		data := provider.OperationData(current)
		if data.Invocation == nil {
			return fault.New(fault.EvidenceIntegrity, "runtime-invocation-lost", nil)
		}
		outcome := settlement{state: stateCancelled}
		if data.Invocation.Consumed {
			outcome = effectRefusal(stateIndeterminate, "backend-effect-unobservable", "The runtime could not establish the backend effect.")
		}
		baseline, snapshotErr := p.loadSnapshot(ctx)
		if snapshotErr != nil {
			return snapshotErr
		}
		if _, err := p.commit(ctx, baseline, current, outcome); err != nil {
			return err
		}
	}
	p.deliveries.Delete(id)
	return nil
}
