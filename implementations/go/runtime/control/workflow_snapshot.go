package control

import (
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func installWorkflowEntries(baseline binding.RuntimeSnapshotV1, entries []workflowEntry) (binding.RuntimeSnapshotV1, []string, error) {
	next, err := isolatedSnapshot(baseline)
	if err != nil {
		return next, nil, err
	}
	inventories, _ := next.Entries.Value()
	if inventories == nil {
		inventories = make(map[string]json.RawMessage)
	}
	results, _ := next.OrchestrationResults.Value()
	history, _ := next.OrchestrationHistory.Value()
	var changed []string
	for _, entry := range entries {
		switch entry.Action {
		case actionUnchanged:
			continue
		case actionDelete:
			delete(inventories, entry.Address)
			delete(results, entry.Address)
			delete(history, entry.Address)
		default:
			raw, err := json.Marshal(map[string]any{keyAddress: entry.Address, keyDomain: orchestrationDomain, "resource_type": workflowKind,
				keyPayload: entry.Payload, keyOrderingDependencies: append([]string{}, entry.Ordering...),
				keyRefreshDependencies: append([]string{}, entry.Refresh...), keyStatus: "loaded"})
			if err != nil {
				return next, nil, err
			}
			inventories[entry.Address] = raw
		}
		changed = append(changed, entry.Address)
	}
	if err := setField(&next.Entries, inventories); err != nil {
		return next, nil, err
	}
	if results != nil {
		if err := setField(&next.OrchestrationResults, results); err != nil {
			return next, nil, err
		}
	}
	if history != nil {
		if err := setField(&next.OrchestrationHistory, history); err != nil {
			return next, nil, err
		}
	}
	return next, changed, nil
}

func renderWorkflow(baseline binding.RuntimeSnapshotV1, address string, result any,
	events []any) (binding.RuntimeSnapshotV1, error) {
	next, err := isolatedSnapshot(baseline)
	if err != nil {
		return next, err
	}
	wire := make(map[string]any)
	results, _ := next.OrchestrationResults.Value()
	for name, seen := range results {
		wire[name] = seen
	}
	wire[address] = result
	if updateErr := setField(&next.OrchestrationResults, wire); updateErr != nil {
		return next, updateErr
	}
	histories, _ := next.OrchestrationHistory.Value()
	streams := make(map[string]any, len(histories)+1)
	for name, events := range histories {
		streams[name] = events
	}
	prior := histories[address]
	if len(prior) > 16384-len(events) {
		return next, workflowUnavailable()
	}
	joined := make([]any, 0, len(prior)+len(events))
	for _, event := range prior {
		joined = append(joined, event)
	}
	streams[address] = append(joined, events...)
	err = setField(&next.OrchestrationHistory, streams)
	return next, err
}
