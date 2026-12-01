package control

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type unavailableRunPhaseJournal struct {
	*startupStore

	err error
}

func (store unavailableRunPhaseJournal) ClaimRuntimeDecision(ctx context.Context, decision provider.RuntimeDecision) (bool, error) {
	if decision.SchemaVersion() == runPhaseVersion {
		var phase runPhaseRow
		if err := json.Unmarshal(decision.JSON(), &phase); err != nil {
			return false, err
		}
		if phase.State != runPhaseStarted {
			return false, store.err
		}
	}
	return store.startupStore.ClaimRuntimeDecision(ctx, decision)
}

func TestRuntimeRunRecoversPhaseProgressFromItsCommittedReceipt(t *testing.T) {
	owner, store, plan := plannerRuntime(t)
	unavailable := errors.New("fixture phase journal unavailable")
	owner.store = unavailableRunPhaseJournal{store, unavailable}
	actor := startupIdentity("operator")
	const execution = "resume-after-provisioning"
	if _, err := owner.advancePlan(t.Context(), actor, plan, execution); !errors.Is(err, unavailable) {
		t.Fatalf("run did not reach its interrupted phase journal write: %v", err)
	}
	if len(store.records) != 1 || store.snapshot.Revision != 13 {
		t.Fatalf("provisioning did not commit once before interruption: %d records at revision %d", len(store.records), store.snapshot.Revision)
	}
	var operationID string
	for id, record := range store.records {
		state, _ := record.Status().State.Value()
		if state != stateSucceeded {
			t.Fatalf("provisioning settled as %q", state)
		}
		operationID = id
	}
	if err := owner.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := reopenWorkflowFixture(t, owner, store)
	progress, err := reopened.advancePlan(t.Context(), actor, plan, execution)
	if err != nil || progress.State != stateProgress || progress.Phase != 1 || len(progress.OperationIDs) != 1 ||
		progress.OperationIDs[0] != operationID || len(store.records) != 1 || store.snapshot.Revision != 13 {
		t.Fatalf("reopened run did not advance with the retained receipt: %+v, %v", progress, err)
	}
}
