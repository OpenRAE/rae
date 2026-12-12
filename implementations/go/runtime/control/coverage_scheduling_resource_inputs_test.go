package control

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSchedulingResourceStagesRefuseInvalidReferences(t *testing.T) {
	_, fixture := resourceDueOwner(t)
	before := fixture.reference.Before
	budget := resourcePolicy + ".resource-budget-state.accelerator"
	demand := []resourceReservationDemand{{StateRef: budget, Amount: "1"}}
	long := strings.Repeat("x", snapshotLimits().MaxBytes+1)
	for name, test := range map[string]struct {
		policy, operation string
		generation        int64
		demands           []resourceReservationDemand
	}{
		"no operation":        {policy: resourcePolicy, demands: demand},
		"no policy":           {operation: "operation-1", demands: demand},
		"negative generation": {policy: resourcePolicy, operation: "operation-1", generation: -1, demands: demand},
		"oversized demand":    {policy: resourcePolicy, operation: "operation-1", demands: []resourceReservationDemand{{StateRef: long, Amount: "1"}}},
		"repeated budget":     {policy: resourcePolicy, operation: "operation-1", demands: []resourceReservationDemand{demand[0], demand[0]}},
		"unknown budget":      {policy: resourcePolicy, operation: "operation-1", demands: []resourceReservationDemand{{StateRef: resourcePolicy + ".resource-budget-state.absent", Amount: "1"}}},
	} {
		if _, err := reserveSchedulingResources(before, test.policy, test.demands, test.operation, test.generation); err == nil {
			t.Fatalf("%s: the reservation was accepted", name)
		}
	}
	if unchanged, err := reserveSchedulingResources(before, resourcePolicy, nil, "operation-1", 0); err != nil || !sameWire(unchanged, before) {
		t.Fatalf("an empty vector changed the snapshot: %v", err)
	}
	for name, test := range map[string]struct {
		policy           string
		generation, next int64
		evidence         []string
	}{
		"negative generation": {policy: resourcePolicy, generation: -1, next: 1},
		"next not later":      {policy: resourcePolicy, generation: 2, next: 2},
		"no policy":           {generation: 0, next: 1},
		"empty evidence":      {policy: resourcePolicy, generation: 0, next: 1, evidence: []string{""}},
	} {
		if _, err := reconcileSchedulingResources(before, test.policy, test.generation, test.next, test.evidence); err == nil {
			t.Fatalf("%s: the reconciliation was accepted", name)
		}
	}
	for name, test := range map[string]struct {
		operation  string
		generation int64
	}{
		"no operation":        {generation: 0},
		"negative generation": {operation: "operation-1", generation: -1},
	} {
		if _, err := finishSchedulingResources(before, test.operation, test.generation, map[string]json.Number{}, nil, false); err == nil {
			t.Fatalf("%s: the finish was accepted", name)
		}
	}
	if released, err := finishSchedulingResources(before, "operation-unreserved", 0, nil, nil, true); err != nil || !sameWire(released, before) {
		t.Fatalf("releasing an operation without reservations changed the snapshot: %v", err)
	}
	if _, err := finishSchedulingResources(before, "operation-unreserved", 0, nil, nil, false); err == nil {
		t.Fatal("finishing an operation without reservations was accepted")
	}
}
