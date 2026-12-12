package control

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

// reconcileSchedulingResources starts a new resource generation at a shared
// time segment boundary, as the reference does at a shared-time reset.
func reconcileSchedulingResources(before binding.RuntimeSnapshotV1, policy string, generation, next int64, evidence []string) (binding.RuntimeSnapshotV1, error) {
	if generation < 0 || next <= generation || !resourceReference(policy) || admission.CheckTransportTree(before, snapshotLimits()) != nil || admission.CheckTransportTree(evidence, snapshotLimits()) != nil {
		return before, resourceReservationConflict()
	}
	for _, ref := range evidence {
		if !resourceReference(ref) {
			return before, resourceReservationConflict()
		}
	}
	working, err := isolatedSnapshot(before)
	if err != nil {
		return before, err
	}
	if err = ensureResourceEvents(&working); err != nil {
		return before, err
	}
	reconcile := resourceReconcile{working: working, policy: policy, generation: generation, next: next, evidence: evidence}
	states, _ := working.ParticipantResourceBudgetStates.Value()
	for ref, state := range states {
		if scope, _ := state.PolicyAddress.Value(); scope != policy {
			continue
		}
		if err = reconcile.reconcileState(ref); err != nil {
			return before, err
		}
	}
	pools, _ := working.ParticipantResourcePoolStates.Value()
	events, _ := working.ParticipantResourceBudgetEvents.Value()
	if err = errors.Join(setField(&working.ParticipantResourceBudgetStates, states), setField(&working.ParticipantResourcePoolStates, pools),
		setField(&working.ParticipantResourceBudgetEvents, events)); err != nil {
		return before, err
	}
	return working, nil
}

// resourceReconcile moves the budget states of one policy to the next
// generation. Its state, pool and event maps are shared with the snapshot.
type resourceReconcile struct {
	working          binding.RuntimeSnapshotV1
	policy           string
	generation, next int64
	evidence         []string
}

// reconcileState resets one budget state and its pool allocation and records
// the reconcile event. The state and allocation must agree first.
func (r *resourceReconcile) reconcileState(ref string) error {
	states, _ := r.working.ParticipantResourceBudgetStates.Value()
	state := states[ref]
	g, err := resourceFieldNumber(state.Generation)
	if err != nil {
		return err
	}
	if g != r.generation {
		return refuseResource(resourceStaleGeneration, r.policy)
	}
	document, err := transportObject(state)
	if err != nil {
		return err
	}
	poolID, err := schedulingPoolIdentity(document)
	if err != nil {
		return err
	}
	if err = r.checkAllocation(poolID, ref); err != nil {
		return err
	}
	id := fmt.Sprintf("reconcile:%s:%d:%s", r.policy, r.next, ref)
	prior, _ := state.LastEventRef.Value()
	refs, _ := state.EvidenceRefs.Value()
	for _, value := range r.evidence {
		if !slices.Contains(refs, value) {
			refs = append(refs, value)
		}
	}
	reset, _ := state.Reset.Value()
	changes := map[string]any{keyGeneration: r.next, keyReserved: 0, "reconciliation_status": boundaryReconciled, "last_event_ref": id, keyEvidenceRefs: refs}
	if reset == boundaryTimeSegment {
		changes[keyCurrentUse] = 0
		changes[keyCumulativeUse] = 0
	}
	maps.Copy(document, changes)
	if err = encodeTo(document, &state); err != nil {
		return err
	}
	if err = r.resetAllocation(poolID, ref, document); err != nil {
		return err
	}
	if err = r.appendReconcileEvent(id, ref, prior, document); err != nil {
		return err
	}
	states[ref] = state
	return nil
}

// checkAllocation requires the pool allocation of the ref to match its budget state.
func (r *resourceReconcile) checkAllocation(poolID, ref string) error {
	states, _ := r.working.ParticipantResourceBudgetStates.Value()
	pools, _ := r.working.ParticipantResourcePoolStates.Value()
	state := states[ref]
	pool, found := pools[poolID]
	if !found {
		return resourceReservationConflict()
	}
	allocations, _ := pool.Allocations.Value()
	allocation, found := allocations[ref]
	if !found {
		return resourceReservationConflict()
	}
	allocated, err := resourceFieldNumber(allocation.Generation)
	if err != nil || allocated != r.generation || !sameWire(allocation.Reserved, state.Reserved) || !sameWire(allocation.CurrentUse, state.CurrentUse) || !sameWire(allocation.CumulativeUse, state.CumulativeUse) {
		return resourceReservationConflict()
	}
	return nil
}

// resetAllocation copies the reset quantities of the budget state into its pool allocation.
func (r *resourceReconcile) resetAllocation(poolID, ref string, document map[string]any) error {
	pools, _ := r.working.ParticipantResourcePoolStates.Value()
	pool := pools[poolID]
	allocations, _ := pool.Allocations.Value()
	allocation := allocations[ref]
	allocationDocument, err := transportObject(allocation)
	if err != nil {
		return err
	}
	for _, key := range []string{keyGeneration, keyReserved, keyCurrentUse, keyCumulativeUse} {
		allocationDocument[key] = document[key]
	}
	if err = encodeTo(allocationDocument, &allocation); err != nil {
		return err
	}
	allocations[ref] = allocation
	if err = setField(&pool.Allocations, allocations); err != nil {
		return err
	}
	pools[poolID] = pool
	return nil
}

func (r *resourceReconcile) appendReconcileEvent(id, ref string, prior any, document map[string]any) error {
	events, _ := r.working.ParticipantResourceBudgetEvents.Value()
	event := events[id]
	operation := fmt.Sprintf("reconcile:%s:%d", r.policy, r.next)
	body := map[string]any{keySchemaVersion: resourceBudgetEventV1, keyEventID: id, keyOperationID: operation, keyBudgetStateRef: ref, keyBudgetID: document[keyBudgetID], keyPolicyAddress: r.policy, keyOwnerRef: document[keyOwnerRef], keyPoolRef: document[keyPoolRef], keyExecutionGeneration: r.next, keyTransition: "reconcile", keyDisposition: boundaryReconciled, keyRequested: 0, accountingMeasured: 0, keyResourceKind: document[keyResourceKind], keyUnit: document[keyUnit], keyMeterProfileRef: document[keyMeterProfileRef], keyPredecessorEventRef: prior, keyEvidenceRefs: r.evidence}
	if err := encodeTo(body, &event); err != nil {
		return err
	}
	events[id] = event
	return nil
}
