package execution_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
)

func TestAbandonedEffectKeepsItsSlot(t *testing.T) {
	adapter, err := execution.NewLocal(1, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, callErr := adapter.Call(ctx, execution.Request{Lane: execution.Effect, Timeout: time.Second}, func(context.Context) (any, error) {
			close(started)
			<-release
			return struct{}{}, nil
		})
		done <- callErr
	}()
	t.Cleanup(func() {
		close(release)
		if closeErr := adapter.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	waitSignal(t, started)
	cancel()
	if err = <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled call = %v", err)
	}
	if pending := adapter.PendingCalls(); pending != 1 {
		t.Fatalf("physical calls = %d, want 1", pending)
	}
	if _, err = adapter.Call(t.Context(), execution.Request{Lane: execution.Effect, Timeout: time.Second}, succeeds); err == nil {
		t.Fatal("another effect entered an occupied lane")
	}
	if value, err := adapter.Call(t.Context(), execution.Request{Lane: execution.Control, Timeout: time.Second}, succeeds); err != nil || value != "done" {
		t.Fatalf("independent control call = %v, %v", value, err)
	}
}

func TestDrainStopsEffectAdmissionAndTimers(t *testing.T) {
	adapter, err := execution.NewLocal(1, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err = adapter.ArmDeadline("operation", time.Minute, func() { t.Error("drained timer fired") }, nil); err != nil {
		t.Fatal(err)
	}
	if err = adapter.ArmDeadline("operation", time.Minute, func() {}, nil); err == nil {
		t.Fatal("duplicate timer accepted")
	}
	if drained, drainErr := adapter.Drain(t.Context(), time.Second); drainErr != nil || !drained {
		t.Fatalf("drain = %t, %v", drained, drainErr)
	}
	for _, lane := range []execution.Lane{execution.Effect, execution.Resolution} {
		if _, err = adapter.Call(t.Context(), execution.Request{Lane: lane, Timeout: time.Second}, succeeds); err == nil {
			t.Fatalf("%s admitted after drain", lane)
		}
	}
	if _, err = adapter.Call(t.Context(), execution.Request{Lane: execution.Store, Timeout: time.Second}, succeeds); err != nil {
		t.Fatal(err)
	}
	if err = adapter.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = adapter.Call(t.Context(), execution.Request{Lane: execution.Store, Timeout: time.Second}, succeeds); err == nil {
		t.Fatal("store call admitted after close")
	}
}

func TestCancelledCallbackCannotReturnSuccess(t *testing.T) {
	adapter, err := execution.NewLocal(1, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := adapter.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	value, err := adapter.Call(ctx, execution.Request{Lane: execution.Effect, Timeout: time.Second}, func(context.Context) (any, error) {
		cancel()
		return "late result", nil
	})
	if value != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled callback returned %v, %v", value, err)
	}
}

func TestLocalExecutionBounds(t *testing.T) {
	for _, capacity := range []int{0, 65} {
		if _, err := execution.NewLocal(1, capacity, 1); err == nil {
			t.Fatalf("capacity %d accepted", capacity)
		}
	}
	adapter, err := execution.NewLocal(1, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := adapter.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	for _, request := range []execution.Request{
		{Lane: "future", Timeout: time.Second},
		{Lane: execution.Control, Timeout: 0},
		{Lane: execution.Control, Timeout: time.Microsecond},
		{Lane: execution.Control, Timeout: (1 << 31) * time.Millisecond},
	} {
		if _, err = adapter.Call(t.Context(), request, succeeds); err == nil {
			t.Fatalf("invalid call accepted: %+v", request)
		}
	}
	checkLocalDrainAndDeadlineBounds(t, adapter)
}

func checkLocalDrainAndDeadlineBounds(t *testing.T, adapter execution.LocalAdapter) {
	t.Helper()
	if drained, err := adapter.Drain(t.Context(), time.Microsecond); drained || err == nil {
		t.Fatal("invalid budget started a drain")
	}
	if value, err := adapter.Call(t.Context(), execution.Request{Lane: execution.Effect, Timeout: time.Second}, succeeds); err != nil || value != "done" {
		t.Fatalf("invalid drain transferred execution ownership: %v, %v", value, err)
	}
	for _, delay := range []time.Duration{-time.Millisecond, (1 << 31) * time.Millisecond} {
		if err := adapter.ArmDeadline("expiry", delay, func() { t.Error("an invalid deadline fired") }, nil); err == nil {
			t.Fatalf("invalid deadline delay %v was admitted", delay)
		}
	}
}

func TestLocalDeadlineRunsRecoveryWhenItsCallbackPanics(t *testing.T) {
	adapter, err := execution.NewLocal(1, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := adapter.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	recovered := make(chan struct{})
	if err := adapter.ArmDeadline("expiry", 0, func() {
		panic("fixture deadline callback failure")
	}, func() { close(recovered) }); err != nil {
		t.Fatal(err)
	}
	waitSignal(t, recovered)

	// A handled failure must free the key for a later deadline.
	fired := make(chan struct{})
	if err := adapter.ArmDeadline("expiry", 0, func() { close(fired) }, func() {
		t.Error("successful deadline invoked its recovery callback")
	}); err != nil {
		t.Fatal(err)
	}
	waitSignal(t, fired)
	if drained, err := adapter.Drain(t.Context(), time.Second); err != nil || !drained {
		t.Fatalf("completed timer callbacks prevented draining: %v", err)
	}
	if err := adapter.ArmDeadline("after-drain", 0, func() {}, nil); err == nil {
		t.Fatal("drained adapter accepted a timer")
	}
}

func TestLocalDrainWaitsForDeadlineRecovery(t *testing.T) {
	adapter, err := execution.NewLocal(1, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	recovered, release := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() {
		close(release)
		if err := adapter.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := adapter.ArmDeadline("expiry", 0, func() {
		panic("fixture deadline callback failure")
	}, func() {
		close(recovered)
		<-release
	}); err != nil {
		t.Fatal(err)
	}
	waitSignal(t, recovered)
	if drained, err := adapter.Drain(t.Context(), time.Millisecond); err != nil || drained || adapter.PendingCalls() == 0 {
		t.Fatalf("drain released an active deadline recovery: %t, %v", drained, err)
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if drained, err := adapter.Drain(cancelled, time.Second); drained || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled drain returned %t, %v", drained, err)
	}
}

func succeeds(context.Context) (any, error) { return "done", nil }

func waitSignal(t *testing.T, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(time.Second):
		t.Fatal("callback did not start")
	}
}
