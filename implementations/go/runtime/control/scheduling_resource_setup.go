package control

import (
	"encoding/json"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func initializeSchedulingResources(before binding.RuntimeSnapshotV1, policies []scheduledPolicy, configured []binding.ParticipantResourcePoolCapacityV1, generation int64) (binding.RuntimeSnapshotV1, error) {
	if generation < 0 || admission.CheckTransportTree(before, snapshotLimits()) != nil {
		return before, resourceReservationConflict()
	}
	working, err := isolatedSnapshot(before)
	if err != nil {
		return before, err
	}
	if err = ensureResourceStateMaps(&working); err != nil {
		return before, err
	}
	setup := resourceSetup{working: working, configured: configured, generation: generation}
	for _, policy := range policies {
		if err = setup.initializePolicy(policy); err != nil {
			return before, err
		}
	}
	states, _ := setup.working.ParticipantResourceBudgetStates.Value()
	pools, _ := setup.working.ParticipantResourcePoolStates.Value()
	if err = setField(&setup.working.ParticipantResourceBudgetStates, states); err != nil {
		return before, err
	}
	if err = setField(&setup.working.ParticipantResourcePoolStates, pools); err != nil {
		return before, err
	}
	return setup.working, nil
}

// ensureResourceStateMaps gives the snapshot empty budget and pool state maps
// when it has none, so later writes share one map.
func ensureResourceStateMaps(working *binding.RuntimeSnapshotV1) error {
	if states, _ := working.ParticipantResourceBudgetStates.Value(); states == nil {
		if err := setField(&working.ParticipantResourceBudgetStates, map[string]any{}); err != nil {
			return err
		}
	}
	if pools, _ := working.ParticipantResourcePoolStates.Value(); pools == nil {
		return setField(&working.ParticipantResourcePoolStates, map[string]any{})
	}
	return nil
}

// resourceSetup installs the budget and pool states of the policy demands
// in one working snapshot. Its state maps are shared with the snapshot.
type resourceSetup struct {
	working    binding.RuntimeSnapshotV1
	configured []binding.ParticipantResourcePoolCapacityV1
	generation int64
}

func (r *resourceSetup) initializePolicy(policy scheduledPolicy) error {
	source, err := transportObject(policy.raw)
	if err != nil {
		return err
	}
	fairness, _ := source["resource_fairness"].(map[string]any)
	for _, demand := range schedulingObjects(source["resource_demands"]) {
		if err = r.initializeDemand(policy, fairness, demand); err != nil {
			return err
		}
	}
	return nil
}

func (r *resourceSetup) initializeDemand(policy scheduledPolicy, fairness, demand map[string]any) error {
	id, _ := demand[keyBudgetID].(string)
	if !validReference(id) {
		return resourceReservationConflict()
	}
	stateRef := policy.Address + ".resource-budget-state." + id
	selected, err := selectConfiguredPool(r.configured, demand, policy.Address)
	if err != nil {
		return err
	}
	if err = checkProtectedDemand(demand, selected, fairness, policy.Address); err != nil {
		return err
	}
	states, _ := r.working.ParticipantResourceBudgetStates.Value()
	if prior, found := states[stateRef]; found {
		if g, _ := prior.Generation.Value(); g != decimal(r.generation) {
			return refuseResource(resourceStateConflict, policy.Address)
		}
		return nil
	}
	return r.installDemand(policy.Address, id, stateRef, fairness, demand, selected)
}

// installDemand creates the budget state of a new demand and its allocation
// in the selected pool. A retained allocation must name the same policy,
// budget and protection.
func (r *resourceSetup) installDemand(policyAddress, id, stateRef string, fairness, demand, selected map[string]any) error {
	poolRef, err := schedulingPoolIdentity(selected)
	if err != nil {
		return err
	}
	states, _ := r.working.ParticipantResourceBudgetStates.Value()
	pools, _ := r.working.ParticipantResourcePoolStates.Value()
	pool, exists := pools[poolRef]
	if !exists {
		if err = encodeTo(newResourcePoolDocument(poolRef, selected), &pool); err != nil {
			return err
		}
	}
	state := states[stateRef]
	if err = encodeTo(newBudgetStateDocument(policyAddress, id, stateRef, demand, selected, r.generation), &state); err != nil {
		return err
	}
	allocations, _ := pool.Allocations.Value()
	if prior, found := allocations[stateRef]; found {
		protected, _ := prior.Protected.Value()
		priorPolicy, _ := prior.PolicyAddress.Value()
		budget, _ := prior.BudgetId.Value()
		if protected != fairness["protected"] || priorPolicy != policyAddress || budget != id {
			return refuseResource(resourcePoolConflict, policyAddress)
		}
	} else {
		allocation := allocations[stateRef]
		if err = encodeTo(newAllocationDocument(policyAddress, id, stateRef, fairness, r.generation), &allocation); err != nil {
			return err
		}
		allocations[stateRef] = allocation
	}
	if err = setField(&pool.Allocations, allocations); err != nil {
		return err
	}
	states[stateRef] = state
	pools[poolRef] = pool
	return nil
}

// selectConfiguredPool returns the one configured pool that matches the
// demand. A second match is a conflict and no match refuses the policy.
func selectConfiguredPool(configured []binding.ParticipantResourcePoolCapacityV1, demand map[string]any, policyAddress string) (map[string]any, error) {
	var selected map[string]any
	for _, pool := range configured {
		candidate, err := transportObject(pool)
		if err != nil {
			return nil, err
		}
		if !poolMatchesDemand(candidate, demand) {
			continue
		}
		if selected != nil {
			return nil, resourceReservationConflict()
		}
		selected = candidate
	}
	if selected == nil {
		return nil, refuseResource(resourceCapacityMissing, policyAddress)
	}
	return selected, nil
}

func poolMatchesDemand(candidate, demand map[string]any) bool {
	for _, key := range []string{keyPoolRef, keyOwnerKind, keyResourceKind, keyUnit, keyAccountingMode, keyMeterProfileRef} {
		if !sameWire(candidate[key], demand[key]) {
			return false
		}
	}
	return candidate[keyOwnerRef] == demand["owner_address"]
}

// checkProtectedDemand refuses a protected reservation larger than the
// protected capacity of the selected pool.
func checkProtectedDemand(demand, selected, fairness map[string]any, policyAddress string) error {
	reservation, ok := demand["reservation"].(json.Number)
	if !ok {
		return resourceReservationConflict()
	}
	amount, err := resourceQuantityNumber(reservation)
	if err != nil {
		return err
	}
	protectedCap, ok := selected["protected_capacity"].(json.Number)
	if !ok {
		return resourceReservationConflict()
	}
	protectedCapacity, err := resourceQuantityNumber(protectedCap)
	if err != nil {
		return err
	}
	if protected, _ := fairness["protected"].(bool); protected && amount > protectedCapacity {
		return refuseResource(resourceProtectedMissing, policyAddress)
	}
	return nil
}

func newResourcePoolDocument(poolRef string, selected map[string]any) map[string]any {
	document := map[string]any{"pool_state_ref": poolRef, "allocations": map[string]any{}}
	for _, key := range []string{keyPoolRef, keyOwnerKind, keyOwnerRef, keyResourceKind, keyUnit, keyAccountingMode, keyMeterProfileRef, "capacity", "protected_capacity", "fairness_policy", "priority_classes", "borrowing", "reclaim", "max_queue_ticks", "starvation_bound_ticks"} {
		document[key] = selected[key]
	}
	return document
}

func newBudgetStateDocument(policyAddress, id, stateRef string, demand, selected map[string]any, generation int64) map[string]any {
	document := map[string]any{keySchemaVersion: "participant-resource-budget-state/v1", "state_ref": stateRef, keyBudgetID: id, keyPolicyAddress: policyAddress, keyOwnerRef: demand["owner_address"], keyGeneration: generation, "configured_capacity": selected["capacity"], keyReserved: 0, keyCurrentUse: 0, keyCumulativeUse: 0, "throttled": 0, stateRejected: 0, "reconciliation_status": boundaryReconciled, "last_event_ref": "initial:" + stateRef, keyEvidenceRefs: []string{}}
	for _, key := range []string{keyOwnerKind, keyPoolRef, keyResourceKind, keyUnit, keyAccountingMode, keyMeterProfileRef, "reset", "limit"} {
		document[key] = demand[key]
	}
	return document
}

func newAllocationDocument(policyAddress, id, stateRef string, fairness map[string]any, generation int64) map[string]any {
	document := map[string]any{keyBudgetStateRef: stateRef, keyPolicyAddress: policyAddress, keyBudgetID: id, keyGeneration: generation, keyReserved: 0, keyCurrentUse: 0, keyCumulativeUse: 0}
	for _, key := range []string{"priority_class", "weight", "protected", "borrowing", "reclaim", "max_queue_ticks", "starvation_bound_ticks"} {
		document[key] = fairness[key]
	}
	return document
}

// Pool identities use Python's compact tuple encoding. Profile coordinates keep
// the existing model field order; other canonical digests use sorted keys.
func schedulingPoolIdentity(pool map[string]any) (string, error) {
	parts := make([]string, 0, 7)
	for _, key := range []string{keyPoolRef, keyOwnerKind, keyOwnerRef, keyResourceKind, keyUnit, keyAccountingMode, keyMeterProfileRef} {
		var part string
		var err error
		if coordinate, ok := pool[key].(map[string]any); ok && key == keyResourceKind {
			part, err = profileCoordinateTuple(coordinate)
		} else {
			part, err = poolIdentityString(pool[key])
		}
		if err != nil {
			return "", err
		}
		parts = append(parts, part)
	}
	return "participant-resource-pool:" + digest.SHA256([]byte("["+strings.Join(parts, ",")+"]")), nil
}

// profileCoordinateTuple encodes a profile coordinate in the model field order.
func profileCoordinateTuple(coordinate map[string]any) (string, error) {
	members := make([]string, 0, 5)
	for _, field := range []string{"namespace", "authority", keyProfileID, keyRevision, "definition_digest"} {
		encoded, err := poolIdentityString(coordinate[field])
		if err != nil {
			return "", err
		}
		members = append(members, "\""+field+"\":"+encoded)
	}
	return "{" + strings.Join(members, ",") + "}", nil
}

// poolIdentityString encodes one text member. Any other value is a conflict.
func poolIdentityString(value any) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", resourceReservationConflict()
	}
	return schedulingJSONString(text)
}

func schedulingJSONString(text string) (string, error) {
	raw, err := json.Marshal(text)
	if err != nil {
		return "", err
	}
	encoded, err := canonjson.Sorted(raw, true)
	return string(encoded), err
}
