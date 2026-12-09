package control

import (
	"context"
	"errors"
	"maps"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeGovernedDenialPreservesPriorEvidenceAtCommitAndReadback(t *testing.T) {
	owner := governedProductionTestOwner(t)
	identity, request, _, backend := prepareGovernedTestAction(t, owner, policyDeny, nil)
	prior, err := owner.Submit(t.Context(), identity, request)
	if err != nil {
		t.Fatal(err)
	}
	checkGovernedCut(t, backend, prior, policyDeny, stateFailed, 0, 2)
	priorID, _ := prior.OperationId.Value()
	before, err := readGovernedRefusalEvidence(t.Context(), owner.store)
	if err != nil || len(before.audit) == 0 || before.records[priorID] == nil {
		t.Fatalf("the distinct prior denial did not leave operation and audit evidence: %v", err)
	}
	store := &governedCommitEvidenceStore{AtomicStore: owner.store}
	owner.store = store
	request.IdempotencyKey = "second-governed-refusal"
	receipt, err := owner.Submit(t.Context(), identity, request)
	if err != nil || store.observationErr != nil || store.commits != 1 || backend.calls != 0 {
		t.Fatalf("the second denial did not produce one observed commit without a backend call: %v, %v", err, store.observationErr)
	}
	readback, err := readGovernedRefusalEvidence(t.Context(), owner.store)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	for _, point := range []struct {
		name     string
		evidence governedRefusalEvidence
	}{{"publication", store.published}, {"readback", readback}} {
		t.Run(point.name, func(t *testing.T) {
			checkGovernedRefusalEvidence(t, before, point.evidence, priorID, id)
		})
	}
}

type governedRefusalEvidence struct {
	records map[string]provider.OperationRecord
	audit   []provider.AuditEvent
}

func readGovernedRefusalEvidence(ctx context.Context, store provider.AtomicStore) (governedRefusalEvidence, error) {
	records, err := store.LoadRecords(ctx)
	if err != nil {
		return governedRefusalEvidence{}, err
	}
	audit, err := store.ReadAudit(ctx)
	return governedRefusalEvidence{records: records, audit: audit}, err
}

type governedCommitEvidenceStore struct {
	provider.AtomicStore

	published      governedRefusalEvidence
	observationErr error
	commits        int
}

func (s *governedCommitEvidenceStore) CommitParticipantTransition(ctx context.Context, transition provider.Transition) (provider.SnapshotState, error) {
	snapshot, err := s.AtomicStore.CommitParticipantTransition(ctx, transition)
	if err == nil {
		s.commits++
		s.published, s.observationErr = readGovernedRefusalEvidence(ctx, s.AtomicStore)
	}
	return snapshot, err
}

func checkGovernedRefusalEvidence(t *testing.T, before, after governedRefusalEvidence, priorID, newID string) {
	t.Helper()
	record := after.records[newID]
	if priorID == newID || record == nil || len(after.audit) != len(before.audit)+1 {
		t.Fatal("the second denial did not append its own operation and audit evidence")
	}
	state, _ := record.Status().State.Value()
	if state != stateFailed || provider.OperationData(record).ParticipantResult != nil {
		t.Fatal("the second denial did not retain a failed operation without a payload")
	}
	if failure := governedRefusalPrefixFailure(before, after); failure != "" {
		t.Fatalf("the second denial lost earlier evidence: %s", failure)
	}
	withoutRecord := governedRefusalEvidence{records: maps.Clone(after.records), audit: after.audit}
	delete(withoutRecord.records, priorID)
	if failure := governedRefusalPrefixFailure(before, withoutRecord); failure != "operation-records-not-preserved" {
		t.Fatalf("a missing prior operation was not detected: %q", failure)
	}
	withoutAudit := governedRefusalEvidence{records: after.records, audit: after.audit[len(before.audit):]}
	if failure := governedRefusalPrefixFailure(before, withoutAudit); failure != "audit-prefix-changed" {
		t.Fatalf("a missing prior audit prefix was not detected: %q", failure)
	}
}

func governedRefusalPrefixFailure(before, after governedRefusalEvidence) string {
	for id, record := range before.records {
		if !provider.RecordsEqual(record, after.records[id]) {
			return "operation-records-not-preserved"
		}
	}
	if len(after.audit) < len(before.audit) || !sameWire(before.audit, after.audit[:len(before.audit)]) {
		return "audit-prefix-changed"
	}
	return ""
}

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
