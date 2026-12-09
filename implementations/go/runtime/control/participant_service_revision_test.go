package control

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type advancingParticipantReadStore struct{ *startupStore }

func (s advancingParticipantReadStore) LoadRecords(ctx context.Context) (map[string]provider.OperationRecord, error) {
	records, err := s.startupStore.LoadRecords(ctx)
	s.snapshot.Revision++
	return records, err
}

func TestParticipantStatusReadsOnlyOpenOperationsFromOneRevision(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant = "participants.blue.rl"
	actor := policyTestIdentity{startupIdentity("operator"), participant, "controller"}
	initializeParticipantProjectionEpisode(t, owner, actor, participant, "ep-blue-002")
	active := retainOpenParticipantStatusOperation(t, owner, store, actor, participant, "active-here")
	retainOpenParticipantStatusOperation(t, owner, store, actor, "participants.other", "active-there")
	service, err := ParticipantServiceFor(owner, nil)
	if err != nil {
		t.Fatal(err)
	}
	status, revision, err := service.ReadStatus(t.Context(), actor, participant, ParticipantViewScope{})
	if err != nil || status == nil || revision != store.snapshot.Revision {
		t.Fatalf("read stable participant status: %v", err)
	}
	open, _ := status.OpenOperationRefs.Value()
	if !slices.Equal(open, []string{active}) {
		t.Fatalf("status returned operation references from a different owner or state: %v", open)
	}
	owner.store = advancingParticipantReadStore{store}
	status, _, err = service.ReadStatus(t.Context(), actor, participant, ParticipantViewScope{})
	if !errors.Is(err, provider.ErrStaleBaseSnapshot) || status != nil {
		t.Fatalf("read returned an inconsistent status after concurrent publication: %v", err)
	}
}

func retainOpenParticipantStatusOperation(t *testing.T, owner *runtimeOwner, store *startupStore, actor Identity, participant, key string) string {
	t.Helper()
	candidate, err := owner.controlCandidate(actor, participant, nil, nil, key, store.snapshot)
	if err != nil {
		t.Fatal(err)
	}
	data := provider.OperationData(candidate)
	if stateErr := setField(&data.Status.State, stateRunning); stateErr != nil {
		t.Fatal(stateErr)
	}
	if addressErr := setField(&data.Status.ChangedAddresses, []string{participant}); addressErr != nil {
		t.Fatal(addressErr)
	}
	record, err := provider.NewOperationRecord(data)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := record.Receipt().OperationId.Value()
	store.records[id] = record
	return id
}
