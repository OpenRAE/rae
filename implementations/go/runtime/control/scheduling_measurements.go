package control

import (
	"encoding/json"
	"errors"
	"math"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

// settleSchedulingResources commits an exact measured vector once. All writes
// remain staged until every quantity, generation and physical allocation joins.
func settleSchedulingResources(before binding.RuntimeSnapshotV1, operation string, generation int64, measured map[string]json.Number, evidence []string) (binding.RuntimeSnapshotV1, error) {
	return finishSchedulingResources(before, operation, generation, measured, evidence, false)
}

func releaseSchedulingResources(before binding.RuntimeSnapshotV1, operation string, generation int64, evidence []string) (binding.RuntimeSnapshotV1, error) {
	return finishSchedulingResources(before, operation, generation, nil, evidence, true)
}

func finishSchedulingResources(before binding.RuntimeSnapshotV1, operation string, generation int64, measured map[string]json.Number, evidence []string, release bool) (binding.RuntimeSnapshotV1, error) {
	if !resourceReference(operation) || generation < 0 || admission.CheckTransportTree(before, snapshotLimits()) != nil {
		return before, resourceReservationConflict()
	}
	working, err := isolatedSnapshot(before)
	if err != nil {
		return before, err
	}
	events, _ := working.ParticipantResourceBudgetEvents.Value()
	expected, policy, err := operationReservations(events, operation)
	if err != nil {
		return before, err
	}
	if len(expected) == 0 {
		if release || operationCommitted(events, operation) {
			return before, nil
		}
		return before, refuseResourceAt(resourceReservationAbsent, "participant-runtime", "/participant_resource_budgets/unknown")
	}
	if err = checkResourceVector(events, operation, expected, measured, evidence, release); err != nil {
		if errors.Is(err, errResourceVector) {
			return before, refuseResource(resourceMeasurementBad, policy)
		}
		return before, err
	}
	finish := resourceFinish{working: working, operation: operation, generation: generation, measured: measured, evidence: evidence, release: release, policy: policy}
	for ref := range expected {
		if err = finish.finishRef(ref); err != nil {
			return before, err
		}
	}
	staged, err := finish.staged()
	if err != nil {
		return before, err
	}
	return staged, nil
}

// resourceFinish commits or releases the reservations of one operation in a
// working snapshot. Its state, pool and event maps are shared with the snapshot.
type resourceFinish struct {
	working    binding.RuntimeSnapshotV1
	operation  string
	generation int64
	measured   map[string]json.Number
	evidence   []string
	release    bool
	policy     string
}

func (f *resourceFinish) transition() (string, string, string) {
	if f.release {
		return "release", "released", transitionCommit
	}
	return transitionCommit, controlCommitted, "release"
}

// finishRef settles one reserved budget ref. A retained identical settlement
// is a no-op, and a changed one is a conflict.
func (f *resourceFinish) finishRef(ref string) error {
	amount := int64(0)
	if !f.release {
		amount, _ = resourceQuantityNumber(f.measured[ref])
	}
	requested, err := f.checkReservation(ref)
	if err != nil {
		return err
	}
	transition, _, _ := f.transition()
	commitID := f.operation + ":" + ref + ":" + transition
	if retained, retainErr := f.retainedSettlement(ref, commitID); retainErr != nil || retained {
		return retainErr
	}
	stateGeneration, reserved, used, err := f.settleBudgetState(ref, commitID, amount, requested)
	if err != nil {
		return err
	}
	if err = f.settlePoolAllocation(ref, stateGeneration, reserved, used, requested, amount); err != nil {
		return err
	}
	return f.appendSettlementEvent(ref, commitID)
}

// checkReservation returns the requested quantity of the reservation and
// refuses a stale generation or a settlement of the other kind.
func (f *resourceFinish) checkReservation(ref string) (int64, error) {
	events, _ := f.working.ParticipantResourceBudgetEvents.Value()
	reservation := events[reservationEventID(f.operation, ref)]
	requested, err := resourceFieldNumber(reservation.Requested)
	if err != nil {
		return 0, err
	}
	g, _ := reservation.ExecutionGeneration.Value()
	if reserveGeneration, gErr := g.Int64(); gErr != nil || reserveGeneration != f.generation {
		return 0, refuseResource(resourceStaleGeneration, f.policy)
	}
	_, _, other := f.transition()
	if _, exists := events[f.operation+":"+ref+":"+other]; exists {
		return 0, resourceReservationConflict()
	}
	return requested, nil
}

func (f *resourceFinish) retainedSettlement(ref, commitID string) (bool, error) {
	events, _ := f.working.ParticipantResourceBudgetEvents.Value()
	prior, found := events[commitID]
	if !found {
		return false, nil
	}
	raw, _ := prior.Measured.Value()
	var retained json.Number
	if !f.release && (json.Unmarshal(raw, &retained) != nil || retained != f.measured[ref]) {
		return false, resourceReservationConflict()
	}
	return true, nil
}

// settleBudgetState moves the reservation into use on the budget state and
// returns the generation and quantities that the pool allocation must match.
func (f *resourceFinish) settleBudgetState(ref, commitID string, amount, requested int64) (json.Number, int64, int64, error) {
	states, _ := f.working.ParticipantResourceBudgetStates.Value()
	state, found := states[ref]
	if !found {
		return "", 0, 0, resourceReservationConflict()
	}
	stateGeneration, _ := state.Generation.Value()
	gen, err := stateGeneration.Int64()
	if err != nil {
		return "", 0, 0, resourceReservationConflict()
	}
	if gen != f.generation {
		return "", 0, 0, refuseResource(resourceStaleGeneration, f.policy)
	}
	reserved, reservedErr := resourceFieldNumber(state.Reserved)
	used, usedErr := resourceFieldNumber(state.CumulativeUse)
	if reservedErr != nil || usedErr != nil || used > math.MaxInt64-amount || used+amount > 1_000_000_000_000_000_000 {
		return "", 0, 0, resourceReservationConflict()
	}
	priorEvidence, _ := state.EvidenceRefs.Value()
	for _, item := range f.evidence {
		if !slices.Contains(priorEvidence, item) {
			priorEvidence = append(priorEvidence, item)
		}
	}
	if err = errors.Join(setField(&state.Reserved, max(0, reserved-requested)), setField(&state.CumulativeUse, used+amount),
		setField(&state.LastEventRef, commitID), setField(&state.EvidenceRefs, priorEvidence)); err != nil {
		return "", 0, 0, err
	}
	states[ref] = state
	return stateGeneration, reserved, used, nil
}

// settlePoolAllocation applies the settlement to the one pool allocation of
// the ref. The allocation must agree with the budget state.
func (f *resourceFinish) settlePoolAllocation(ref string, stateGeneration json.Number, reserved, used, requested, amount int64) error {
	pools, _ := f.working.ParticipantResourcePoolStates.Value()
	matched := ""
	for key, pool := range pools {
		allocations, _ := pool.Allocations.Value()
		allocation, found := allocations[ref]
		if !found {
			continue
		}
		if matched != "" {
			return resourceReservationConflict()
		}
		matched = key
		poolGeneration, _ := allocation.Generation.Value()
		poolReserved, reservedErr := resourceFieldNumber(allocation.Reserved)
		poolUsed, usedErr := resourceFieldNumber(allocation.CumulativeUse)
		if reservedErr != nil || usedErr != nil || poolGeneration != stateGeneration || poolReserved != reserved || poolUsed != used {
			return resourceReservationConflict()
		}
		if err := errors.Join(setField(&allocation.Reserved, max(0, poolReserved-requested)), setField(&allocation.CumulativeUse, poolUsed+amount)); err != nil {
			return err
		}
		allocations[ref] = allocation
		if err := setField(&pool.Allocations, allocations); err != nil {
			return err
		}
		pools[key] = pool
	}
	if matched == "" {
		return resourceReservationConflict()
	}
	return nil
}

// appendSettlementEvent records the settlement event that succeeds the reservation.
func (f *resourceFinish) appendSettlementEvent(ref, commitID string) error {
	events, _ := f.working.ParticipantResourceBudgetEvents.Value()
	reservation := events[reservationEventID(f.operation, ref)]
	transition, disposition, _ := f.transition()
	var meter any = f.measured[ref]
	if f.release {
		meter = nil
	}
	priorID, _ := reservation.EventId.Value()
	committed := reservation
	if err := errors.Join(setField(&committed.EventId, commitID), setField(&committed.Transition, transition), setField(&committed.Disposition, disposition),
		setField(&committed.Measured, meter), setField(&committed.PredecessorEventRef, priorID), setField(&committed.EvidenceRefs, f.evidence)); err != nil {
		return err
	}
	events[commitID] = committed
	return nil
}

// staged writes the shared maps back and returns the working snapshot.
func (f *resourceFinish) staged() (binding.RuntimeSnapshotV1, error) {
	states, _ := f.working.ParticipantResourceBudgetStates.Value()
	pools, _ := f.working.ParticipantResourcePoolStates.Value()
	events, _ := f.working.ParticipantResourceBudgetEvents.Value()
	if err := errors.Join(setField(&f.working.ParticipantResourceBudgetStates, states), setField(&f.working.ParticipantResourcePoolStates, pools),
		setField(&f.working.ParticipantResourceBudgetEvents, events)); err != nil {
		return binding.RuntimeSnapshotV1{}, err
	}
	return f.working, nil
}

// errResourceVector marks an out-of-bound measured vector or missing evidence.
var errResourceVector = errors.New("resource vector")

// operationReservations returns the reserved budget refs of one operation and
// their policy. A repeated reservation is corrupt history.
func operationReservations[E any](events map[string]E, operation string) (map[string]bool, string, error) {
	expected := map[string]bool{}
	policy := ""
	for _, event := range events {
		document, err := transportObject(event)
		if err != nil {
			return nil, "", err
		}
		if document[keyOperationID] != operation || document[keyTransition] != transitionReserve {
			continue
		}
		ref, _ := document[keyBudgetStateRef].(string)
		if expected[ref] {
			return nil, "", resourceReservationConflict()
		}
		expected[ref] = true
		if text, _ := document[keyPolicyAddress].(string); policy == "" || text < policy {
			policy = text
		}
	}
	return expected, policy, nil
}

func operationCommitted[E any](events map[string]E, operation string) bool {
	for _, event := range events {
		document, err := transportObject(event)
		if err == nil && document[keyOperationID] == operation && document[keyTransition] == transitionCommit {
			return true
		}
	}
	return false
}

// checkResourceVector requires evidence and, for a commit, the exact bounded
// measured vector. The reference reports both as an invalid measurement.
func checkResourceVector[E any](events map[string]E, operation string, expected map[string]bool, measured map[string]json.Number, evidence []string, release bool) error {
	invalid := resourceReservationConflict()
	if !release {
		invalid = errResourceVector
	}
	if !distinctEvidence(evidence) {
		return invalid
	}
	if release {
		return nil
	}
	if len(measured) != len(expected) {
		return errResourceVector
	}
	for ref, value := range measured {
		amount, err := resourceQuantityNumber(value)
		if !expected[ref] || err != nil {
			return errResourceVector
		}
		limit, err := reservedQuantity(events[reservationEventID(operation, ref)])
		if err != nil {
			return err
		}
		if amount > limit {
			return errResourceVector
		}
	}
	return nil
}

// distinctEvidence requires at least one evidence reference and no repeats.
func distinctEvidence(evidence []string) bool {
	seen := make(map[string]bool, len(evidence))
	for _, ref := range evidence {
		if !resourceReference(ref) || seen[ref] {
			return false
		}
		seen[ref] = true
	}
	return len(evidence) != 0
}

// reservedQuantity returns the requested quantity of a reservation event.
func reservedQuantity(event any) (int64, error) {
	document, err := transportObject(event)
	if err != nil {
		return 0, err
	}
	requested, _ := document[keyRequested].(json.Number)
	return resourceQuantityNumber(requested)
}

// reservationEventID names the reservation event of one budget reference.
func reservationEventID(operation, ref string) string {
	return operation + ":" + ref + ":reserve"
}
