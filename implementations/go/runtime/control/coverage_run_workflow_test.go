package control

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type runUnavailableRecordsStore struct {
	*startupStore

	failure error
}

func (store runUnavailableRecordsStore) LoadRecords(context.Context) (map[string]provider.OperationRecord, error) {
	return nil, store.failure
}

type runUnavailableStopStore struct {
	*startupStore

	failure error
}

func (store runUnavailableStopStore) EffectAdmissionStopped(context.Context) (bool, error) {
	return false, store.failure
}

func TestRuntimeWorkflowResumeRequiresFreshLedgerAndAdmission(t *testing.T) {
	owner, store := emptyOwner(t)
	fixture := pendingStore(t, stateRunning)
	installInterruptedWorkflow(t, fixture)
	driver := workflowDriver{owner: owner, root: fixture.records[interruptedID]}
	notRetained := provider.ErrConflict
	outage := errors.New("retained workflow ledger unavailable")
	for _, row := range []struct {
		name      string
		store     provider.AtomicStore
		admission bool
		want      error
	}{
		{"stop state unavailable", runUnavailableStopStore{store, outage}, false, outage},
		{"effects stopped", store, true, provider.ErrAdmissionStopped},
		{"snapshot unavailable", unavailableSnapshotStore{store, outage}, false, outage},
		{"records unavailable", runUnavailableRecordsStore{store, outage}, false, outage},
		{"root missing from retained records", store, false, notRetained},
	} {
		t.Run(row.name, func(t *testing.T) {
			owner.store, store.stopped = row.store, row.admission
			resumed, err := driver.tryResume(t.Context(), effectRequest{workflow: &workflowProgram{}})
			if resumed || !errors.Is(err, row.want) || owner.inFlight || owner.directory.reserved != nil {
				t.Fatalf("resume crossed an unavailable admission cut: resumed=%t err=%v", resumed, err)
			}
		})
	}
	owner.store = store
}

func TestRuntimeWorkflowResumeRejectsUnboundProgram(t *testing.T) {
	owner, store := emptyOwner(t)
	fixture := pendingStore(t, stateRunning)
	installInterruptedWorkflow(t, fixture)
	root := fixture.records[interruptedID]
	store.records[interruptedID] = root
	checkpoint := preservedInitialWorkflowCheckpoint(t, fixture)
	id, _ := checkpoint.Receipt().OperationId.Value()
	store.records[id] = checkpoint
	if recovered := recoverableWorkflowRoot(store.snapshot, store.records); recovered != interruptedID {
		t.Fatalf("fixture did not retain a recoverable workflow: %q", recovered)
	}
	driver := workflowDriver{owner: owner, root: root}
	foreign := effectRequest{workflow: &workflowProgram{digest: digest.SHA256([]byte("another workflow"))}}
	if resumed, err := driver.tryResume(t.Context(), foreign); resumed || !errors.Is(err, provider.ErrConflict) ||
		owner.inFlight || owner.directory.reserved != nil || driver.pending != nil {
		t.Fatalf("different program gained the retained workflow permission: %v", err)
	}
}

func TestRuntimeWorkflowRecoveryDoesNotChooseBetweenLiveRoots(t *testing.T) {
	fixture := pendingStore(t, stateRunning)
	installInterruptedWorkflow(t, fixture)
	root := fixture.records[interruptedID]
	checkpoint := preservedInitialWorkflowCheckpoint(t, fixture)
	id, _ := checkpoint.Receipt().OperationId.Value()
	const second = "separate-workflow-root"
	claim := operationClaim{scope: root.AdmissionContext(), domain: orchestrationDomain,
		fingerprint: root.RequestFingerprint(), key: "another-workflow"}
	alternate, err := makeClaim(claim, second, referenceTimestamp(testStartupClock()), stateRunning)
	if err != nil {
		t.Fatal(err)
	}
	data := provider.OperationData(alternate)
	data.Workflow = &provider.WorkflowState{Kind: workflowRootKind, RootOperationID: second,
		ProgramDigest: workflowCheckpointRecord(root).ProgramDigest}
	alternate, err = provider.NewOperationRecord(data)
	if err != nil {
		t.Fatal(err)
	}
	retained := map[string]provider.OperationRecord{interruptedID: root, id: checkpoint}
	if got := recoverableWorkflowRoot(fixture.snapshot, retained); got != interruptedID {
		t.Fatalf("initial valid root not recoverable: %q", got)
	}
	for name, extra := range map[string]provider.OperationRecord{second: alternate, "missing-record": nil} {
		retained[name] = extra
		if got := recoverableWorkflowRoot(fixture.snapshot, retained); got != "" {
			t.Fatalf("inconsistent records selected workflow %q", got)
		}
		delete(retained, name)
	}
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func preservedInitialWorkflowCheckpoint(t *testing.T, store *startupStore) provider.OperationRecord {
	t.Helper()
	for id, record := range store.records {
		if id == interruptedID {
			continue
		}
		data := provider.OperationData(record)
		data.Workflow.Dispatch, data.Workflow.DispatchStarted = nil, new(false)
		next, err := provider.NewOperationRecord(data)
		if err != nil {
			t.Fatal(err)
		}
		return next
	}
	t.Fatal("fixture did not contain a workflow checkpoint")
	return nil
}

func TestRuntimeWorkflowContinuationChecksLedgerAndProgramBeforeResume(t *testing.T) {
	owner, store, plan := plannerRuntimeSource(t, workflowTestSource)
	component := &workflowTestOrchestrator{Orchestrator: owner.target.components.Orchestrator, store: store}
	owner.target.components.Orchestrator = component
	owner.store = &lostWorkflowOwnerStore{startupStore: store, cut: "after-response"}
	actor := startupIdentity("operator")
	command := workflowFixtureCommand(t, owner, plan)
	if _, err := owner.Submit(t.Context(), actor, Request{Command: command, IdempotencyKey: "retained-edit"}); err == nil ||
		len(component.steps) != 1 {
		t.Fatalf("fixture did not stop after one committed dispatch: %v, %v", component.steps, err)
	}
	program, err := owner.workflowProgram(plan.Orchestration())
	if err != nil {
		t.Fatal(err)
	}
	root := store.records[retainedWorkflowRootID(t, store)]
	checkpoint := workflowRecoveryCut(root, store.snapshot.Revision, store.records).checkpoint
	if checkpoint == nil {
		t.Fatal("fixture did not retain the last committed checkpoint")
	}
	driver := workflowDriver{owner: owner, root: root, state: store.snapshot}
	if err := driver.restoreWorkflowContinuation(checkpoint.Continuation, program); err != nil {
		t.Fatalf("unmodified continuation could not be restored: %v", err)
	}
	verifyWorkflowContinuationRejectsTampering(t, driver, program, checkpoint.Continuation)
	if len(component.steps) != 1 {
		t.Fatal("checking malformed continuations dispatched additional effects")
	}
}

func verifyWorkflowContinuationRejectsTampering(t *testing.T, recorded workflowDriver, program *workflowProgram, raw []byte) {
	t.Helper()
	for _, row := range []struct {
		name   string
		mutate func(*retainedWorkflowContinuation)
	}{
		{"missing setup", func(saved *retainedWorkflowContinuation) { saved.Installed = false }},
		{"unknown workflow", func(saved *retainedWorkflowContinuation) {
			saved.Invocations[0].Address = "orchestration.workflow.foreign"
		}},
		{"invalid timestamp", func(saved *retainedWorkflowContinuation) { saved.Invocations[0].State.Started = "not a timestamp" }},
		{"unknown step", func(saved *retainedWorkflowContinuation) {
			saved.Invocations[0].Locations = []retainedWorkflowLocation{{Branch: "root", Step: "foreign"}}
		}},
		{"detached parallel barrier", func(saved *retainedWorkflowContinuation) {
			saved.Invocations[0].Barriers = map[string]retainedWorkflowBarrier{"foreign": {Parent: "missing-parent"}}
		}},
		{"root masquerading as a child", func(saved *retainedWorkflowContinuation) { saved.Invocations[0].Call = "foreign-call" }},
		{"unknown parent invocation", func(saved *retainedWorkflowContinuation) { saved.Invocations[0].Parent = "unknown-parent" }},
		{"detached compensation", func(saved *retainedWorkflowContinuation) { saved.Invocations[0].CompensationChild = "missing-child" }},
		{"state differs from snapshot", func(saved *retainedWorkflowContinuation) {
			saved.Invocations[0].State.Status = stateSucceeded
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			var saved retainedWorkflowContinuation
			if err := json.Unmarshal(raw, &saved); err != nil || len(saved.Invocations) != 1 {
				t.Fatalf("invalid fixture continuation: %v", err)
			}
			row.mutate(&saved)
			changed, err := json.Marshal(saved)
			if err != nil {
				t.Fatal(err)
			}
			driver := workflowDriver{owner: recorded.owner, root: recorded.root, state: recorded.state}
			if err := driver.restoreWorkflowContinuation(changed, program); categoryOfRunError(err) != fault.EvidenceIntegrity {
				t.Fatalf("contradictory checkpoint was accepted: %v", err)
			}
		})
	}
}
