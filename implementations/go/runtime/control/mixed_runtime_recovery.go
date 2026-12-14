package control

import (
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// mixedStageRecoveryRequired reports whether a stored mixed cut needs stage
// reconciliation. A provider observation cannot prove that a bridge or a
// native transfer finished.
func (p *runtimeOwner) mixedStageRecoveryRequired(snapshot binding.RuntimeSnapshotV1, record provider.OperationRecord) bool {
	kind := record.AdmissionContext().OperationKind
	switch {
	case kind != compositionPhaseKind && kind != participantActionKind && kind != participantCrossingKind:
		return false
	case !hasMixedHistoryCut(record.DecisionHistoryHeads()):
		return false
	case kind == compositionPhaseKind:
		// A claimed phase can have invoked its native owner before its terminal commit.
		return true
	}
	// Missing provenance or an edge cannot prove the time grant, bridge,
	// delivery and observation stages.
	id, _ := record.Receipt().OperationId.Value()
	attempt := p.mixedRecoveryAttempt(snapshot, id)
	return attempt == nil || attempt[keyEdgeID] != nil
}

// recoveryTarget gives the target that observes an interrupted operation. A
// mixed action or crossing uses the component of its attempt fact.
func (p *runtimeOwner) recoveryTarget(snapshot binding.RuntimeSnapshotV1, record provider.OperationRecord) *runtimeTarget {
	kind := record.AdmissionContext().OperationKind
	if p.mixedRuntime == nil || !hasMixedHistoryCut(record.DecisionHistoryHeads()) ||
		kind != participantActionKind && kind != participantCrossingKind {
		return p.target
	}
	id, _ := record.Receipt().OperationId.Value()
	return p.mixedRecoveryTarget(snapshot, id)
}

// mixedRecoveryTarget recovers the exact component from the durable
// pre-effect attempt fact of an operation.
func (p *runtimeOwner) mixedRecoveryTarget(snapshot binding.RuntimeSnapshotV1, operationID string) *runtimeTarget {
	if p.mixedRuntime == nil {
		return p.target
	}
	attempt := p.mixedRecoveryAttempt(snapshot, operationID)
	if attempt == nil {
		return nil
	}
	return p.mixedRuntime.attemptTarget(attempt)
}

// mixedRecoveryAttempt gives the single attempt fact of an operation.
func (p *runtimeOwner) mixedRecoveryAttempt(snapshot binding.RuntimeSnapshotV1, id string) map[string]any {
	if p.mixedRuntime == nil {
		return nil
	}
	document, err := transportObject(snapshot)
	if err != nil {
		return nil
	}
	histories, _ := document["mixed_composition_history"].(map[string]any)
	ids := map[string]bool{"composition:" + id + ":attempt": true, "composition:" + id + ":lifecycle-attempt": true}
	var matches []map[string]any
	for _, row := range anyList(histories[p.mixedRuntime.runID]) {
		event, _ := row.(map[string]any)
		kind := event["event_kind"]
		if eventID, _ := event[keyEventID].(string); ids[eventID] && (kind == "attempt" || kind == mixedLifecycleAttempt) {
			matches = append(matches, event)
		}
	}
	if len(matches) != 1 {
		return nil
	}
	return matches[0]
}
