package control

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestSummaryCountsResourcesAndHistoryWithoutPublishingPayloads(t *testing.T) {
	doc := map[string]any{
		"entries": map[string]any{
			"nodes.first":    map[string]any{"domain": provisioningDomain, "status": "active", "resource_type": "compute", "private": "do-not-project"},
			"nodes.second":   map[string]any{"domain": provisioningDomain, "status": "absent", "resource_type": "compute"},
			"workflows.flow": map[string]any{"domain": orchestrationDomain, "status": "active", "resource_type": "workflow"},
		},
		"orchestration_history":       map[string]any{"workflows.flow": []any{"one", "two"}},
		"participant_episode_history": map[string]any{"participants.one": []any{"one"}},
		"time_model_state":            map[string]any{"clocks": map[string]any{"wall": nil, "logical": nil}},
	}
	resources := summarizeResources(doc)
	if resources.Total != 3 || resources.ByDomain[provisioningDomain] != 2 || resources.ByDomain[orchestrationDomain] != 1 || resources.ByStatus["active"] != 2 || resources.ByResourceType["compute"] != 2 {
		t.Fatalf("resource counts: %+v", resources)
	}
	surfaces := summarizeSurfaces(doc)
	if surfaces["orchestration_history"] != 2 || surfaces["participant_episode_history"] != 1 || surfaces["time_model_clocks"] != 2 {
		t.Fatalf("surface counts: %+v", surfaces)
	}
}

func TestSummaryDeduplicatesDiagnosticCodesAndKeepsTheirTotalCount(t *testing.T) {
	var receipt binding.OperationReceiptV1
	var status binding.OperationStatusV1
	if err := json.Unmarshal([]byte("{\"diagnostics\":[{\"code\":\"first\",\"message\":\"private\"},{\"code\":\"first\"}]}"), &receipt); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte("{\"operation_id\":\"operation\",\"diagnostics\":[{\"code\":\"first\"},{\"code\":\"second\"}]}"), &status); err != nil {
		t.Fatal(err)
	}
	got := summarizeOperation(status, receipt)
	if got.OperationID != "operation" || got.DiagnosticCount != 4 || !slices.Equal(got.DiagnosticCodes, []string{"first", "second"}) {
		t.Fatalf("diagnostic projection: %+v", got)
	}
}

func TestOperationalSummaryRetainsTheLastTenAuditedOperations(t *testing.T) {
	owner, _, _ := plannerRuntimeSource(t, "name: empty\nnodes: {}\n")
	identity := startupIdentity("operator")
	command, commandErr := PlanDocumentCommand(t.Context(), owner, Provisioning, []byte("{\"operations\":[],\"realization_authority\":[]}"))
	if commandErr != nil {
		t.Fatal(commandErr)
	}
	var ids []string
	for index := range 13 {
		receipt, err := owner.Submit(t.Context(), identity, Request{Command: command, IdempotencyKey: fmt.Sprintf("summary-page-%d", index)})
		if err != nil {
			t.Fatal(err)
		}
		id, _ := receipt.OperationId.Value()
		ids = append(ids, id)
	}
	if err := RecordAdmissionAudit(t.Context(), owner, AdmissionAudit{Action: "denied-summary-read", Identity: "reader", Reason: "forbidden"}); err != nil {
		t.Fatal(err)
	}
	summary, _, err := OperationalSummary(t.Context(), owner, identity)
	if err != nil || summary.Operations.Total != 13 || len(summary.Operations.Recent) != 10 || summary.Audit.Denied != 1 || len(summary.Audit.Recent) != 10 {
		t.Fatalf("retained summary: %+v, %v", summary, err)
	}
	for index, operation := range summary.Operations.Recent {
		if operation.OperationID != ids[index+3] {
			t.Fatalf("operation order: index=%d got=%s want=%s", index, operation.OperationID, ids[index+3])
		}
	}
}

func TestSummaryOrdersRecoveredRecordsByTimestampThenIdentity(t *testing.T) {
	rows := []SummaryOperation{{OperationID: "b", SubmittedAt: "2"}, {OperationID: "c", SubmittedAt: "1"}, {OperationID: "a", SubmittedAt: "2"}}
	sortSummaryOperations(rows, nil)
	if rows[0].OperationID != "c" || rows[1].OperationID != "a" || rows[2].OperationID != "b" {
		t.Fatalf("recovered order: %+v", rows)
	}
}
