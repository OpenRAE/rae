package execution

import (
	"context"
	"math"
	"sync"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

const (
	maxBudget      = math.MaxInt32 * time.Millisecond
	closeBudget    = 2 * time.Second
	deadlineBudget = 5 * time.Second
)

type localAdapter struct {
	mu        sync.Mutex
	capacity  map[Lane]int
	running   map[Lane]int
	deadlines map[string]*time.Timer
	idle      chan struct{}
	pending   int
	draining  bool
	closed    bool
}

type callOutcome struct {
	value any
	err   error
}

// NewLocal admits independent physical capacity for each class of work.
//
//nolint:ireturn // The public contract exposes the adapter interface.
func NewLocal(effectCapacity, controlCapacity, storeCapacity int) (LocalAdapter, error) {
	capacity := map[Lane]int{Effect: effectCapacity, Control: controlCapacity, Store: storeCapacity, Deadline: 1, Resolution: 1}
	for _, count := range capacity {
		if count < 1 || count > 64 {
			return nil, fault.New(fault.InvalidInput, "invalid-execution-capacity", nil)
		}
	}
	idle := make(chan struct{})
	close(idle)
	return &localAdapter{
		capacity:  capacity,
		running:   make(map[Lane]int, len(capacity)),
		deadlines: make(map[string]*time.Timer),
		idle:      idle,
	}, nil
}

func validBudget(timeout time.Duration) bool {
	return timeout >= time.Millisecond && timeout <= maxBudget && timeout%time.Millisecond == 0
}

func (a *localAdapter) admit(lane Lane) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	capacity, known := a.capacity[lane]
	switch {
	case !known:
		return fault.New(fault.InvalidInput, "invalid-execution-lane", nil)
	case a.closed || a.draining && (lane == Effect || lane == Resolution):
		return fault.New(fault.Operational, "execution-admission-closed", nil)
	case a.running[lane] >= capacity:
		return fault.New(fault.Operational, "execution-capacity-unavailable", nil)
	}
	a.running[lane]++
	a.beginWorkLocked()
	return nil
}

func (a *localAdapter) release(lane Lane) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.running[lane]--
	a.finishWorkLocked()
}

func (a *localAdapter) beginWorkLocked() {
	if a.pending == 0 {
		a.idle = make(chan struct{})
	}
	a.pending++
}

func (a *localAdapter) finishWorkLocked() {
	a.pending--
	if a.pending == 0 {
		close(a.idle)
	}
}

func (a *localAdapter) Call(ctx context.Context, request Request, callback func(context.Context) (any, error)) (any, error) {
	if !validBudget(request.Timeout) || callback == nil {
		return nil, fault.New(fault.InvalidInput, "invalid-execution-call", nil)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := a.admit(request.Lane); err != nil {
		return nil, err
	}
	bounded, cancel := context.WithTimeout(ctx, request.Timeout)
	defer cancel()
	done := make(chan callOutcome, 1)
	go func() {
		outcome := callOutcome{}
		defer func() {
			a.release(request.Lane)
			done <- outcome
		}()
		outcome.err = bounded.Err()
		if outcome.err == nil {
			outcome.value, outcome.err = runCallback(bounded, callback)
		}
	}()
	select {
	case <-bounded.Done():
		return nil, bounded.Err()
	case outcome := <-done:
		if err := bounded.Err(); err != nil {
			return nil, err
		}
		return outcome.value, outcome.err
	}
}

func runCallback(ctx context.Context, callback func(context.Context) (any, error)) (value any, err error) {
	defer func() {
		if recover() != nil {
			err = fault.New(fault.Operational, "execution-callback-panic", nil)
		}
	}()
	return callback(ctx)
}

func (a *localAdapter) PendingCalls() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.pending
}

func (a *localAdapter) Drain(ctx context.Context, timeout time.Duration) (bool, error) {
	if !validBudget(timeout) {
		return false, fault.New(fault.InvalidInput, "invalid-drain-budget", nil)
	}
	a.mu.Lock()
	a.draining = true
	for key, timer := range a.deadlines {
		timer.Stop()
		delete(a.deadlines, key)
	}
	idle := a.idle
	a.mu.Unlock()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	case <-timer.C:
		return false, nil
	case <-idle:
		return true, nil
	}
}

func (a *localAdapter) ArmDeadline(key string, delay time.Duration, callback, onFailure func()) error {
	if key == "" || delay < 0 || delay > maxBudget || callback == nil {
		return fault.New(fault.InvalidInput, "invalid-execution-deadline", nil)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || a.draining || a.deadlines[key] != nil {
		return fault.New(fault.Operational, "execution-deadline-unavailable", nil)
	}
	a.deadlines[key] = time.AfterFunc(delay, func() { a.runDeadline(key, callback, onFailure) })
	return nil
}

func (a *localAdapter) runDeadline(key string, callback, onFailure func()) {
	a.mu.Lock()
	if a.deadlines[key] == nil {
		a.mu.Unlock()
		return
	}
	delete(a.deadlines, key)
	// A timer that has started must retain ownership through recovery.
	a.beginWorkLocked()
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.finishWorkLocked()
	}()
	_, err := a.Call(context.Background(), Request{Lane: Deadline, Timeout: deadlineBudget}, func(context.Context) (any, error) {
		callback()
		return struct{}{}, nil
	})
	if err != nil && onFailure != nil {
		_, _ = runCallback(context.Background(), func(context.Context) (any, error) {
			onFailure()
			return struct{}{}, nil
		})
	}
}

func (a *localAdapter) Close() error {
	drained, err := a.Drain(context.Background(), closeBudget)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !drained || a.pending != 0 {
		return fault.New(fault.Operational, "execution-close-pending", nil)
	}
	a.closed = true
	return nil
}
