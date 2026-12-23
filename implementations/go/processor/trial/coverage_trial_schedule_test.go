package trial

import (
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestTrialScheduleHonorsAuthoredExactAndConstrainedParallelism(t *testing.T) {
	for _, test := range []struct {
		name, intent   string
		floor, ceiling int
		invalid        bool
	}{
		{name: "exact", intent: `{"posture":"exact","count":3}`, floor: 3, ceiling: 3},
		{name: "constrained", intent: `{"posture":"constrained","minimum":2,"maximum":4}`, floor: 2, ceiling: 4},
		{name: "inverted", intent: `{"posture":"constrained","minimum":4,"maximum":2}`, invalid: true},
		{name: "nonintegral count", intent: `{"posture":"exact","count":1.5}`, invalid: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			floor, ceiling, err := parallelismBounds(json.RawMessage(test.intent), 5)
			if floor != test.floor || ceiling != test.ceiling || (err != nil) != test.invalid {
				t.Fatalf("unexpected schedule bounds %d..%d: %v", floor, ceiling, err)
			}
		})
	}
}

func TestTrialPlanConsumersRejectUnadmittedAndUnknownEntries(t *testing.T) {
	fixture := referenceCompilations(t)[0]
	request := compilerRequest(t, fixture.Request)
	var plan binding.AdmittedTrialPlanV1
	if err := decode(fixture.Plan, &plan); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name     string
		plan     binding.AdmittedTrialPlanV1
		entry    string
		category fault.Category
	}{
		{name: "unadmitted plan", entry: fixture.Instantiation.EntryID, category: fault.InvalidInput},
		{name: "unknown entry", plan: plan, entry: "unallocated", category: fault.NotFound},
	} {
		t.Run(test.name, func(t *testing.T) {
			instantiated, err := InstantiateEntry(test.plan, test.entry, request.Family)
			requireTrialConsumerRefusal(t, instantiated != nil, err, test.category)
			inputs, _ := batchInputs(t, fixture)
			inputs.Plan = test.plan
			realized, err := RealizeEntry(inputs, test.entry, RealizationOptions{})
			requireTrialConsumerRefusal(t, realized.ExecutionPlan != nil || realized.Instantiated != nil, err, test.category)
		})
	}
	if schedule, err := PlanBatchSchedule(binding.AdmittedTrialPlanV1{}); err == nil || len(schedule.Entries) != 0 {
		t.Fatal("unadmitted plan acquired a schedule")
	}
}

func requireTrialConsumerRefusal(t *testing.T, output bool, err error, want fault.Category) {
	t.Helper()
	category, known := fault.CategoryOf(err)
	if output || !known || category != want {
		t.Fatalf("unexpected trial admission result: output=%v, error=%v", output, err)
	}
}
