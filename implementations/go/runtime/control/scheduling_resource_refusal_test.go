package control

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

const resourcePolicy = "participant.autonomous-execution.participant-behavior"

func resourceDueOwner(t *testing.T) (*runtimeOwner, *scheduledNativeFixture) {
	t.Helper()
	owner := schedulingOwnerForSource(t, "resource-reference.sdl.yaml")
	fixture := schedulingReferenceFixtureAt(t, owner, "resource-due.json")
	owner.target.components.Participant = fixture
	ref := readSchedulingResourceReference(t)
	caps, _ := owner.target.manifest.Capabilities.Value()
	_ = setField(&caps.ParticipantRuntime, map[string]any{"resource_budgets": map[string]any{"configured_pools": ref.Pools}})
	_ = setField(&owner.target.manifest.Capabilities, caps)
	raw, err := os.ReadFile("testdata/activity-progress.json")
	if err != nil {
		t.Fatal(err)
	}
	var controls struct {
		Control json.RawMessage `json:"control"`
	}
	if err = json.Unmarshal(raw, &controls); err != nil {
		t.Fatal(err)
	}
	document, err := transportObject(controls.Control)
	if err != nil {
		t.Fatal(err)
	}
	control, err := admission.AdmitFragment(owner.validator, admission.StochasticControl, document, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	owner.stochastic = map[string]admission.Fragment{owner.scheduling.policies[0].Stochastic: control}
	return owner, fixture
}

func budgetStates(document map[string]any) map[string]any {
	return asObject(document["participant_resource_budget_states"])
}

func requireResourceDiagnostic(t *testing.T, findings []diagnostic.Diagnostic, code, address string) {
	t.Helper()
	if !slices.ContainsFunc(findings, func(finding diagnostic.Diagnostic) bool {
		return finding.Code == code && finding.Address == address && finding.Domain == "participant-runtime"
	}) {
		t.Fatalf("missing %s at %s in %v", code, address, findings)
	}
}

// Python: participant_resource_reservation.py returns typed refusals before dispatch.
func TestSchedulingResourceReservationRefusalsAreDiagnostics(t *testing.T) {
	budget := resourcePolicy + ".resource-budget-state.accelerator"
	cases := map[string]struct {
		edit func(map[string]any)
		code string
	}{
		"state-missing": {func(d map[string]any) { delete(budgetStates(d), budget) }, "runtime.participant-resource-state-missing"},
		"stale-generation": {func(d map[string]any) {
			requireType[map[string]any](t, budgetStates(d)[budget])["generation"] = 4
		}, "runtime.participant-resource-stale-generation"},
		"pool-state-missing": {func(d map[string]any) {
			d["participant_resource_pool_states"] = map[string]any{}
		}, "runtime.participant-resource-pool-state-missing"},
		"throttled": {func(d map[string]any) {
			requireType[map[string]any](t, budgetStates(d)[budget])["limit"] = 1
		}, "runtime.participant-resource-throttled"},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) { checkSchedulingResourceReservationRefusalsAreDiagnostics(t, test, name, budget) })
	}
}

func checkSchedulingResourceReservationRefusalsAreDiagnostics(t *testing.T, test struct {
	edit func(map[string]any)
	code string
}, name string, budget string) {
	t.Helper()
	owner, fixture := resourceDueOwner(t)
	before := editSnapshot(t, fixture.reference.Before, test.edit)
	result, err := owner.runSchedulingDue(t.Context(), before, &memoryLedger{owner: owner})
	if err != nil || result.Success || fixture.calls != 0 {
		t.Fatalf("calls=%d success=%v err=%v", fixture.calls, result.Success, err)
	}
	requireResourceDiagnostic(t, result.Diagnostics, test.code, "/participant_resource_budgets/"+resourcePolicy)
	document := passDocument(t, result.Snapshot)
	if passService(document)["in_flight"] != json.Number("0") || passState(document)["in_flight"] != json.Number("0") {
		t.Fatal("a refused reservation retained the execution slot")
	}
	if name != "throttled" {
		if !sameWire(result.Snapshot, before) {
			t.Fatal("a refused reservation changed state")
		}
		return
	}
	event := requireType[map[string]any](t, document["participant_resource_budget_events"])
	if len(event) != 1 || requireType[map[string]any](t, budgetStates(document)[budget])["throttled"] != json.Number("1") {
		t.Fatal("throttle evidence was not retained")
	}
}

// Python: commit_participant_resource_reservation refuses an out-of-bound
// vector without a release and stops the scheduler.
func TestSchedulingResourceMeasurementRefusalKeepsReservation(t *testing.T) {
	owner, fixture := resourceDueOwner(t)
	outcome, err := transportObject(fixture.reference.Outcome)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range requireType[[]any](t, outcome["resource_measurements"]) {
		requireType[map[string]any](t, row)["measured"] = json.Number("999999999")
	}
	fixture.outcome, err = admission.AdmitFragment(owner.validator, admission.ParticipantActionResult, outcome, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	histories, _ := fixture.reference.Native.ParticipantBehaviorHistory.Value()
	events := histories[fixture.reference.Input.Participant]
	if err = setField(&events[len(events)-1].ActionResult, outcome); err != nil {
		t.Fatal(err)
	}
	histories[fixture.reference.Input.Participant] = events
	_ = setField(&fixture.reference.Native.ParticipantBehaviorHistory, histories)
	result, err := owner.runSchedulingDue(t.Context(), fixture.reference.Before, &memoryLedger{owner: owner})
	if err != nil || result.Success || fixture.calls != 1 {
		t.Fatalf("calls=%d success=%v err=%v", fixture.calls, result.Success, err)
	}
	requireResourceDiagnostic(t, result.Diagnostics, "runtime.participant-resource-measurement-invalid", "/participant_resource_budgets/"+resourcePolicy)
	document := passDocument(t, result.Snapshot)
	for ref, state := range budgetStates(document) {
		if requireType[map[string]any](t, state)["reserved"] == json.Number("0") {
			t.Fatalf("%s released an invalid measurement", ref)
		}
	}
}

func TestSchedulingResourceSettlementRefusals(t *testing.T) {
	ref := readSchedulingResourceReference(t)
	evidence := []string{"evidence.resource-meter.action-1"}
	policy := "/participant_resource_budgets/" + resourcePolicy
	check := func(t *testing.T, err error, code, address string) {
		t.Helper()
		finding, refused := resourceRefusalOf(err)
		if !refused || finding.Code != code || finding.Address != address {
			t.Fatalf("got %v, want %s", err, code)
		}
	}
	_, err := settleSchedulingResources(ref.Initialized, "action-1", 3, ref.Measurements, evidence)
	check(t, err, "runtime.participant-resource-reservation-missing", "/participant_resource_budgets/unknown")
	_, err = settleSchedulingResources(ref.Reserved, "action-1", 3, ref.Measurements, nil)
	check(t, err, "runtime.participant-resource-measurement-invalid", policy)
	stale := editSnapshot(t, ref.Reserved, func(d map[string]any) {
		for _, state := range budgetStates(d) {
			requireType[map[string]any](t, state)["generation"] = 4
		}
	})
	_, err = settleSchedulingResources(stale, "action-1", 3, ref.Measurements, evidence)
	check(t, err, "runtime.participant-resource-stale-generation", policy)
	_, err = releaseSchedulingResources(stale, "action-1", 3, evidence)
	check(t, err, "runtime.participant-resource-stale-generation", policy)
	_, err = reconcileSchedulingResources(ref.Committed, resourcePolicy, 2, 4, evidence)
	check(t, err, "runtime.participant-resource-stale-generation", policy)
	if _, refused := resourceRefusalOf(resourceReservationConflict()); refused {
		t.Fatal("an integrity conflict became a resource refusal")
	}
}

// Python: initialize_participant_resource_budgets reports each setup refusal.
func TestSchedulingResourceInitializationRefusals(t *testing.T) {
	ref := readSchedulingResourceReference(t)
	var policy scheduledPolicy
	if err := json.Unmarshal(ref.Policy, &policy); err != nil {
		t.Fatal(err)
	}
	policy.raw = ref.Policy
	pools := make([]binding.ParticipantResourcePoolCapacityV1, len(ref.Pools))
	for i, raw := range ref.Pools {
		if err := json.Unmarshal(raw, &pools[i]); err != nil {
			t.Fatal(err)
		}
	}
	empty := editSnapshot(t, ref.Initialized, func(d map[string]any) {
		d["participant_resource_budget_states"] = map[string]any{}
		d["participant_resource_pool_states"] = map[string]any{}
	})
	address := "/participant_resource_budgets/" + policy.Address
	expect := func(t *testing.T, before binding.RuntimeSnapshotV1, policy scheduledPolicy, pools []binding.ParticipantResourcePoolCapacityV1, generation int64, code string) {
		t.Helper()
		after, err := initializeSchedulingResources(before, []scheduledPolicy{policy}, pools, generation)
		finding, refused := resourceRefusalOf(err)
		if !refused || finding.Code != code || finding.Address != address || !sameWire(after, before) {
			t.Fatalf("got %v, want %s", err, code)
		}
	}
	t.Run("capacity-missing", func(t *testing.T) { checkSchedulingResourceInitializationRefusals1(t, expect, empty, policy, pools) })
	t.Run("capacity-missing-before-state", func(t *testing.T) { checkSchedulingResourceInitializationRefusals2(t, expect, ref, policy) })
	t.Run("state-conflict", func(t *testing.T) { checkSchedulingResourceInitializationRefusals3(t, expect, ref, policy, pools) })
	t.Run("protected-capacity-missing", func(t *testing.T) {
		checkSchedulingResourceInitializationRefusals4(t, policy, ref, expect, empty, pools)
	})
	t.Run("pool-conflict", func(t *testing.T) { checkSchedulingResourceInitializationRefusals5(t, ref, expect, policy, pools) })
	t.Run("capabilities-missing", func(t *testing.T) { checkSchedulingResourceInitializationRefusals6(t) })
	t.Run("initialization-result", func(t *testing.T) { checkSchedulingResourceInitializationRefusals7(t) })
}

func checkSchedulingResourceInitializationRefusals1(t *testing.T, expect func(t *testing.T, before binding.RuntimeSnapshotV1, policy scheduledPolicy, pools []binding.ParticipantResourcePoolCapacityV1, generation int64, code string), empty binding.RuntimeSnapshotV1, policy scheduledPolicy, pools []binding.ParticipantResourcePoolCapacityV1) {
	t.Helper()
	expect(t, empty, policy, pools[1:], 3, "runtime.participant-resource-capacity-missing")
}

func checkSchedulingResourceInitializationRefusals2(t *testing.T, expect func(t *testing.T, before binding.RuntimeSnapshotV1, policy scheduledPolicy, pools []binding.ParticipantResourcePoolCapacityV1, generation int64, code string), ref schedulingResourceReference, policy scheduledPolicy) {
	t.Helper()
	expect(t, ref.Initialized, policy, nil, 3, "runtime.participant-resource-capacity-missing")
}

func checkSchedulingResourceInitializationRefusals3(t *testing.T, expect func(t *testing.T, before binding.RuntimeSnapshotV1, policy scheduledPolicy, pools []binding.ParticipantResourcePoolCapacityV1, generation int64, code string), ref schedulingResourceReference, policy scheduledPolicy, pools []binding.ParticipantResourcePoolCapacityV1) {
	t.Helper()
	expect(t, ref.Initialized, policy, pools, 4, "runtime.participant-resource-state-conflict")
}

func checkSchedulingResourceInitializationRefusals4(t *testing.T, policy scheduledPolicy, ref schedulingResourceReference, expect func(t *testing.T, before binding.RuntimeSnapshotV1, policy scheduledPolicy, pools []binding.ParticipantResourcePoolCapacityV1, generation int64, code string), empty binding.RuntimeSnapshotV1, pools []binding.ParticipantResourcePoolCapacityV1) {
	t.Helper()
	protected := policy
	protected.raw = editRaw(t, ref.Policy, func(d map[string]any) {
		requireType[map[string]any](t, d["resource_fairness"])["protected"] = true
		for _, demand := range requireType[[]any](t, d["resource_demands"]) {
			requireType[map[string]any](t, demand)["reservation"] = json.Number("1000000000000")
		}
	})
	expect(t, empty, protected, pools, 3, "runtime.participant-resource-protected-capacity-missing")
}

func checkSchedulingResourceInitializationRefusals5(t *testing.T, ref schedulingResourceReference, expect func(t *testing.T, before binding.RuntimeSnapshotV1, policy scheduledPolicy, pools []binding.ParticipantResourcePoolCapacityV1, generation int64, code string), policy scheduledPolicy, pools []binding.ParticipantResourcePoolCapacityV1) {
	t.Helper()
	conflicting := editSnapshot(t, ref.Initialized, func(d map[string]any) {
		d["participant_resource_budget_states"] = map[string]any{}
		for _, pool := range requireType[map[string]any](t, d["participant_resource_pool_states"]) {
			for _, allocation := range requireType[map[string]any](t, requireType[map[string]any](t, pool)["allocations"]) {
				requireType[map[string]any](t, allocation)["budget_id"] = "foreign"
			}
		}
	})
	expect(t, conflicting, policy, pools, 3, "runtime.participant-resource-pool-conflict")
}

func checkSchedulingResourceInitializationRefusals6(t *testing.T) {
	t.Helper()
	owner, fixture := resourceDueOwner(t)
	caps, _ := owner.target.manifest.Capabilities.Value()
	_ = setField(&caps.ParticipantRuntime, map[string]any{})
	_ = setField(&owner.target.manifest.Capabilities, caps)
	_, err := owner.initializeSchedulingResourcePolicies(fixture.reference.Before)
	finding, refused := resourceRefusalOf(err)
	if !refused || finding.Code != "runtime.participant-resource-capabilities-missing" || finding.Domain != participantDomain || finding.Address != resourcePolicy {
		t.Fatalf("got %v", err)
	}
	failed, err := schedulingResourceFailure(fixture.reference.Before, err)
	if err != nil || failed.Success || len(failed.Diagnostics) != 1 || !sameWire(failed.Snapshot, fixture.reference.Before) {
		t.Fatal("a resource refusal did not become a failed result")
	}
}

func checkSchedulingResourceInitializationRefusals7(t *testing.T) {
	t.Helper()
	owner, fixture := resourceDueOwner(t)
	caps, _ := owner.target.manifest.Capabilities.Value()
	_ = setField(&caps.ParticipantRuntime, map[string]any{})
	_ = setField(&owner.target.manifest.Capabilities, caps)
	result, err := owner.initializeScheduling(t.Context(), fixture.reference.Before)
	if err != nil || result.Success || len(result.Diagnostics) != 1 || result.Diagnostics[0].Code != "runtime.participant-resource-capabilities-missing" || !sameWire(result.Snapshot, fixture.reference.Before) {
		t.Fatalf("initialization returned %v, %v; want a failed result with its diagnostic", result.Diagnostics, err)
	}
}

func editRaw(t *testing.T, raw json.RawMessage, edit func(map[string]any)) json.RawMessage {
	t.Helper()
	document, err := transportObject(raw)
	if err != nil {
		t.Fatal(err)
	}
	edit(document)
	out, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
