package conformance

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type boundaryTemporalClock struct {
	temporalReferenceClock

	err    error
	cancel context.CancelFunc
}

func (c boundaryTemporalClock) Advance(context.Context, string, int64, int64, binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	if c.cancel != nil {
		c.cancel()
	}
	return runtimecontract.ApplyResult{}, c.err
}

type boundaryCloseFailure struct{ provider.AtomicStore }

func (s boundaryCloseFailure) Close() error {
	if err := s.AtomicStore.Close(); err != nil {
		return err
	}
	return errors.New("synthetic close failure")
}

func TestTemporalBoundaryFailedAdvanceCannotEstablishGuarantees(t *testing.T) {
	for _, variant := range []string{"missing-clock", "failed-outcome", "advance-error", "cancelled-advance", "failed-close"} {
		t.Run(variant, func(t *testing.T) {
			checkBoundaryTemporalFailure(t, variant)
		})
	}
}

func TestTemporalBoundaryRequiresAnExactNonemptyGuaranteeSet(t *testing.T) {
	if temporalGuaranteesHold(nil, nil) {
		t.Fatal("an absent guarantee set supplied temporal conformance")
	}
	assessments := []map[string]any{{"status": "met", "context": map[string]any{"binding": map[string]any{"contract_digest": "unselected"}}}}
	if temporalGuaranteesHold(map[string]bool{"required": true}, assessments) {
		t.Fatal("an unselected guarantee substituted for the required one")
	}
}

func checkBoundaryTemporalFailure(t *testing.T, variant string) {
	t.Helper()
	reference := temporalReferences(t)[0]
	target, request, _ := temporalLiveFixture(t, reference)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	base := temporalReferenceClock{initial: reference.Initial}
	clock := boundaryTemporalClock{temporalReferenceClock: base}
	request.Advances = []ClockAdvance{{Clock: "time.clock.scenario-clock", Ticks: 1}}
	switch variant {
	case "missing-clock":
		target.Components.Time = nil
	case "advance-error":
		clock.err = errors.New("synthetic private advance failure")
		target.Components.Time = clock
	case "cancelled-advance":
		clock.cancel = cancel
		target.Components.Time = clock
	case "failed-outcome":
		target.Components.Time = clock
	case "failed-close":
		request.Runtime.Store = boundaryCloseFailure{request.Runtime.Store}
	}
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	result, callErr := runner.CheckTemporal(ctx, target, request)
	if callErr == nil && result.Passed {
		t.Fatal("failed clock, closure or advance established a guarantee")
	}
	if variant == "cancelled-advance" && !errors.Is(callErr, context.Canceled) {
		t.Fatal("temporal cancellation was hidden")
	}
	if callErr != nil && strings.Contains(callErr.Error(), "synthetic private") {
		t.Fatal("native advance error disclosed private details")
	}
}
