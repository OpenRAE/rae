package control

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type controlChangeStore struct {
	provider.AtomicStore

	changes []provider.OperationChanges
	cursors []uint64
}

func (s *controlChangeStore) LoadRecords(context.Context) (map[string]provider.OperationRecord, error) {
	return nil, errors.New("participant effect drain called LoadRecords")
}

func (s *controlChangeStore) LoadOperationChanges(_ context.Context, after *uint64) (provider.OperationChanges, error) {
	if len(s.changes) == 0 {
		return provider.OperationChanges{}, errors.New("unexpected operation change read")
	}
	if after != nil {
		s.cursors = append(s.cursors, *after)
	}
	change := s.changes[0]
	s.changes = s.changes[1:]
	return change, nil
}

func TestRuntimeControlDrainUsesOperationChangesOnReplay(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant = "participants.student"
	actor := policyTestIdentity{startupIdentity("teacher"), participant, "teacher"}
	installContinuationSource(t, owner, store, actor, true)
	first, err := owner.DispatchParticipantControlEffects(t.Context(), actor, participant)
	if err != nil || len(first) != 1 {
		t.Fatalf("initial drain returned %v, %v", first, err)
	}
	read := &controlChangeStore{AtomicStore: store, changes: []provider.OperationChanges{
		{Cursor: 4, Reset: true, Records: maps.Clone(store.records)},
		{Cursor: 4}, {Cursor: 4}, {Cursor: 4},
	}}
	owner.store = read
	defer func() { owner.store = store }()
	for range 2 {
		outcomes, err := owner.DispatchParticipantControlEffects(t.Context(), actor, participant)
		if err != nil || !sameWire(outcomes, first) {
			t.Fatalf("drain did not replay the retained result: %v, %v", outcomes, err)
		}
	}
	if !slices.Equal(read.cursors, []uint64{4, 4, 4}) {
		t.Fatalf("drain did not resume the confirmed cursor: %v", read.cursors)
	}
}

func TestRuntimeControlDrainReadsAProductionOperationJournal(t *testing.T) {
	fixtureOwner, fixture := emptyOwner(t)
	const participant = "participants.student"
	actor := policyTestIdentity{startupIdentity("teacher"), participant, "teacher"}
	_, source := installContinuationSource(t, fixtureOwner, fixture, actor, true)
	ledger, lease := newLocalControlStore(t)
	owner := openProductionControl(t, ledger, lease)
	owner.participantControl = fixtureOwner.participantControl
	seedProductionControlHistory(t, ledger, fixture.snapshot, fixture.records[source.Commit.Receipt.Reference])
	reader, ok := ledger.(provider.OperationChangeReader)
	if !ok {
		t.Fatal("production store has no operation change reader")
	}
	reads := &effectChangeOnlyStore{AtomicStore: ledger, OperationChangeReader: reader}
	owner.store = reads
	defer func() { owner.store = ledger }()
	first, err := owner.DispatchParticipantControlEffects(t.Context(), actor, participant)
	if err != nil || len(first) != 1 || first[0].Disposition != policyUnsupported {
		t.Fatalf("initial continuation drain returned %v, %v", first, err)
	}
	snapshot, err := ledger.LoadSnapshotState(t.Context())
	if err != nil || snapshot.Revision != fixture.snapshot.Revision+1 {
		t.Fatalf("continuation did not commit to the production store: revision %d, %v", snapshot.Revision, err)
	}
	checkProductionControlReplayCut(t, ledger, snapshot.Revision, actor.ActorRef())
	settleProductionDrainEffect(t, owner, snapshot, participant)
	checkProductionSettledDrain(t, owner, reads, ledger, actor, participant)
}

func settleProductionDrainEffect(t *testing.T, owner *runtimeOwner, snapshot provider.SnapshotState, participant string) {
	t.Helper()
	histories, _ := snapshot.Snapshot.ParticipantControlEvaluationHistory.Value()
	records, err := owner.loadControlOperationRecords(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	evaluations, _, err := owner.readVerifiedControlHistory(t.Context(), participant, histories[participant], records)
	if err != nil || len(evaluations) != 2 {
		t.Fatalf("load the committed continuation: %v", err)
	}
	continuation := evaluations[1]
	requests, err := orderedControlEffects(controlEvaluationRequests(continuation))
	if err != nil || len(requests) != 1 {
		t.Fatalf("load the continuation's admitted effect: %v", err)
	}
	claim, fresh, err := owner.claimControlEffect(t.Context(), continuation.origin, requests[0], nil)
	if err != nil || !fresh {
		t.Fatalf("record the effect claim: %v", err)
	}
	claimID, _ := claim.Receipt().OperationId.Value()
	outcome, err := owner.controlEffectRealization(requests[0], controlEffectApplied, claimID)
	if err != nil {
		t.Fatal(err)
	}
	if err = owner.retainControlEffectOutcome(t.Context(), participant, continuation, claim, outcome); err != nil {
		t.Fatalf("commit the effect result: %v", err)
	}
}

func checkProductionSettledDrain(t *testing.T, owner *runtimeOwner, reads *effectChangeOnlyStore, ledger provider.AtomicStore,
	actor Identity, participant string) {
	t.Helper()
	snapshot, err := ledger.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	first, err := owner.DispatchParticipantControlEffects(t.Context(), actor, participant)
	if err != nil || len(first) != 1 || first[0].Disposition != controlEffectApplied {
		t.Fatalf("drain did not read the settled effect: %v, %v", first, err)
	}
	reads.rejectSnapshot = true
	replay, err := owner.DispatchParticipantControlEffects(t.Context(), actor, participant)
	if err != nil || !sameWire(replay, first) {
		t.Fatalf("production replay returned %v, %v", replay, err)
	}
	denied, denyErr := owner.DispatchParticipantControlEffects(t.Context(), startupIdentity("operator"), participant)
	if category, _ := fault.CategoryOf(denyErr); len(denied) != 0 || category != fault.Authorization {
		t.Fatalf("an unauthorized caller read cached effects: %v, %v", denied, denyErr)
	}
	checkNewCutRequiresDrainVerification(t, owner, reads, ledger, snapshot, actor, participant, first)
}

func checkNewCutRequiresDrainVerification(t *testing.T, owner *runtimeOwner, reads *effectChangeOnlyStore, ledger provider.AtomicStore,
	snapshot provider.SnapshotState, actor Identity, participant string, first []EffectRealization) {
	t.Helper()
	if _, saveErr := ledger.SaveSnapshot(t.Context(), snapshot.Snapshot, snapshot.Revision); saveErr != nil {
		t.Fatalf("advance the snapshot without writing another operation: %v", saveErr)
	}
	if _, readErr := owner.DispatchParticipantControlEffects(t.Context(), actor, participant); !errors.Is(readErr, errDrainSnapshotRead) {
		t.Fatalf("the old result was reused after a snapshot-only write: %v", readErr)
	}
	reads.rejectSnapshot = false
	replay, err := owner.DispatchParticipantControlEffects(t.Context(), actor, participant)
	if err != nil || !sameWire(replay, first) {
		t.Fatalf("drain could not verify the new cut: %v, %v", replay, err)
	}
	claim, err := owner.bindClaim(actor, participantControlKind, "another-control", requestCommitment{valueFree: controlWitnessDigest})
	if err != nil {
		t.Fatal(err)
	}
	claim.domain = participantDomain
	record, err := owner.newClaim(claim, stateRunning)
	if err != nil {
		t.Fatal(err)
	}
	if err = ledger.SaveRecord(t.Context(), record); err != nil {
		t.Fatal(err)
	}
	reads.rejectSnapshot = true
	if _, readErr := owner.DispatchParticipantControlEffects(t.Context(), actor, participant); !errors.Is(readErr, errDrainSnapshotRead) {
		t.Fatalf("the old result was reused after an operation-only write: %v", readErr)
	}
}

func checkProductionControlReplayCut(t *testing.T, ledger provider.AtomicStore, revision int64, actor string) {
	t.Helper()
	current, err := ledger.LoadSnapshotState(t.Context())
	if err != nil || current.Revision != revision {
		t.Fatalf("replay changed the committed revision: %d, %v", current.Revision, err)
	}
	events, err := ledger.ReadAudit(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.Action == auditControlRealization && event.Identity == actor && event.Details["control_selection_id"] == "selection-1" &&
			event.Details["control_evaluation_id"] != nil && event.Details["control_disposition"] != nil {
			return
		}
	}
	t.Fatal("the committed realization did not record its evaluation, selection, and disposition")
}

type effectChangeOnlyStore struct {
	provider.AtomicStore
	provider.OperationChangeReader

	rejectSnapshot bool
}

var errDrainSnapshotRead = errors.New("drain requested a complete snapshot")

func (s *effectChangeOnlyStore) LoadSnapshotState(ctx context.Context) (provider.SnapshotState, error) {
	if s.rejectSnapshot {
		return provider.SnapshotState{}, errDrainSnapshotRead
	}
	return s.AtomicStore.LoadSnapshotState(ctx)
}

func (*effectChangeOnlyStore) LoadRecords(context.Context) (map[string]provider.OperationRecord, error) {
	return nil, errors.New("drain requested a complete ledger scan")
}

func seedProductionControlHistory(t *testing.T, ledger provider.AtomicStore, state provider.SnapshotState, records ...provider.OperationRecord) {
	t.Helper()
	byRevision := make(map[int64][]provider.OperationRecord)
	for _, record := range records {
		revision := state.Revision
		if inject := provider.OperationData(record).Inject; inject != nil {
			raw, _ := inject.StoreRevision.Value()
			pinned, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || pinned < 0 || pinned > state.Revision {
				t.Fatalf("seed inject at revision %s: %v", raw, err)
			}
			revision = pinned
		}
		byRevision[revision] = append(byRevision[revision], record)
	}
	for revision := int64(0); revision <= state.Revision; revision++ {
		for _, record := range byRevision[revision] {
			seedProductionControlRecord(t, ledger, provider.SnapshotState{Revision: revision, Snapshot: state.Snapshot}, record)
		}
		if revision == state.Revision {
			break
		}
		if _, err := ledger.SaveSnapshot(t.Context(), state.Snapshot, revision); err != nil {
			t.Fatal(err)
		}
	}
}

func seedProductionControlRecord(t *testing.T, ledger provider.AtomicStore, state provider.SnapshotState, parent provider.OperationRecord) {
	t.Helper()
	data := provider.OperationData(parent)
	data.ResultHistoryHeads = nil
	data.InjectOutcome, data.InjectEvidence = nil, nil
	if err := setField(&data.Status.State, stateRunning); err != nil {
		t.Fatal(err)
	}
	claim, err := provider.NewOperationRecord(data)
	if err != nil {
		t.Fatalf("reconstruct claim %s: %v", data.IdempotencyKey, err)
	}
	if err := ledger.SaveRecord(t.Context(), claim); err != nil {
		t.Fatalf("record claim %s: %v", data.IdempotencyKey, err)
	}
	commit := provider.TerminalCommit{Record: parent, Snapshot: state.Snapshot, Mode: provider.OperationOnly, ExpectedRevision: state.Revision}
	if _, err := ledger.CommitTerminalOperation(t.Context(), commit); err != nil {
		t.Fatalf("seed terminal record %s: %v", data.IdempotencyKey, err)
	}
}

func TestRuntimeControlOperationChangesRejectAnInvalidCut(t *testing.T) {
	owner, store := emptyOwner(t)
	_, source := installContinuationSource(t, owner, store,
		policyTestIdentity{startupIdentity("teacher"), "participants.student", "teacher"}, true)
	const cursor = 4
	id := source.Commit.Receipt.Reference
	record := store.records[id]
	reader := &controlChangeStore{AtomicStore: store, changes: []provider.OperationChanges{
		{Cursor: cursor, Reset: true, Records: store.records},
		{Cursor: cursor + 1, Records: map[string]provider.OperationRecord{"alias": record}},
		{Cursor: cursor + 1, Reset: true, Records: store.records},
		{Cursor: cursor, Records: nil},
	}}
	owner.store = reader
	defer func() { owner.store = store }()
	checkControlOperationCut(t, owner, id, record)
	assertInvalidOperationCut(t, owner)
	checkControlOperationCut(t, owner, id, record)
	assertInvalidOperationCut(t, owner)
	if !slices.Equal(reader.cursors, []uint64{cursor, cursor + 1}) {
		t.Fatalf("invalid cursor was reused for the next refresh: %v", reader.cursors)
	}
}

func checkControlOperationCut(t *testing.T, owner *runtimeOwner, id string, record provider.OperationRecord) {
	t.Helper()
	records, err := owner.loadControlOperationRecords(t.Context())
	if err != nil || len(records) != 1 || !provider.RecordsEqual(records[id], record) {
		t.Fatalf("control operation cut lost the retained record: %v", err)
	}
}

func assertInvalidOperationCut(t *testing.T, owner *runtimeOwner) {
	t.Helper()
	records, err := owner.loadControlOperationRecords(t.Context())
	if category, _ := fault.CategoryOf(err); category != fault.EvidenceIntegrity || len(records) != 0 {
		t.Fatalf("invalid operation change cut was returned: %v, %v", records, err)
	}
}
