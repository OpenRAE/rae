package control

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type unavailableControlEffectStore struct {
	*startupStore

	stage string
	cause error
}

//nolint:ireturn // Only an exact retained record can satisfy the store protocol.
func (s unavailableControlEffectStore) FindByIdempotency(ctx context.Context, key string, scope *provider.OperationAdmissionContext) (provider.OperationRecord, error) {
	if s.stage == "read claim" && strings.HasPrefix(key, controlEffectPrefix) ||
		s.stage == "read world" && scope.OperationKind == orchestrationDomain {
		return nil, s.cause
	}
	return s.startupStore.FindByIdempotency(ctx, key, scope)
}

//nolint:ireturn // Only a sealed store record can satisfy claim admission.
func (s unavailableControlEffectStore) ClaimRecord(ctx context.Context, candidate provider.OperationRecord, options provider.ClaimOptions) (provider.OperationRecord, error) {
	if s.stage == "claim effect" && strings.HasPrefix(candidate.ClaimIdentity().IdempotencyKey, controlEffectPrefix) {
		return nil, s.cause
	}
	return s.startupStore.ClaimRecord(ctx, candidate, options)
}

func TestRuntimeControlEffectWaitsForItsStoreBeforeCallingTheWorldOwner(t *testing.T) {
	owner, store, plan := plannerRuntimeSource(t, releaseFixtureSource)
	fixture, command := prepareReleaseFixture(t, owner, plan)
	installReleaseFixture(t, owner, store, fixture)
	const participant = "participants.student"
	actor := policyTestIdentity{startupIdentity("teacher"), participant, "teacher"}
	evaluation, pending := worldEffectFixture(t, owner, store, actor, command)
	before := store.snapshot.Revision
	for _, stage := range []string{"read claim", "claim effect", "read world"} {
		t.Run(stage, func(t *testing.T) {
			outage := errors.New("effect store unavailable")
			owner.store = unavailableControlEffectStore{store, stage, outage}
			defer func() { owner.store = store }()
			outcome, err := owner.dispatchPendingControlEffect(t.Context(), participant, evaluation, pending, nil)
			if !errors.Is(err, outage) || outcome.ReceiptRef != "" || fixture.admitted != 0 || store.snapshot.Revision != before {
				t.Fatalf("effect advanced without a valid store response: %q, %v", outcome.Disposition, err)
			}
		})
	}
	outcome, err := owner.dispatchPendingControlEffect(t.Context(), participant, evaluation, pending, nil)
	if err != nil || outcome.Disposition != controlEffectApplied || fixture.admitted != 1 {
		t.Fatalf("retry after storage recovery did not apply once: %q, %v", outcome.Disposition, err)
	}
}
