package provider

import (
	"slices"
	"strings"
)

const mixedHistoryPrefix = "mixed_composition_history:"

// mixedClaimKind reports an operation kind that can claim an external mixed
// effect in a run.
func mixedClaimKind(kind string) bool {
	return kind == compositionPhaseKind || kind == participantActionKind || kind == participantCrossingKind
}

// mixedClaimConflicts serializes the external mixed effects of one run at the
// store claim. A mixed claim conflicts with an active or indeterminate mixed
// claim of the same target and run that binds one of its mixed composition
// histories, unless a valid reconciliation child discharges that claim.
// It ports the reference rule mixed_claim_conflicts.
func mixedClaimConflicts(candidate OperationRecord, records []OperationRecord) bool {
	scope := candidate.AdmissionContext()
	if !mixedClaimKind(scope.OperationKind) {
		return false
	}
	keys := mixedHistoryKeys(candidate)
	if len(keys) == 0 {
		return false
	}
	return slices.ContainsFunc(records, func(existing OperationRecord) bool {
		return existing != nil && activeMixedClaimOverlaps(scope, keys, existing) && !reconciledBy(existing, records)
	})
}

func mixedHistoryKeys(record OperationRecord) map[string]bool {
	keys := map[string]bool{}
	for _, heads := range []map[string]*string{record.DecisionHistoryHeads(), record.ResultHistoryHeads()} {
		for key := range heads {
			if strings.HasPrefix(key, mixedHistoryPrefix) {
				keys[key] = true
			}
		}
	}
	return keys
}

func activeMixedClaimOverlaps(scope OperationAdmissionContext, keys map[string]bool, existing OperationRecord) bool {
	prior := existing.AdmissionContext()
	if prior.TargetScope != scope.TargetScope || prior.RunScope != scope.RunScope || !mixedClaimKind(prior.OperationKind) {
		return false
	}
	status, _ := existing.Status().State.Value()
	if status != stateAccepted && status != stateRunning && status != stateIndeterminate {
		return false
	}
	for _, heads := range []map[string]*string{existing.DecisionHistoryHeads(), existing.ResultHistoryHeads()} {
		for key := range heads {
			if keys[key] {
				return true
			}
		}
	}
	return false
}

// reconciledBy reports whether a retained child is a valid reconciliation of
// an indeterminate invocation parent, as the reference
// valid_reconciliation_child. The child commitment binds the reconciliation
// control and response that the parent retains.
func reconciledBy(parent OperationRecord, records []OperationRecord) bool {
	invocation := OperationData(parent).Invocation
	status, _ := parent.Status().State.Value()
	return invocation != nil && status == stateIndeterminate && slices.ContainsFunc(records, func(child OperationRecord) bool {
		return resolutionChild(parent, child) && citesAbsence(invocation, child.AdmissionContext())
	})
}
