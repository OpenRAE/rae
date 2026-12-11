package control

import (
	"context"
	"errors"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func (p *runtimeOwner) finishControlWorldDelivery(ctx context.Context, identity controlEffectIdentity, claim provider.OperationRecord,
	worldID string, application binding.ParticipantInjectApplicationV1) (string, string, error) {
	key := controlEffectOwnerPrefix + identity.parent + ":delivery"
	if err := setField(&application.WorldOperationId, worldID); err != nil {
		return "", "", err
	}
	if err := setField(&application.RequestKey, key); err != nil {
		return "", "", err
	}
	retained, err := p.loadControlEffectOwner(ctx, claim, participantCrossingKind, key)
	if err != nil {
		return "", "", err
	}
	if retained != nil {
		return p.verifyControlWorldDelivery(ctx, identity, retained, application)
	}
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return "", "", err
	}
	if revisionErr := setField(&application.ExpectedSnapshotRevision, baseline.Revision); revisionErr != nil {
		return "", "", revisionErr
	}
	_, submission := p.DeliverParticipantInject(ctx, identity, application)
	retained, err = p.loadControlEffectOwner(ctx, claim, participantCrossingKind, key)
	if err != nil {
		return "", "", err
	}
	if retained != nil {
		return p.verifyControlWorldDelivery(ctx, identity, retained, application)
	}
	if errors.Is(submission, provider.ErrStaleBaseSnapshot) {
		return stateIndeterminate, "", nil
	}
	return controlEffectSubmissionRefusal(submission), "", nil
}

func (p *runtimeOwner) verifyControlWorldDelivery(ctx context.Context, identity controlEffectIdentity, record provider.OperationRecord,
	application binding.ParticipantInjectApplicationV1) (string, string, error) {
	id, _ := record.Receipt().OperationId.Value()
	state, _ := record.Status().State.Value()
	if state != stateSucceeded {
		return controlEffectDisposition(string(state)), id, nil
	}
	view, err := p.InjectDelivery(ctx, identity, id)
	if err != nil {
		return "", "", err
	}
	if view == nil {
		return stateIndeterminate, id, nil
	}
	observed, _ := view.Application.Value()
	expectedRevision, _ := observed.ExpectedSnapshotRevision.Value()
	if err := setField(&application.ExpectedSnapshotRevision, expectedRevision); err != nil {
		return "", "", err
	}
	var bound binding.ParticipantInjectApplicationV1
	if err := encodeTo(observed, &bound); err != nil || !sameWire(application, bound) {
		return "", "", provider.ErrConflict
	}
	return controlEffectApplied, id, nil
}
