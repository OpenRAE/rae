package control

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeWorkflowCancellationRequiresTheCompiledResultContract(t *testing.T) {
	owner, store, plan := plannerRuntimeSource(t, workflowTestSource)
	entry, _ := installRunningTestWorkflow(t, owner, store, plan, "workflow-test-invocation")
	entries, _ := store.snapshot.Snapshot.Entries.Value()
	document, err := transportObject(entries[entry.Address])
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := document["payload"].(map[string]any)
	delete(payload, "result_contract")
	raw, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	entries[entry.Address] = raw
	before := store.snapshot
	command, err := WorkflowCancellationCommand(entry.Address, binding.WorkflowCancellationRequestV1{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = owner.Submit(t.Context(), startupIdentity("operator"), Request{Command: command, IdempotencyKey: "cancel-without-result-contract"})
	if category, _ := fault.CategoryOf(err); category != fault.EvidenceIntegrity ||
		len(store.records) != 0 || !sameWire(store.snapshot, before) {
		t.Fatalf("cancellation accepted a workflow without its compiled result contract: %v", err)
	}
}

func TestRuntimeWorkflowCancellationWaitsForAnUnrelatedEffect(t *testing.T) {
	owner, store, plan := plannerRuntimeSource(t, workflowTestSource)
	entry, _ := installRunningTestWorkflow(t, owner, store, plan, "workflow-test-invocation")
	command, err := WorkflowCancellationCommand(entry.Address, binding.WorkflowCancellationRequestV1{})
	if err != nil {
		t.Fatal(err)
	}
	request := Request{Command: command, IdempotencyKey: "cancel-while-effect-active"}
	actor := startupIdentity("operator")
	before := store.snapshot
	owner.inFlight = true
	if receipt, submitErr := owner.Submit(t.Context(), actor, request); !errors.Is(submitErr, provider.ErrAdmissionStopped) || receipt.OperationId.Present() {
		t.Fatalf("cancellation while another effect was active yielded %v", submitErr)
	}
	if !sameWire(store.snapshot, before) || len(store.records) != 0 || len(store.events) != 0 {
		t.Fatal("the blocked workflow cancellation changed the ledger")
	}
	owner.inFlight = false
	receipt, err := owner.Submit(t.Context(), actor, request)
	id, _ := receipt.OperationId.Value()
	if err != nil || store.records[id] == nil || store.snapshot.Revision != before.Revision+1 {
		t.Fatalf("cancellation did not settle once the other effect ended: %v", err)
	}
	results, _ := store.snapshot.Snapshot.OrchestrationResults.Value()
	if status, _ := results[entry.Address].WorkflowStatus.Value(); status != stateCancelled {
		t.Fatalf("workflow remained in state %q", status)
	}
}

func TestWorkflowCancellationRequiresCompensationOnlyForCompletedStepsWithTargets(t *testing.T) {
	const workflow = "orchestration.workflow.flow"
	for _, row := range []struct {
		name, mode, trigger, target, lifecycle, outcome string
		pending                                         bool
	}{
		{"completed step", workflowAutomaticCompensation, stateCancelled, "orchestration.workflow.cleanup", workflowCompleted, stateSucceeded, true},
		{"disabled compensation", "disabled", stateCancelled, "orchestration.workflow.cleanup", workflowCompleted, stateSucceeded, false},
		{"different trigger", workflowAutomaticCompensation, stateFailed, "orchestration.workflow.cleanup", workflowCompleted, stateSucceeded, false},
		{"missing target", workflowAutomaticCompensation, stateCancelled, "", workflowCompleted, stateSucceeded, false},
		{"unfinished step", workflowAutomaticCompensation, stateCancelled, "orchestration.workflow.cleanup", stateRunning, "", false},
		{"unsuccessful step", workflowAutomaticCompensation, stateCancelled, "orchestration.workflow.cleanup", workflowCompleted, stateFailed, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			contract := map[string]any{
				"compensation_mode":     row.mode,
				"compensation_triggers": []string{row.trigger},
				"compensation_targets":  map[string]string{"execute": row.target},
			}
			entries := map[string]any{workflow: map[string]any{"payload": map[string]any{"execution_contract": contract}}}
			var snapshot binding.RuntimeSnapshotV1
			if err := setField(&snapshot.Entries, entries); err != nil {
				t.Fatal(err)
			}
			state := map[string]any{"steps": map[string]any{
				"execute": map[string]any{"lifecycle": row.lifecycle, "outcome": row.outcome},
			}}
			if pending := cancelledWorkflowNeedsCompensation(snapshot, workflow, state); pending != row.pending {
				t.Fatalf("compensation needed = %t, want %t", pending, row.pending)
			}
		})
	}
}
