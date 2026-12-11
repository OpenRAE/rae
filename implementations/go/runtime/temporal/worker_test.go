package temporal

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	sdkworker "go.temporal.io/sdk/worker"

	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
)

type pollerFixture struct {
	sdkworker.Worker

	start func() error
	stop  func()
}

func (poller pollerFixture) Start() error { return poller.start() }
func (poller pollerFixture) Stop()        { poller.stop() }

type workerResourceFixture struct {
	execution.LocalAdapter

	close func()
}

func (resource workerResourceFixture) Close() error {
	resource.close()
	return nil
}

func TestWorkersRejectInvalidCapacityBeforeSDKRegistration(t *testing.T) {
	cfg := DefaultConfiguration()
	connection := &temporalClient{sdk: &recordingClient{}, namespace: cfg.Namespace}
	authority := &activityAuthorityFixture{}
	_, operationErr := NewWorker(connection, cfg, WorkerOptions{
		Provider: &activityProviderFixture{}, EffectAuthority: authority, ControlAuthority: authority, EffectCapacity: -1,
	})
	_, stateErr := NewRuntimeWorker(connection, cfg, RuntimeWorkerOptions{
		StateQueue: cfg.WorkflowQueue + ".state", WorkerIdentity: "test-worker", Authority: authority, Capacity: -1,
	})
	for _, err := range []error{operationErr, stateErr} {
		if err == nil || err.Error() != invalidConfig().Error() {
			t.Fatalf("invalid worker capacity returned %v", err)
		}
	}
}

func TestWorkerFailureRedactsSDKErrorAndClosesResources(t *testing.T) {
	sdkFailure := errors.New("private worker failure")
	for _, scenario := range []struct {
		name         string
		startupError error
		want         []string
	}{
		{"startup", sdkFailure, []string{"stop first poller", "close resources"}},
		{"fatal", nil, []string{"stop second poller", "stop first poller", "close resources"}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			var events []string
			workers := newWorkerSet(workerResourceFixture{close: func() { events = append(events, "close resources") }})
			onFatalError := workers.options("", 0).OnFatalError
			workers.pollers = []sdkworker.Worker{
				pollerFixture{
					start: func() error { return nil },
					stop:  func() { events = append(events, "stop first poller") },
				},
				pollerFixture{
					start: func() error {
						if scenario.startupError != nil {
							return scenario.startupError
						}
						onFatalError(sdkFailure)
						// A second SDK report must leave the single notification pending without blocking.
						onFatalError(sdkFailure)
						return nil
					},
					stop: func() { events = append(events, "stop second poller") },
				},
			}
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			if err := workers.Run(ctx); err == nil || err.Error() != unavailable().Error() || errors.Is(err, sdkFailure) {
				t.Fatalf("worker returned %v", err)
			}
			if err := workers.Close(); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(events, scenario.want) {
				t.Fatalf("shutdown events = %v, want %v", events, scenario.want)
			}
		})
	}
}

func TestWorkerCloseBeforeRunReleasesResourcesOnce(t *testing.T) {
	closed := 0
	workers := newWorkerSet(workerResourceFixture{close: func() { closed++ }})
	for range 2 {
		if err := workers.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := workers.Run(t.Context()); err == nil || err.Error() != "conflict: temporal-worker-already-started" {
		t.Fatalf("worker admitted a run after close: %v", err)
	}
	if closed != 1 {
		t.Fatalf("resources closed %d times, want 1", closed)
	}
}
