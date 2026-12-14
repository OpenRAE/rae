package control

import (
	"encoding/json"
	"errors"
	"math/big"
	"slices"
	"unicode/utf8"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

type resourceReservationDemand struct {
	StateRef string
	Amount   json.Number
}

func resourceReservationConflict() error {
	return fault.New(fault.Conflict, "runtime-participant-resource-conflict", nil)
}

// Resource quantities have the published bound, including during arithmetic.
func resourceQuantityNumber(number json.Number) (int64, error) {
	n, ok := new(big.Int).SetString(string(number), 10)
	if !ok || n.Sign() < 0 || !n.IsInt64() || n.Cmp(big.NewInt(1_000_000_000_000_000_000)) > 0 {
		return 0, resourceReservationConflict()
	}
	return n.Int64(), nil
}

func resourceFieldNumber(field binding.Field[json.Number]) (int64, error) {
	n, present := field.Value()
	if !present || field.Null() {
		return 0, resourceReservationConflict()
	}
	return resourceQuantityNumber(n)
}

func resourceUsage(mode string, current, cumulative int64) int64 {
	if mode == "reservable_gauge" || mode == "lease" {
		return current
	}
	return cumulative
}

// boundedResourceDemands reports whether the demand vector fits the
// snapshot byte and transport limits.
func boundedResourceDemands(demands []resourceReservationDemand) bool {
	bytesLeft := snapshotLimits().MaxBytes
	for _, demand := range demands {
		cost := len(demand.StateRef) + len(demand.Amount) + 8
		if cost > bytesLeft || admission.CheckTransportTree(map[string]any{"state_ref": demand.StateRef, "amount": demand.Amount}, snapshotLimits()) != nil {
			return false
		}
		bytesLeft -= cost
	}
	return true
}

// reserveAll reserves each distinct demand and counts the replayed ones. It
// returns the demand that a capacity throttle refused.
func (l *resourceLedger) reserveAll(demands []resourceReservationDemand) (int, *resourceReservationDemand, error) {
	seen := make(map[string]bool, len(demands))
	replayed := 0
	for _, demand := range demands {
		if seen[demand.StateRef] {
			return 0, nil, resourceReservationConflict()
		}
		seen[demand.StateRef] = true
		replay, err := l.reserve(demand)
		if err != nil {
			if finding, refused := resourceRefusalOf(err); refused && finding.Code == resourceThrottled {
				return 0, &demand, err
			}
			return 0, nil, err
		}
		if replay {
			replayed++
		}
	}
	return replayed, nil, nil
}

// reserveSchedulingResources stages one complete vector on a detached snapshot.
// Capacity refusals retain throttle evidence without any partial reservation.
// Expected refusals carry the published resource diagnostic.
func reserveSchedulingResources(before binding.RuntimeSnapshotV1, policy string, demands []resourceReservationDemand, operation string, generation int64) (binding.RuntimeSnapshotV1, error) {
	if admission.CheckTransportTree(before, snapshotLimits()) != nil || !resourceReference(operation) || !resourceReference(policy) || generation < 0 {
		return before, resourceReservationConflict()
	}
	if !boundedResourceDemands(demands) {
		return before, resourceReservationConflict()
	}
	working, err := isolatedSnapshot(before)
	if err != nil {
		return before, err
	}
	if len(demands) == 0 {
		return working, nil
	}
	if err = ensureResourceEvents(&working); err != nil {
		return before, err
	}
	ledger := resourceLedger{working: &working, policy: policy, operation: operation, generation: generation}
	replayed, throttled, err := ledger.reserveAll(demands)
	if throttled != nil {
		return throttleSchedulingResources(before, policy, *throttled, operation, generation)
	}
	if err != nil {
		return before, err
	}
	// A mixed old/new vector indicates incomplete or corrupt atomic history.
	if replayed != 0 && replayed != len(demands) {
		return before, resourceReservationConflict()
	}
	if replayed == len(demands) {
		return before, nil
	}
	return working, nil
}

// resourceLedger stages reservations of one operation on a detached
// snapshot. Row maps are shared with the snapshot, so writes stay staged there.
type resourceLedger struct {
	working           *binding.RuntimeSnapshotV1
	policy, operation string
	generation        int64
}

// retainedReservation reports whether the operation already reserved the
// demand. A retained reservation with other values is a conflict.
func (l *resourceLedger) retainedReservation(eventID string, demand resourceReservationDemand) (bool, error) {
	events, _ := l.working.ParticipantResourceBudgetEvents.Value()
	old, found := events[eventID]
	if !found {
		return false, nil
	}
	requested, _ := old.Requested.Value()
	op, _ := old.OperationId.Value()
	g, _ := old.ExecutionGeneration.Value()
	ref, _ := old.BudgetStateRef.Value()
	transition, _ := old.Transition.Value()
	if requested != demand.Amount || op != l.operation || g != decimal(l.generation) || ref != demand.StateRef || transition != transitionReserve {
		return false, resourceReservationConflict()
	}
	return true, nil
}

// budgetHeadroom returns the reserved quantity of the budget state. The
// amount must fit both the budget limit and the configured capacity.
func (l *resourceLedger) budgetHeadroom(stateRef, mode string, amount int64) (int64, error) {
	states, _ := l.working.ParticipantResourceBudgetStates.Value()
	state := states[stateRef]
	reserved, reservedErr := resourceFieldNumber(state.Reserved)
	current, currentErr := resourceFieldNumber(state.CurrentUse)
	cumulative, usedErr := resourceFieldNumber(state.CumulativeUse)
	limit, limitErr := resourceFieldNumber(state.Limit)
	capacity, capacityErr := resourceFieldNumber(state.ConfiguredCapacity)
	if errors.Join(reservedErr, currentErr, usedErr, limitErr, capacityErr) != nil {
		return 0, resourceReservationConflict()
	}
	use := resourceUsage(mode, current, cumulative)
	if use > limit || reserved > limit-use || amount > limit-use-reserved || use > capacity || reserved > capacity-use || amount > capacity-use-reserved {
		return 0, refuseResource(resourceThrottled, l.policy)
	}
	return reserved, nil
}

// reserve stages one demand. It checks the budget state, then its physical
// pool, then capacity, in the reference order. It reports a valid replay.
func (l *resourceLedger) reserve(demand resourceReservationDemand) (bool, error) {
	amount, err := resourceQuantityNumber(demand.Amount)
	if err != nil {
		return false, err
	}
	states, _ := l.working.ParticipantResourceBudgetStates.Value()
	state, found := states[demand.StateRef]
	if !found {
		return false, refuseResource(resourceStateMissing, l.policy)
	}
	stateRef, _ := state.StateRef.Value()
	stateGeneration, _ := state.Generation.Value()
	gen, err := stateGeneration.Int64()
	if stateRef != demand.StateRef || err != nil {
		return false, resourceReservationConflict()
	}
	if gen != l.generation {
		return false, refuseResource(resourceStaleGeneration, l.policy)
	}
	eventID := l.operation + ":" + demand.StateRef + ":reserve"
	if retained, retainErr := l.retainedReservation(eventID, demand); retainErr != nil || retained {
		return retained, retainErr
	}
	mode, _ := state.AccountingMode.Value()
	if !slices.Contains([]string{"reservable_gauge", "lease", "windowed_counter", "cumulative_counter", "growth_counter"}, mode) {
		return false, resourceReservationConflict()
	}
	key, err := l.physicalPool(demand.StateRef)
	if err != nil {
		return false, err
	}
	reserved, err := l.budgetHeadroom(demand.StateRef, mode, amount)
	if err != nil {
		return false, err
	}
	if err = l.reservePool(key, demand.StateRef, amount); err != nil {
		return false, err
	}
	return false, l.recordReservation(demand, eventID, reserved+amount)
}

// physicalPool returns the one pool row that holds the budget's allocation.
func (l *resourceLedger) physicalPool(stateRef string) (string, error) {
	states, _ := l.working.ParticipantResourceBudgetStates.Value()
	state := states[stateRef]
	poolRef, _ := state.PoolRef.Value()
	ownerKind, _ := state.OwnerKind.Value()
	ownerRef, _ := state.OwnerRef.Value()
	unit, _ := state.Unit.Value()
	meter, _ := state.MeterProfileRef.Value()
	kind, _ := state.ResourceKind.Value()
	mode, _ := state.AccountingMode.Value()
	pools, _ := l.working.ParticipantResourcePoolStates.Value()
	matched := ""
	for key, pool := range pools {
		ref, _ := pool.PoolRef.Value()
		owner, _ := pool.OwnerRef.Value()
		ownerType, _ := pool.OwnerKind.Value()
		poolUnit, _ := pool.Unit.Value()
		poolMeter, _ := pool.MeterProfileRef.Value()
		poolMode, _ := pool.AccountingMode.Value()
		poolKind, _ := pool.ResourceKind.Value()
		if ref != poolRef || owner != ownerRef || ownerType != ownerKind || poolUnit != unit || poolMeter != meter || poolMode != mode || !sameWire(kind, poolKind) {
			continue
		}
		if matched != "" {
			return "", resourceReservationConflict()
		}
		matched = key
	}
	if matched == "" {
		return "", refuseResource(resourcePoolStateMissing, l.policy)
	}
	return matched, nil
}

// reservePool applies the physical-pool share and protected-capacity rules.
// poolOccupancy returns the held and reserved total of the pool and the part
// that unprotected allocations hold. Each allocation must fit the capacity.
func (l *resourceLedger) poolOccupancy(key, mode string, capacity int64) (int64, int64, error) {
	pools, _ := l.working.ParticipantResourcePoolStates.Value()
	pool := pools[key]
	allocations, _ := pool.Allocations.Value()
	var total, unprotected int64
	for _, entry := range allocations {
		r, reservedErr := resourceFieldNumber(entry.Reserved)
		c, currentErr := resourceFieldNumber(entry.CurrentUse)
		u, usedErr := resourceFieldNumber(entry.CumulativeUse)
		held := resourceUsage(mode, c, u)
		if reservedErr != nil || currentErr != nil || usedErr != nil || held > capacity || r > capacity-held || total > capacity-held-r {
			return 0, 0, resourceReservationConflict()
		}
		total += held + r
		if protected, _ := entry.Protected.Value(); !protected {
			unprotected += held + r
		}
	}
	return total, unprotected, nil
}

// matchedAllocation returns the reserved quantity of the pool allocation. The
// allocation must agree with its budget state.
func (l *resourceLedger) matchedAllocation(key, stateRef string) (int64, error) {
	states, _ := l.working.ParticipantResourceBudgetStates.Value()
	state := states[stateRef]
	pools, _ := l.working.ParticipantResourcePoolStates.Value()
	allocations, _ := pools[key].Allocations.Value()
	allocation := allocations[stateRef]
	reserved, _ := resourceFieldNumber(state.Reserved)
	current, _ := resourceFieldNumber(state.CurrentUse)
	cumulative, _ := resourceFieldNumber(state.CumulativeUse)
	stateGeneration, _ := state.Generation.Value()
	prior, reservedErr := resourceFieldNumber(allocation.Reserved)
	priorCurrent, currentErr := resourceFieldNumber(allocation.CurrentUse)
	priorUse, usedErr := resourceFieldNumber(allocation.CumulativeUse)
	allocationGeneration, _ := allocation.Generation.Value()
	if reservedErr != nil || currentErr != nil || usedErr != nil || prior != reserved || priorCurrent != current || priorUse != cumulative || allocationGeneration != stateGeneration {
		return 0, resourceReservationConflict()
	}
	return prior, nil
}

func (l *resourceLedger) reservePool(key, stateRef string, amount int64) error {
	states, _ := l.working.ParticipantResourceBudgetStates.Value()
	state := states[stateRef]
	pools, _ := l.working.ParticipantResourcePoolStates.Value()
	pool := pools[key]
	mode, _ := state.AccountingMode.Value()
	allocations, _ := pool.Allocations.Value()
	allocation, found := allocations[stateRef]
	if !found {
		return resourceReservationConflict()
	}
	capacity, e1 := resourceFieldNumber(pool.Capacity)
	protectedCap, e2 := resourceFieldNumber(pool.ProtectedCapacity)
	if e1 != nil || e2 != nil || protectedCap > capacity {
		return resourceReservationConflict()
	}
	total, unprotected, err := l.poolOccupancy(key, mode, capacity)
	if err != nil {
		return err
	}
	protected, _ := allocation.Protected.Value()
	if amount > capacity-total || !protected && (unprotected > capacity-protectedCap || amount > capacity-protectedCap-unprotected) {
		return refuseResource(resourceThrottled, l.policy)
	}
	prior, err := l.matchedAllocation(key, stateRef)
	if err != nil {
		return err
	}
	if err := setField(&allocation.Reserved, prior+amount); err != nil {
		return err
	}
	allocations[stateRef] = allocation
	if err := setField(&pool.Allocations, allocations); err != nil {
		return err
	}
	pools[key] = pool
	return nil
}

func (l *resourceLedger) recordReservation(demand resourceReservationDemand, eventID string, reserved int64) error {
	states, _ := l.working.ParticipantResourceBudgetStates.Value()
	state := states[demand.StateRef]
	previous, _ := state.LastEventRef.Value()
	policy, _ := state.PolicyAddress.Value()
	budget, _ := state.BudgetId.Value()
	poolRef, _ := state.PoolRef.Value()
	ownerRef, _ := state.OwnerRef.Value()
	unit, _ := state.Unit.Value()
	meter, _ := state.MeterProfileRef.Value()
	kind, _ := state.ResourceKind.Value()
	events, _ := l.working.ParticipantResourceBudgetEvents.Value()
	event := events[eventID]
	body, err := json.Marshal(map[string]any{keySchemaVersion: resourceBudgetEventV1, keyEventID: eventID, keyOperationID: l.operation, keyBudgetStateRef: demand.StateRef, keyBudgetID: budget, keyPolicyAddress: policy, keyOwnerRef: ownerRef, keyPoolRef: poolRef, keyExecutionGeneration: l.generation, keyTransition: transitionReserve, keyDisposition: keyReserved, keyRequested: demand.Amount, accountingMeasured: nil, keyResourceKind: kind, keyUnit: unit, keyMeterProfileRef: meter, keyPredecessorEventRef: previous, keyEvidenceRefs: []string{}})
	if err != nil || json.Unmarshal(body, &event) != nil {
		return resourceReservationConflict()
	}
	events[eventID] = event
	if err = setField(&state.Reserved, reserved); err != nil {
		return err
	}
	if err = setField(&state.LastEventRef, eventID); err != nil {
		return err
	}
	states[demand.StateRef] = state
	return nil
}

func ensureResourceEvents(snapshot *binding.RuntimeSnapshotV1) error {
	if events, _ := snapshot.ParticipantResourceBudgetEvents.Value(); events == nil {
		return setField(&snapshot.ParticipantResourceBudgetEvents, map[string]any{})
	}
	return nil
}

func throttleSchedulingResources(before binding.RuntimeSnapshotV1, policy string, demand resourceReservationDemand, operation string, generation int64) (binding.RuntimeSnapshotV1, error) {
	working, err := isolatedSnapshot(before)
	if err != nil {
		return before, err
	}
	if err = ensureResourceEvents(&working); err != nil {
		return before, err
	}
	states, _ := working.ParticipantResourceBudgetStates.Value()
	events, _ := working.ParticipantResourceBudgetEvents.Value()
	state, found := states[demand.StateRef]
	if !found {
		return before, resourceReservationConflict()
	}
	throttled, err := resourceFieldNumber(state.Throttled)
	if err != nil {
		return before, err
	}
	throttled, err = schedulingAdd(throttled, 1)
	if err != nil || throttled > 1_000_000_000_000_000_000 {
		return before, resourceReservationConflict()
	}
	id := operation + ":" + demand.StateRef + ":throttle"
	// A throttle event is recorded once for each operation and budget.
	if _, exists := events[id]; exists {
		return before, resourceReservationConflict()
	}
	document, err := transportObject(state)
	if err != nil {
		return before, err
	}
	event := events[id]
	payload := map[string]any{keySchemaVersion: resourceBudgetEventV1, keyEventID: id, keyOperationID: operation, keyBudgetStateRef: demand.StateRef, keyBudgetID: document[keyBudgetID], keyPolicyAddress: document[keyPolicyAddress], keyOwnerRef: document[keyOwnerRef], keyPoolRef: document[keyPoolRef], keyExecutionGeneration: generation, keyTransition: "throttle", keyDisposition: "throttled", keyRequested: demand.Amount, accountingMeasured: nil, keyResourceKind: document[keyResourceKind], keyUnit: document[keyUnit], keyMeterProfileRef: document[keyMeterProfileRef], keyPredecessorEventRef: document["last_event_ref"], keyEvidenceRefs: []string{}}
	if err = encodeTo(payload, &event); err != nil {
		return before, err
	}
	events[id] = event
	if err = errors.Join(setField(&state.Throttled, throttled), setField(&state.LastEventRef, id)); err != nil {
		return before, err
	}
	states[demand.StateRef] = state
	if err = errors.Join(setField(&working.ParticipantResourceBudgetStates, states), setField(&working.ParticipantResourceBudgetEvents, events)); err != nil {
		return before, err
	}
	return working, refuseResource(resourceThrottled, policy)
}

func resourceReference(text string) bool {
	return text != "" && len(text) <= snapshotLimits().MaxBytes && utf8.ValidString(text)
}
