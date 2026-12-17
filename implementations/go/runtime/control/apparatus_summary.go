package control

import (
	"context"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/fault"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// OperationalSummary projects the apparatus at one committed snapshot revision.
func OperationalSummary(ctx context.Context, plane ControlPlane, identity Identity) (ApparatusSummary, int64, error) {
	summary, revision, err := operationalSummary(ctx, plane, identity)
	return summary, revision, valueFreeError(err)
}

func operationalSummary(ctx context.Context, plane ControlPlane, identity Identity) (ApparatusSummary, int64, error) {
	p, err := admittedOwner(plane)
	if err != nil {
		return ApparatusSummary{}, 0, err
	}
	if err = p.authorize(ctx, identity, "operational_apparatus_summary"); err != nil {
		return ApparatusSummary{}, 0, err
	}
	p.mutation.Lock()
	defer p.mutation.Unlock()
	state, err := p.loadSnapshot(ctx)
	if err != nil {
		return ApparatusSummary{}, 0, err
	}
	records, err := storeCall(ctx, p, p.store.LoadRecords)
	if err != nil {
		return ApparatusSummary{}, 0, err
	}
	for id, record := range records {
		if retainedOperationAt(records, id) == nil {
			return ApparatusSummary{}, 0, fault.New(fault.EvidenceIntegrity, "runtime-summary-record-invalid", nil)
		}
		scope := record.AdmissionContext()
		if scope.TargetScope != p.targetRef() || scope.RunScope != p.scope {
			return ApparatusSummary{}, 0, fault.New(fault.EvidenceIntegrity, "runtime-summary-record-invalid", nil)
		}
	}
	events, err := storeCall(ctx, p, p.store.ReadAudit)
	if err != nil {
		return ApparatusSummary{}, 0, err
	}
	doc, err := transportObject(state.Snapshot)
	if err != nil {
		return ApparatusSummary{}, 0, err
	}
	summary := ApparatusSummary{Target: p.target.name, Resources: summarizeResources(doc), RuntimeSurfaces: summarizeSurfaces(doc), Operations: summarizeOperations(records, events), Audit: summarizeAudits(events)}
	return summary, state.Revision, nil
}

func summarizeResources(doc map[string]any) SummaryResources {
	result := SummaryResources{ByDomain: map[string]int{provisioningDomain: 0, orchestrationDomain: 0, evaluationDomain: 0, "participant": 0}, ByStatus: map[string]int{}, ByResourceType: map[string]int{}}
	entries, _ := doc["entries"].(map[string]any)
	result.Total = len(entries)
	for _, raw := range entries {
		entry, _ := raw.(map[string]any)
		domain, _ := entry["domain"].(string)
		status, _ := entry["status"].(string)
		kind, _ := entry["resource_type"].(string)
		result.ByDomain[domain]++
		result.ByStatus[status]++
		result.ByResourceType[kind]++
	}
	return result
}

func summarizeSurfaces(doc map[string]any) map[string]int {
	result := map[string]int{}
	for _, key := range []string{orchestrationResultsKey, orchestrationHistoryKey, evaluationResultsKey, propositionTruthResultsKey, evaluationHistoryKey, "participant_episode_results", "participant_episode_history", "participant_behavior_history", crossingHistory, "information_state_history", "shared_state_records", "shared_state_history", "joint_action_records", "time_management_contexts", realizationProvenanceKey} {
		values, _ := doc[key].(map[string]any)
		count := len(values)
		if strings.HasSuffix(key, "_history") {
			count = 0
			for _, raw := range values {
				history, _ := raw.([]any)
				count += len(history)
			}
		}
		if key == realizationProvenanceKey {
			rows, _ := doc[key].([]any)
			count = len(rows)
		}
		result[key] = count
	}
	timeState, _ := doc["time_model_state"].(map[string]any)
	clocks, _ := timeState["clocks"].(map[string]any)
	result["time_model_clocks"] = len(clocks)
	return result
}

func summarizeOperations(records map[string]provider.OperationRecord, events []provider.AuditEvent) SummaryOperations {
	result := SummaryOperations{Total: len(records), ByState: map[string]int{stateAccepted: 0, stateRunning: 0, stateSucceeded: 0, stateFailed: 0, stateCancelled: 0, stateIndeterminate: 0}, Recent: []SummaryOperation{}}
	order := map[string]int{}
	for index, event := range events {
		if _, exists := order[event.OperationID]; !exists && event.OperationID != "" {
			order[event.OperationID] = index + 1
		}
	}
	for _, record := range records {
		status := record.Status()
		operation := summarizeOperation(status, record.Receipt())
		result.ByState[operation.State]++
		result.Recent = append(result.Recent, operation)
	}
	sortSummaryOperations(result.Recent, order)
	if len(result.Recent) > 10 {
		result.Recent = slices.Clone(result.Recent[len(result.Recent)-10:])
	}
	return result
}

func sortSummaryOperations(operations []SummaryOperation, order map[string]int) {
	slices.SortFunc(operations, func(a, b SummaryOperation) int {
		// Recovered records without a retained admission audit precede the
		// audited records. One total order must apply to every pair; mixing
		// audit order with timestamps conditionally makes sorting unstable.
		if (order[a.OperationID] == 0) != (order[b.OperationID] == 0) {
			if order[a.OperationID] == 0 {
				return -1
			}
			return 1
		}
		if order[a.OperationID] != 0 && order[b.OperationID] != 0 && order[a.OperationID] != order[b.OperationID] {
			if order[a.OperationID] < order[b.OperationID] {
				return -1
			}
			return 1
		}
		if cmp := strings.Compare(a.SubmittedAt, b.SubmittedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.OperationID, b.OperationID)
	})
}

func summarizeOperation(status binding.OperationStatusV1, receipt binding.OperationReceiptV1) SummaryOperation {
	id, _ := status.OperationId.Value()
	domain, _ := status.Domain.Value()
	state, _ := status.State.Value()
	submitted, _ := status.SubmittedAt.Value()
	updated, _ := status.UpdatedAt.Value()
	addresses, _ := status.ChangedAddresses.Value()
	result := SummaryOperation{OperationID: id, Domain: string(domain), State: string(state), SubmittedAt: submitted, UpdatedAt: updated, ChangedAddresses: append([]string{}, addresses...), DiagnosticCodes: []string{}}
	receiptDiagnostics, _ := receipt.Diagnostics.Value()
	statusDiagnostics, _ := status.Diagnostics.Value()
	result.DiagnosticCount = len(receiptDiagnostics) + len(statusDiagnostics)
	for _, diagnostic := range receiptDiagnostics {
		code, _ := diagnostic.Code.Value()
		if !slices.Contains(result.DiagnosticCodes, code) {
			result.DiagnosticCodes = append(result.DiagnosticCodes, code)
		}
	}
	for _, diagnostic := range statusDiagnostics {
		code, _ := diagnostic.Code.Value()
		if !slices.Contains(result.DiagnosticCodes, code) {
			result.DiagnosticCodes = append(result.DiagnosticCodes, code)
		}
	}

	return result
}

func summarizeAudits(events []provider.AuditEvent) SummaryAudit {
	summary := SummaryAudit{Total: len(events), Recent: []SummaryAuditEvent{}}
	for _, event := range events {
		if event.Allowed {
			summary.Allowed++
		}
	}
	summary.Denied = summary.Total - summary.Allowed
	for _, event := range events[max(0, len(events)-10):] {
		row := SummaryAuditEvent{Timestamp: event.Timestamp, Action: event.Action, Identity: event.Identity, Allowed: event.Allowed, Target: event.Target, OperationID: &event.OperationID, Reason: &event.Reason}

		summary.Recent = append(summary.Recent, row)
	}
	return summary
}
