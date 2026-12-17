package control

import (
	"slices"
	"testing"
)

func TestSummaryOrderRemainsConsistentWhenOlderRecordsHaveNoAudit(t *testing.T) {
	operations := []SummaryOperation{
		{OperationID: "a", SubmittedAt: "3"},
		{OperationID: "b", SubmittedAt: "1"},
		{OperationID: "c", SubmittedAt: "2"},
	}
	order := map[string]int{"a": 1, "b": 2}
	var expected []string
	for i := range 3 {
		for j := range 3 {
			permutation := slices.Clone(operations)
			permutation[0], permutation[i] = permutation[i], permutation[0]
			permutation[1], permutation[j] = permutation[j], permutation[1]
			sortSummaryOperations(permutation, order)
			ids := []string{permutation[0].OperationID, permutation[1].OperationID, permutation[2].OperationID}
			if expected == nil {
				expected = ids
			} else if !slices.Equal(expected, ids) {
				t.Fatalf("ordering depends on map iteration: %v vs %v", expected, ids)
			}
		}
	}
}

func TestOperationalSummaryProjectsTheSameSnapshotAndRetainedHistory(t *testing.T) {
	owner, ledger, _ := plannerRuntimeSource(t, "name: empty\nnodes: {}\n")
	identity := startupIdentity("operator")
	command, err := PlanDocumentCommand(t.Context(), owner, Provisioning, []byte(`{"operations":[],"realization_authority":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := owner.Submit(t.Context(), identity, Request{Command: command, IdempotencyKey: "summary-empty"})
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	if checkErr := RecordAdmissionAudit(t.Context(), owner, AdmissionAudit{Action: "get_operational_apparatus_summary", Identity: "operator", Allowed: true}); checkErr != nil {
		t.Fatal(checkErr)
	}
	summary, revision, err := OperationalSummary(t.Context(), owner, identity)
	if err != nil {
		t.Fatal(err)
	}
	if revision != ledger.snapshot.Revision || summary.Target != "stub" || summary.Resources.Total != 0 || summary.Operations.Total != 1 || len(summary.Operations.Recent) != 1 || summary.Operations.Recent[0].OperationID != id {
		t.Fatalf("summary = %+v at revision %d", summary, revision)
	}
	if summary.Operations.ByState[stateSucceeded] != 1 || summary.Audit.Total != len(ledger.events) || summary.Audit.Allowed != len(ledger.events) || len(summary.RuntimeSurfaces) != 16 {
		t.Fatalf("summary counts = %+v", summary)
	}
	if len(summary.Operations.Recent[0].ChangedAddresses) != 0 || summary.Operations.Recent[0].ChangedAddresses == nil || summary.Operations.Recent[0].DiagnosticCodes == nil {
		t.Fatal("empty JSON arrays became null")
	}
	summary.Operations.ByState[stateSucceeded] = 100
	reread, _, err := OperationalSummary(t.Context(), owner, identity)
	if err != nil || reread.Operations.ByState[stateSucceeded] != 1 {
		t.Fatalf("summary alias changed stored state: %v", err)
	}
	if _, _, err := OperationalSummary(t.Context(), nil, identity); err == nil {
		t.Fatal("missing owner produced summary")
	}
}

func TestOperationalSummaryCountsListSurfaces(t *testing.T) {
	counts := summarizeSurfaces(map[string]any{"realization_provenance": []any{map[string]any{}, map[string]any{}}})
	if counts["realization_provenance"] != 2 {
		t.Fatalf("provenance count=%d, want 2", counts["realization_provenance"])
	}
}

func TestOperationalSummaryRefusesMissingRetainedRecords(t *testing.T) {
	owner, ledger := emptyOwner(t)
	ledger.records["missing"] = nil
	if _, _, err := OperationalSummary(t.Context(), owner, startupIdentity("operator")); err == nil {
		t.Fatal("broken retained history produced a summary")
	}
}
