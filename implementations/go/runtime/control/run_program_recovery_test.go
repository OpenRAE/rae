package control

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/processor/planning"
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
	checkRetainedRunProgramAuthority(t, reopened, store, plan, execution)
}

func checkRetainedRunProgramAuthority(t *testing.T, owner *runtimeOwner, store *startupStore, plan planning.ExecutionPlan, execution string) {
	t.Helper()
	before := len(store.decisions)
	if _, err := owner.advancePlan(t.Context(), startupIdentity("other"), plan, execution); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("a different actor adopted the retained run program: %v", err)
	}
	if _, err := owner.advancePlan(t.Context(), startupIdentity("operator"), plan, "new-execution"); !errors.Is(err, provider.ErrStaleBaseSnapshot) {
		t.Fatalf("a new run execution used a superseded baseline: %v", err)
	}
	if len(store.decisions) != before || len(store.records) != 1 || store.snapshot.Revision != 13 {
		t.Fatal("refused run programs changed the journal or snapshot")
	}
}

func TestRuntimeRunRejectsAnInconsistentPhaseJournal(t *testing.T) {
	owner, store, plan := plannerRuntime(t)
	actor := startupIdentity("operator")
	const execution = "resume-invalid-journal"
	program, err := owner.bindPlanProgram(t.Context(), actor, plan, execution)
	if err != nil {
		t.Fatal(err)
	}
	phaseDecision := func(phase int, state string, operations []string) provider.RuntimeDecision {
		t.Helper()
		decision, err := runtimeDecisionFrom(runPhaseRow{
			SchemaVersion: runPhaseVersion, RunScope: owner.scope, ExecutionID: execution, Phase: phase,
			State: state, OperationIDs: operations,
		})
		if err != nil {
			t.Fatal(err)
		}
		return decision
	}
	start := phaseDecision(0, runPhaseStarted, nil)
	success := phaseDecision(0, stateSucceeded, nil)
	failed := phaseDecision(0, stateFailed, nil)
	next := phaseDecision(1, runPhaseStarted, nil)
	outside := phaseDecision(runPlanPhaseCount, runPhaseStarted, nil)
	claimedOperation := phaseDecision(0, runPhaseStarted, []string{"foreign-operation"})
	initialRevision := store.snapshot.Revision
	for _, row := range []struct {
		name string
		rows []provider.RuntimeDecision
	}{
		{"missing program", []provider.RuntimeDecision{start}},
		{"duplicate program", []provider.RuntimeDecision{program.record, program.record}},
		{"missing start", []provider.RuntimeDecision{program.record, success}},
		{"skipped phase", []provider.RuntimeDecision{program.record, next}},
		{"unsettled predecessor", []provider.RuntimeDecision{program.record, start, next}},
		{"failed predecessor", []provider.RuntimeDecision{program.record, start, failed, next}},
		{"duplicate start", []provider.RuntimeDecision{program.record, start, start}},
		{"inconsistent terminal", []provider.RuntimeDecision{program.record, start, success, failed}},
		{"phase outside program", []provider.RuntimeDecision{program.record, outside}},
		{"start carries an operation", []provider.RuntimeDecision{program.record, claimedOperation}},
	} {
		t.Run(row.name, func(t *testing.T) {
			store.decisions = row.rows
			_, err := owner.advancePlan(t.Context(), actor, plan, execution)
			if !errors.Is(err, provider.ErrConflict) || len(store.records) != 0 ||
				len(store.decisions) != len(row.rows) || store.snapshot.Revision != initialRevision {
				t.Fatalf("inconsistent run journal changed the run or returned the wrong error: %v", err)
			}
		})
	}
}
