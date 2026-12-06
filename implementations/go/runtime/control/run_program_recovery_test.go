package control

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeRunResumesFromCommittedEvaluationBeforeWorkflow(t *testing.T) {
	owner, store, plan := plannerRuntimeSource(t, workflowTestSource)
	component := &workflowTestOrchestrator{Orchestrator: owner.target.components.Orchestrator, store: store, requireGrant: true}
	owner.target.components.Orchestrator = component
	actor := startupIdentity("operator")
	const execution = "workflow-after-evaluation-restart"
	for phase := range 4 {
		progress, err := owner.advancePlan(t.Context(), actor, plan, execution)
		if err != nil || progress.State != stateProgress || progress.Phase != phase+1 {
			t.Fatalf("phase %d yielded %+v: %v", phase, progress, err)
		}
	}
	if len(store.records) != 2 || len(component.steps) != 0 {
		t.Fatal("the run did not commit provisioning and evaluation before workflow dispatch")
	}
	if err := owner.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := reopenWorkflowFixture(t, owner, store)
	for phase := 4; phase < runPlanPhaseCount; phase++ {
		progress, err := reopened.advancePlan(t.Context(), actor, plan, execution)
		if err != nil || progress.State != stateProgress || progress.Phase != phase+1 {
			t.Fatalf("phase %d after restart yielded %+v: %v", phase, progress, err)
		}
	}
	if !slices.Equal(component.steps, []string{"execute", "finish"}) {
		t.Fatalf("workflow used the wrong resumed order: %v", component.steps)
	}
	revision, records, decisions := store.snapshot.Revision, len(store.records), len(store.decisions)
	progress, err := reopened.advancePlan(t.Context(), actor, plan, execution)
	if err != nil || progress.State != stateSucceeded || progress.Phase != runPlanPhaseCount ||
		store.snapshot.Revision != revision || len(store.records) != records || len(store.decisions) != decisions {
		t.Fatalf("terminal replay changed the run: %+v, %v", progress, err)
	}
}

type unavailableRunJournal struct {
	*startupStore

	cut string
	err error
}

func (store unavailableRunJournal) LoadRuntimeDecisions(ctx context.Context) ([]provider.RuntimeDecision, error) {
	if store.cut == "read" {
		return nil, store.err
	}
	return store.startupStore.LoadRuntimeDecisions(ctx)
}

func (store unavailableRunJournal) ClaimRuntimeDecision(ctx context.Context, decision provider.RuntimeDecision) (bool, error) {
	if decision.SchemaVersion() == store.cut {
		return false, store.err
	}
	return store.startupStore.ClaimRuntimeDecision(ctx, decision)
}

func TestRuntimeRunWaitsForJournalAdmissionBeforeProvisioning(t *testing.T) {
	for _, cut := range []string{"read", runProgramVersion, runPhaseVersion} {
		t.Run(cut, func(t *testing.T) {
			owner, store, plan := plannerRuntime(t)
			actor := startupIdentity("operator")
			const execution = "run-journal-unavailable"
			unavailable := errors.New("fixture run journal unavailable")
			baseline, decisions := store.snapshot, len(store.decisions)
			owner.store = unavailableRunJournal{store, cut, unavailable}
			if _, err := owner.advancePlan(t.Context(), actor, plan, execution); !errors.Is(err, unavailable) {
				t.Fatalf("journal failure yielded %v", err)
			}
			wantDecisions := decisions
			if cut == runPhaseVersion {
				wantDecisions++ // The program may be claimed before its first phase starts.
			}
			if !sameWire(store.snapshot, baseline) || len(store.records) != 0 || len(store.events) != 0 || len(store.decisions) != wantDecisions {
				t.Fatal("an unconfirmed phase changed the run")
			}
			owner.store = store
			progress, err := owner.advancePlan(t.Context(), actor, plan, execution)
			if err != nil || progress.State != stateProgress || progress.Phase != 1 ||
				len(store.records) != 1 || len(store.decisions) != decisions+3 || store.snapshot.Revision != baseline.Revision+1 {
				t.Fatalf("retry after the journal recovered yielded %+v: %v", progress, err)
			}
		})
	}
}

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
		{"missing ledger record", []provider.RuntimeDecision{nil}},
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

type refusingRunProvisioner struct {
	backend.Provisioner

	validations int
}

func (p *refusingRunProvisioner) Validate(context.Context, binding.ProvisioningPlanV1) ([]diagnostic.Diagnostic, error) {
	p.validations++
	return []diagnostic.Diagnostic{{
		Code: "fixture.missing-resource", Domain: "runtime", Address: "/runtime/provisioning",
		Message: "Provisioning resource unavailable.", Severity: "error",
	}}, nil
}

func TestRuntimeRunReplaysTerminalProvisioningRefusal(t *testing.T) {
	owner, store, plan := plannerRuntime(t)
	provisioner := &refusingRunProvisioner{Provisioner: owner.target.components.Provisioner}
	owner.target.components.Provisioner = provisioner
	before := store.snapshot
	actor := startupIdentity("operator")
	const execution = "refused-provisioning"
	first, err := owner.advancePlan(t.Context(), actor, plan, execution)
	if err != nil || first.State != stateFailed || first.Phase != 0 || len(first.OperationIDs) != 1 {
		t.Fatalf("run did not retain the failed provisioning receipt: %+v, %v", first, err)
	}
	decisions := len(store.decisions)
	replayed, err := owner.advancePlan(t.Context(), actor, plan, execution)
	if err != nil || !sameWire(replayed, first) || len(store.decisions) != decisions ||
		len(store.records) != 1 || provisioner.validations != 1 || !sameWire(store.snapshot, before) {
		t.Fatalf("terminal refusal was not replayed exactly: %+v, %v", replayed, err)
	}
}

func TestRuntimeRunRefusesInvalidExecutionIdentityAndPlan(t *testing.T) {
	owner, store, plan := plannerRuntime(t)
	actor := startupIdentity("operator")
	baseline := store.snapshot
	for _, row := range []struct {
		name      string
		execution string
		plan      planning.ExecutionPlan
		denied    bool
	}{
		{"empty execution", "", plan, false},
		{"missing plan", "valid-execution", nil, false},
		{"denied actor", "valid-execution", plan, true},
	} {
		t.Run(row.name, func(t *testing.T) {
			if row.denied {
				owner.authority = &admissionBoundaryAuthority{}
			}
			_, err := owner.advancePlan(t.Context(), actor, row.plan, row.execution)
			category, _ := fault.CategoryOf(err)
			expected := fault.InvalidInput
			if row.denied {
				expected = fault.Authorization
			}
			if category != expected || len(store.records) != 0 || len(store.decisions) != 0 || !sameWire(store.snapshot, baseline) {
				t.Fatalf("invalid run input reached the ledger: %v", err)
			}
		})
	}
}
