package control

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeAdmissionStopFencesInFlightParticipantEvaluation(t *testing.T) {
	owner := governedProductionTestOwner(t)
	identity, request, _, component := prepareGovernedTestAction(t, owner, "", nil)
	owner.supervision.Admission = 10 * time.Second
	resolver := installLiveAdviceFixture(t, owner, liveAdviceOptions{retainMonitorResult: true})
	release := sync.OnceFunc(func() { close(resolver.release) })
	defer release()

	type submission struct {
		receipt binding.OperationReceiptV1
		err     error
	}
	done := make(chan submission, 1)
	go func() {
		receipt, err := owner.Submit(t.Context(), identity, request)
		done <- submission{receipt, err}
	}()
	select {
	case <-resolver.entered:
	case result := <-done:
		t.Fatalf("submission ended before the provider entered: %v", result.err)
	case <-time.After(5 * time.Second):
		t.Fatal("participant provider did not enter")
	}
	store := owner.store
	before, err := store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	records, err := store.LoadRecords(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if stopErr := owner.StopAdmission(t.Context(), identity); stopErr != nil {
		t.Fatal(stopErr)
	}
	audit, err := store.ReadAudit(t.Context())
	if err != nil || len(audit) == 0 || audit[len(audit)-1].Action != "stop_effect_admission" {
		t.Fatalf("public admission stop was not recorded: %v", err)
	}
	release()
	select {
	case result := <-done:
		if !errors.Is(result.err, provider.ErrAdmissionStopped) || result.receipt.OperationId.Present() {
			t.Fatalf("late result was not rejected by the admission stop: %v", result.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("participant submission did not settle after the provider returned")
	}
	after, err := store.LoadSnapshotState(t.Context())
	if err != nil || !sameWire(after, before) || component.calls != 0 {
		t.Fatalf("late result changed the committed snapshot or dispatched the backend: %v", err)
	}
	checkRefusedGovernedLedger(t, store, records, audit)
}
