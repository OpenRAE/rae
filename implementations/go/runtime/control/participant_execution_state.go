package control

import (
	"context"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/address"
	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const executionStateRead = "get_participant_execution_state"

// ParticipantExecutionState reads one execution service at the committed cut.
// An absent backend readback, an unknown scope and an invalid scope are not
// found. The backend readback must equal the committed service state.
func (p *runtimeOwner) ParticipantExecutionState(ctx context.Context, identity Identity, scope string) (binding.ParticipantExecutionServiceStateV1, int64, error) {
	state, revision, err := p.participantExecutionState(ctx, identity, scope)
	return state, revision, valueFreeError(err)
}

func (p *runtimeOwner) participantExecutionState(ctx context.Context, identity Identity, scope string) (binding.ParticipantExecutionServiceStateV1, int64, error) {
	var none binding.ParticipantExecutionServiceStateV1
	if err := p.authorize(ctx, identity, executionStateRead); err != nil {
		return none, 0, err
	}
	notFound := fault.New(fault.NotFound, "runtime-participant-execution-not-found", nil)
	component, ok := p.target.components.Participant.(backend.ControlledAutonomousParticipantRuntime)
	if !ok || !componentPresent(component) || !address.Valid(scope) {
		return none, 0, notFound
	}
	cut, err := p.loadSnapshot(ctx)
	if err != nil {
		return none, 0, err
	}
	services, _ := cut.Snapshot.ParticipantExecutionServices.Value()
	stored, found := services[scope]
	if !found {
		return none, 0, notFound
	}
	detached, err := isolatedSnapshot(cut.Snapshot)
	if err != nil {
		return none, 0, err
	}
	readback, err := boundedCall(ctx, p, execution.Control, p.supervision.Observation, func(ctx context.Context) (binding.ParticipantExecutionServiceStateV1, error) {
		return component.ExecutionState(ctx, scope, detached)
	})
	if category, _ := fault.CategoryOf(err); category == fault.Operational || category == fault.Authorization {
		return none, 0, err
	}
	if err != nil || !sameCarrier(binding.ParticipantExecutionServiceStateV1(stored), readback) {
		return none, 0, executionEvidenceMismatch()
	}
	event := provider.AuditEvent{Timestamp: referenceTimestamp(clock.Read(p.clock)), Action: executionStateRead,
		Identity: identity.ActorRef(), Target: p.targetRef(), Allowed: true}
	if _, err = storeCall(ctx, p, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, p.store.AppendAudit(ctx, event)
	}); err != nil {
		return none, 0, err
	}
	return readback, cut.Revision, nil
}
