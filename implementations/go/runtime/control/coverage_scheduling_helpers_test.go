package control

import (
	"encoding/json"
	"math/big"
	"slices"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/processor"
)

func TestClockStepsOrderByDelayThenClockThenTicks(t *testing.T) {
	steps := []clockStep{
		{clock: "time.clock.b", ticks: 1, delay: time.Second},
		{clock: "time.clock.a", ticks: 2, delay: time.Second},
		{clock: "time.clock.a", ticks: 1, delay: time.Second},
		{clock: "time.clock.z", ticks: 9, delay: time.Millisecond},
	}
	slices.SortFunc(steps, func(left, right clockStep) int {
		switch {
		case left.before(right):
			return -1
		case right.before(left):
			return 1
		}
		return 0
	})
	want := []clockStep{
		{clock: "time.clock.z", ticks: 9, delay: time.Millisecond},
		{clock: "time.clock.a", ticks: 1, delay: time.Second},
		{clock: "time.clock.a", ticks: 2, delay: time.Second},
		{clock: "time.clock.b", ticks: 1, delay: time.Second},
	}
	if !slices.Equal(steps, want) {
		t.Fatalf("steps = %v", steps)
	}
}

func TestProgressionRateNeedsARuntimeClockAndPositiveRatios(t *testing.T) {
	clocks := []processor.Clock{{Address: "time.clock.logical", TimeDomainAddress: "time.domain.logical", AuthorityKind: runtimeAuthority}}
	domains := []processor.TimeDomain{{Address: "time.domain.logical", TickNumerator: "1", TickDenominator: "10"}}
	policy := processor.TimePolicy{ClockAddress: "time.clock.logical", PacingNumerator: "2", PacingDenominator: "1"}
	rate, found, err := progressionRate(clocks, domains, policy)
	if err != nil || !found || rate.clock != "time.clock.logical" || rate.perTick.Cmp(big.NewRat(1, 20)) != 0 {
		t.Fatalf("rate = %v found=%v err=%v", rate, found, err)
	}
	external := slices.Clone(clocks)
	external[0].AuthorityKind = "external"
	if _, found, err = progressionRate(external, domains, policy); found || err != nil {
		t.Fatal("an external clock has a runtime rate")
	}
	zero := slices.Clone(domains)
	zero[0].TickNumerator = json.Number("0")
	if _, _, err = progressionRate(clocks, zero, policy); err == nil {
		t.Fatal("a zero tick has a rate")
	}
	stalled := policy
	stalled.PacingDenominator = json.Number("x")
	if _, _, err = progressionRate(clocks, domains, stalled); err == nil {
		t.Fatal("an invalid pacing has a rate")
	}
	if _, _, err = progressionRate(clocks, nil, policy); err == nil {
		t.Fatal("a clock without its domain has a rate")
	}
	unknown := policy
	unknown.ClockAddress = "time.clock.absent"
	if _, _, err = progressionRate(clocks, domains, unknown); err == nil {
		t.Fatal("a policy without its clock has a rate")
	}
}

func TestMixedListsAcceptOnlyListValues(t *testing.T) {
	if got := anyList([]string{"a", "b"}); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("text list = %v", got)
	}
	if got := anyList([]any{"a"}); len(got) != 1 {
		t.Fatalf("list = %v", got)
	}
	if anyList("a") != nil || anyList(nil) != nil {
		t.Fatal("a value that is not a list became a list")
	}
}

func TestPoolIdentityEncodesProfileCoordinatesInModelOrder(t *testing.T) {
	coordinate := map[string]any{"namespace": "raes", "authority": "core", "profile_id": "gpu", "revision": "1", "definition_digest": "sha256:abc"}
	encoded, err := profileCoordinateTuple(coordinate)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"namespace":"raes","authority":"core","profile_id":"gpu","revision":"1","definition_digest":"sha256:abc"}`
	if encoded != want {
		t.Fatalf("coordinate = %s", encoded)
	}
	pool := map[string]any{keyPoolRef: "pool", keyOwnerKind: "participant", keyOwnerRef: "owner", keyResourceKind: coordinate,
		keyUnit: "unit", keyAccountingMode: "cumulative", keyMeterProfileRef: "meter"}
	identity, err := schedulingPoolIdentity(pool)
	if err != nil || identity == "" {
		t.Fatalf("pool identity = %q, %v", identity, err)
	}
	delete(coordinate, "revision")
	if _, err = profileCoordinateTuple(coordinate); err == nil {
		t.Fatal("a coordinate without its revision was encoded")
	}
	if _, err = schedulingPoolIdentity(pool); err == nil {
		t.Fatal("a pool with an incomplete coordinate has an identity")
	}
}

func TestSchedulingServiceGenerationReadsTheCommittedService(t *testing.T) {
	snapshot := initializedExecutionSnapshot(t)
	if generation, err := schedulingServiceGeneration(snapshot, executionScope); err != nil || generation != 0 {
		t.Fatalf("generation = %d, %v", generation, err)
	}
	if generation, err := schedulingServiceGeneration(snapshot, "participant.autonomous-execution.absent"); err != nil || generation != 0 {
		t.Fatalf("an absent service has generation %d, %v", generation, err)
	}
	changed := editExecutionDocument(t, snapshot, func(services, _ map[string]any) { asObject(services[executionScope])["generation"] = 4 })
	if generation, err := schedulingServiceGeneration(changed, executionScope); err != nil || generation != 4 {
		t.Fatalf("generation = %d, %v", generation, err)
	}
	missing := editExecutionDocument(t, snapshot, func(services, _ map[string]any) { delete(asObject(services[executionScope]), "generation") })
	if _, err := schedulingServiceGeneration(missing, executionScope); err == nil {
		t.Fatal("a service without its generation was read")
	}
}
