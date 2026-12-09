package control

import (
	"context"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type governedAcknowledgementLostStore struct {
	provider.AtomicStore

	commits int
}

func (store *governedAcknowledgementLostStore) CommitParticipantTransition(ctx context.Context, transition provider.Transition) (provider.SnapshotState, error) {
	snapshot, err := store.AtomicStore.CommitParticipantTransition(ctx, transition)
	if err != nil {
		return snapshot, err
	}
	store.commits++
	if store.commits == 1 {
		return provider.SnapshotState{}, errors.New("synthetic participant commit acknowledgement loss")
	}
	return snapshot, nil
}

func TestRuntimeGovernedDenialReplaysAfterLostCommitAcknowledgement(t *testing.T) {
	owner := governedProductionTestOwner(t)
	identity, request, resolver, component := prepareGovernedTestAction(t, owner, policyDeny, nil)
	store := &governedAcknowledgementLostStore{AtomicStore: owner.store}
	owner.store = store

	receipt, err := owner.Submit(t.Context(), identity, request)
	if err != nil {
		t.Fatal(err)
	}
	checkGovernedCut(t, component, receipt, policyDeny, stateFailed, 0, 2)
	committed, err := store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	records, err := store.LoadRecords(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	audit, err := store.ReadAudit(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := owner.Submit(t.Context(), identity, request)
	if err != nil || !sameCarrier(receipt, replayed) || resolver.calls != 1 || store.commits != 1 || component.calls != 0 {
		t.Fatalf("replay did not retain the single denial after acknowledgement loss: %v", err)
	}
	after, err := store.LoadSnapshotState(t.Context())
	if err != nil || !sameWire(after, committed) {
		t.Fatalf("replay changed the committed denial: %v", err)
	}
	checkRefusedGovernedLedger(t, store, records, audit)
}
