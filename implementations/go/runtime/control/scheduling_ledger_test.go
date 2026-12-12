package control

import (
	"context"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// memoryLedger runs a scheduler pass without a store. It records the
// claimed and settled cuts so tests can observe the native boundary.
type memoryLedger struct {
	owner   *runtimeOwner
	current binding.RuntimeSnapshotV1
	claims  int
	settled []*runtimecontract.ApplyResult
	stale   func(binding.RuntimeSnapshotV1) binding.RuntimeSnapshotV1
	batches [][]string
}

func (l *memoryLedger) claimBatch(_ context.Context, requests []runtimecontract.ParticipantActionRequest, reserved binding.RuntimeSnapshotV1) error {
	l.claims += len(requests)
	l.current = reserved
	return nil
}

func (l *memoryLedger) settleBatch(_ context.Context, settled runtimecontract.ApplyResult, states []string) error {
	l.batches = append(l.batches, states)
	l.current = settled.Snapshot
	return nil
}

func (l *memoryLedger) dispatches() []provider.OperationRecord { return nil }

//nolint:ireturn // The operation record type is sealed.
func (l *memoryLedger) passClaim() provider.OperationRecord { return nil }

func (l *memoryLedger) release(ctx context.Context, policy scheduledPolicy, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return l.owner.releaseSchedulingPolicy(ctx, policy, snapshot)
}

func (l *memoryLedger) claim(_ context.Context, _ runtimecontract.ParticipantActionRequest, reserved binding.RuntimeSnapshotV1) error {
	l.claims++
	l.current = reserved
	return nil
}

func (l *memoryLedger) authoritative(context.Context) (binding.RuntimeSnapshotV1, error) {
	if l.stale != nil {
		return l.stale(l.current), nil
	}
	return l.current, nil
}

func (l *memoryLedger) settle(_ context.Context, settled *runtimecontract.ApplyResult) error {
	l.settled = append(l.settled, settled)
	if settled != nil {
		l.current = settled.Snapshot
	}
	return nil
}
