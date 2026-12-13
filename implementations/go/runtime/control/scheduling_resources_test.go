package control

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func resourceVectorFixture(t *testing.T) binding.RuntimeSnapshotV1 {
	t.Helper()
	var snapshot binding.RuntimeSnapshotV1
	raw := `{"participant_resource_budget_states":{"policy.resource-budget-state.a":{"state_ref":"policy.resource-budget-state.a","policy_address":"policy","budget_id":"a","generation":3,"throttled":0,"limit":10,"configured_capacity":10,"reserved":0,"current_use":0,"cumulative_use":0,"accounting_mode":"reservable_gauge","pool_ref":"shared","owner_kind":"participant","owner_ref":"participant.behavior.worker","resource_kind":"concurrent_actions","unit":"actions","meter_profile_ref":"raes.concurrent-action/v1"},"policy.resource-budget-state.b":{"state_ref":"policy.resource-budget-state.b","policy_address":"policy","budget_id":"b","generation":3,"throttled":0,"limit":1,"configured_capacity":10,"reserved":0,"current_use":0,"cumulative_use":0,"accounting_mode":"reservable_gauge","pool_ref":"shared","owner_kind":"participant","owner_ref":"participant.behavior.worker","resource_kind":"concurrent_actions","unit":"actions","meter_profile_ref":"raes.concurrent-action/v1"}},"participant_resource_pool_states":{"pool":{"pool_ref":"shared","owner_kind":"participant","owner_ref":"participant.behavior.worker","resource_kind":"concurrent_actions","unit":"actions","accounting_mode":"reservable_gauge","meter_profile_ref":"raes.concurrent-action/v1","capacity":10,"protected_capacity":2,"allocations":{"policy.resource-budget-state.a":{"generation":3,"reserved":0,"current_use":0,"cumulative_use":0,"protected":false},"policy.resource-budget-state.b":{"generation":3,"reserved":0,"current_use":0,"cumulative_use":0,"protected":false}}}}}`
	if err := json.Unmarshal([]byte(raw), &snapshot); err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func TestSchedulingResourcesReserveCompleteVector(t *testing.T) {
	before := resourceVectorFixture(t)
	demands := []resourceReservationDemand{{"policy.resource-budget-state.a", json.Number("2")}, {"policy.resource-budget-state.b", json.Number("2")}}
	after, err := reserveSchedulingResources(before, "policy", demands, "action-1", 3)
	if err == nil {
		t.Fatal("a rejected vector retained a partial reservation")
	}
	retained, _ := after.ParticipantResourceBudgetStates.Value()
	for _, state := range retained {
		reserved, _ := state.Reserved.Value()
		if reserved != "0" {
			t.Fatal("rejected vector retained a partial reservation")
		}
	}
	states, _ := before.ParticipantResourceBudgetStates.Value()
	n, _ := states[demands[0].StateRef].Reserved.Value()
	if n != "0" {
		t.Fatal("reservation mutated the input snapshot")
	}
	demands[1].Amount = "1"
	after, err = reserveSchedulingResources(before, "policy", demands, "action-1", 3)
	if err != nil {
		t.Fatal(err)
	}
	states, _ = after.ParticipantResourceBudgetStates.Value()
	n, _ = states[demands[0].StateRef].Reserved.Value()
	if n != "2" {
		t.Fatalf("reserved=%v", n)
	}
	replay, err := reserveSchedulingResources(after, "policy", demands, "action-1", 3)
	if err != nil || !sameWire(replay, after) {
		t.Fatalf("reservation replay changed state: %v", err)
	}
	if _, err = reserveSchedulingResources(after, "policy", demands, "action-2", 2); err == nil {
		t.Fatal("stale generation reserved resources")
	}
}

func TestSchedulingResourcesProtectPhysicalCapacity(t *testing.T) {
	before := resourceVectorFixture(t)
	demands := []resourceReservationDemand{{"policy.resource-budget-state.a", json.Number("9")}}
	if _, err := reserveSchedulingResources(before, "policy", demands, "unprotected", 3); err == nil {
		t.Fatal("unprotected allocation consumed protected capacity")
	}
	demands[0].Amount = "8"
	after, err := reserveSchedulingResources(before, "policy", demands, "unprotected", 3)
	if err != nil {
		t.Fatal(err)
	}
	demands[0].Amount = "1"
	if _, err := reserveSchedulingResources(after, "policy", demands, "another", 3); err == nil {
		t.Fatal("shared pool overcommitted")
	}
}

type schedulingResourceReference struct {
	Policy       json.RawMessage           `json:"policy"`
	Pools        []json.RawMessage         `json:"pools"`
	Initialized  binding.RuntimeSnapshotV1 `json:"initialized"`
	Reserved     binding.RuntimeSnapshotV1 `json:"reserved"`
	Committed    binding.RuntimeSnapshotV1 `json:"committed"`
	Released     binding.RuntimeSnapshotV1 `json:"released"`
	Reconciled   binding.RuntimeSnapshotV1 `json:"reconciled"`
	Throttled    binding.RuntimeSnapshotV1 `json:"throttled"`
	Measurements map[string]json.Number    `json:"measurements"`
}

func readSchedulingResourceReference(t *testing.T) schedulingResourceReference {
	t.Helper()
	raw, err := os.ReadFile("testdata/scheduling-resources.json")
	if err != nil {
		t.Fatal(err)
	}
	var ref schedulingResourceReference
	if err = json.Unmarshal(raw, &ref); err != nil {
		t.Fatal(err)
	}
	return ref
}

func TestSchedulingResourcesMatchReferenceReservation(t *testing.T) {
	ref := readSchedulingResourceReference(t)
	var policy struct {
		Address string `json:"address"`
		Demands []struct {
			ID     string      `json:"budget_id"`
			Amount json.Number `json:"reservation"`
		} `json:"resource_demands"`
	}
	if err := json.Unmarshal(ref.Policy, &policy); err != nil {
		t.Fatal(err)
	}
	demands := make([]resourceReservationDemand, 0, len(policy.Demands))
	for _, demand := range policy.Demands {
		demands = append(demands, resourceReservationDemand{policy.Address + ".resource-budget-state." + demand.ID, demand.Amount})
	}
	after, err := reserveSchedulingResources(ref.Initialized, resourcePolicy, demands, "action-1", 3)
	if err != nil || !sameWire(after, ref.Reserved) {
		t.Fatalf("reference reservation differs: %v", err)
	}
}

func TestSchedulingResourcesMatchMeasuredSettlement(t *testing.T) {
	ref := readSchedulingResourceReference(t)
	after, err := settleSchedulingResources(ref.Reserved, "action-1", 3, ref.Measurements, []string{"evidence.resource-meter.action-1"})
	if err != nil || !sameWire(after, ref.Committed) {
		t.Fatalf("reference settlement differs: %v", err)
	}
	if _, err = settleSchedulingResources(ref.Reserved, "action-1", 4, ref.Measurements, []string{"evidence.resource-meter.action-1"}); err == nil {
		t.Fatal("stale settlement accepted")
	}
	delete(ref.Measurements, "missing")
	for key := range ref.Measurements {
		delete(ref.Measurements, key)
		break
	}
	if _, err = settleSchedulingResources(ref.Reserved, "action-1", 3, ref.Measurements, []string{"evidence.resource-meter.action-1"}); err == nil {
		t.Fatal("incomplete vector settled")
	}
}

func TestSchedulingResourcesInitializeCanonicalPools(t *testing.T) {
	ref := readSchedulingResourceReference(t)
	before, err := isolatedSnapshot(ref.Initialized)
	if err != nil {
		t.Fatal(err)
	}
	if err = setField(&before.ParticipantResourceBudgetStates, map[string]any{}); err != nil {
		t.Fatal(err)
	}
	if err = setField(&before.ParticipantResourcePoolStates, map[string]any{}); err != nil {
		t.Fatal(err)
	}
	var policy scheduledPolicy
	if err = json.Unmarshal(ref.Policy, &policy); err != nil {
		t.Fatal(err)
	}
	policy.raw = ref.Policy
	pools := make([]binding.ParticipantResourcePoolCapacityV1, len(ref.Pools))
	for i, raw := range ref.Pools {
		if err = json.Unmarshal(raw, &pools[i]); err != nil {
			t.Fatal(err)
		}
	}
	after, err := initializeSchedulingResources(before, []scheduledPolicy{policy}, pools, 3)
	if err != nil || !sameWire(after, ref.Initialized) {
		t.Fatalf("resource initialization differs: %v", err)
	}
	after, err = initializeSchedulingResources(after, []scheduledPolicy{policy}, pools, 3)
	if err != nil || !sameWire(after, ref.Initialized) {
		t.Fatalf("resource initialization replay differs: %v", err)
	}
	if _, err = initializeSchedulingResources(after, []scheduledPolicy{policy}, pools, 4); err == nil {
		t.Fatal("resource generation silently replaced")
	}
}

func TestSchedulingResourcesReleaseMatchesReference(t *testing.T) {
	ref := readSchedulingResourceReference(t)
	after, err := releaseSchedulingResources(ref.Reserved, "action-1", 3, []string{"evidence.resource-meter.action-1"})
	if err != nil || !sameWire(after, ref.Released) {
		t.Fatalf("release differs from reference: %v", err)
	}
	replay, err := releaseSchedulingResources(after, "action-1", 3, []string{"evidence.resource-meter.action-1"})
	if err != nil || !sameWire(replay, after) {
		t.Fatal("release is not idempotent")
	}
	if _, err = settleSchedulingResources(after, "action-1", 3, ref.Measurements, []string{"evidence.resource-meter.action-1"}); err == nil {
		t.Fatal("released vector was committed")
	}
}

func TestSchedulingResourcesThrottleWithoutPartialReservation(t *testing.T) {
	ref := readSchedulingResourceReference(t)
	var policy struct {
		Address string `json:"address"`
		Demands []struct {
			ID     string      `json:"budget_id"`
			Amount json.Number `json:"reservation"`
		} `json:"resource_demands"`
	}
	if err := json.Unmarshal(ref.Policy, &policy); err != nil {
		t.Fatal(err)
	}
	demands := []resourceReservationDemand{}
	for _, demand := range policy.Demands {
		amount := demand.Amount
		if demand.ID == "tokens" {
			amount = "20001"
		}
		demands = append(demands, resourceReservationDemand{policy.Address + ".resource-budget-state." + demand.ID, amount})
	}
	after, err := reserveSchedulingResources(ref.Initialized, resourcePolicy, demands, "capacity-failure", 3)
	if err == nil || !sameWire(after, ref.Throttled) {
		t.Fatalf("throttle differs from reference: %v", err)
	}
}

func TestSchedulingResourcesReconcileOnlyOwnedDimensions(t *testing.T) {
	ref := readSchedulingResourceReference(t)
	var policy struct {
		Address string `json:"address"`
	}
	if err := json.Unmarshal(ref.Policy, &policy); err != nil {
		t.Fatal(err)
	}
	after, err := reconcileSchedulingResources(ref.Committed, policy.Address, 3, 4, []string{"evidence.resource-reconcile"})
	if err != nil || !sameWire(after, ref.Reconciled) {
		t.Fatalf("resource reset differs from Python: %v", err)
	}
	if _, err = reconcileSchedulingResources(ref.Committed, policy.Address, 2, 4, []string{"evidence.resource-reconcile"}); err == nil {
		t.Fatal("stale reconciliation changed ownership")
	}
}
