package control

import (
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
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
