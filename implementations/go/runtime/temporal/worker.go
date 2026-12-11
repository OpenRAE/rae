package temporal

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"sync"
	"time"

	"go.temporal.io/sdk/activity"
	sdkworker "go.temporal.io/sdk/worker"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
)

// Worker runs the configured workers until its context ends or it closes.
type Worker interface {
	Run(ctx context.Context) error
	Close() error
}

// WorkerOptions specifies the independent effect and control authorities and capacity.
type WorkerOptions struct {
	Provider                          backend.OperationProvider
	EffectAuthority, ControlAuthority execution.WorkerAuthority
	EffectCapacity, ControlCapacity   int
}

// RuntimeWorkerOptions binds the state activity to one authority and queue.
type RuntimeWorkerOptions struct {
	StateQueue, WorkerIdentity string
	Authority                  execution.WorkerAuthority
	Capacity                   int
}

// NewWorker registers the workflows and operation activities on their configured queues.
//
//nolint:ireturn // Only this package mints the declared worker interface.
func NewWorker(client Client, config Configuration, options WorkerOptions) (Worker, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	connection, err := admittedClient(client, config.Namespace)
	if err != nil || !installed(options.Provider) || !installed(options.EffectAuthority) || !installed(options.ControlAuthority) {
		return nil, invalidConfig()
	}
	effectCapacity := defaultCapacity(options.EffectCapacity, 1)
	controlCapacity := defaultCapacity(options.ControlCapacity, 2)
	activities, err := newOperationActivities(config, options, effectCapacity, controlCapacity)
	if err != nil {
		return nil, err
	}
	workers := newWorkerSet(activities.jobs, activities.calls)
	workflows := sdkworker.New(connection.sdk, config.WorkflowQueue, workers.options(config.WorkerIdentity, 0))
	registerWorkflows(workflows)
	effects := sdkworker.New(connection.sdk, config.EffectQueue, workers.options(config.WorkerIdentity, effectCapacity))
	effects.RegisterActivityWithOptions(withWorkflowID(activities.invoke), activity.RegisterOptions{Name: invokeName})
	controls := sdkworker.New(connection.sdk, config.ControlQueue, workers.options(config.WorkerIdentity, controlCapacity))
	controls.RegisterActivityWithOptions(withWorkflowID(activities.observe), activity.RegisterOptions{Name: observeName})
	controls.RegisterActivityWithOptions(withWorkflowID(activities.indeterminate), activity.RegisterOptions{Name: indeterminateName})
	controls.RegisterActivityWithOptions(withWorkflowID(activities.supervise), activity.RegisterOptions{Name: controlName})
	workers.pollers = []sdkworker.Worker{effects, controls, workflows}
	return workers, nil
}

func withWorkflowID(run func(context.Context, json.RawMessage, string) (string, error)) func(context.Context, json.RawMessage) (string, error) {
	return func(ctx context.Context, payload json.RawMessage) (string, error) {
		return run(ctx, payload, activity.GetInfo(ctx).WorkflowExecution.ID)
	}
}

func newOperationActivities(config Configuration, options WorkerOptions, effect, control int) (*operationActivities, error) {
	validator, err := admission.New()
	if err != nil {
		return nil, unavailable()
	}
	jobs, err := execution.NewLocal(effect, control, 1)
	if err != nil {
		return nil, invalidConfig()
	}
	calls, err := execution.NewLocal(effect, control, 1)
	if err != nil {
		return nil, errors.Join(invalidConfig(), jobs.Close())
	}
	return &operationActivities{configuration: config, provider: options.Provider, effect: options.EffectAuthority, control: options.ControlAuthority,
		jobs: jobs, calls: calls, validator: validator}, nil
}

// NewRuntimeWorker registers the bounded state activity on the bound state queue.
//
//nolint:ireturn // Only this package mints the declared worker interface.
func NewRuntimeWorker(client Client, config Configuration, options RuntimeWorkerOptions) (Worker, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	connection, err := admittedClient(client, config.Namespace)
	if err != nil || !config.admitsStateQueue(options.StateQueue) ||
		!validText(options.WorkerIdentity, 256) || !installed(options.Authority) {
		return nil, invalidConfig()
	}
	capacity := defaultCapacity(options.Capacity, 1)
	executor, err := execution.NewLocal(1, capacity, 1)
	if err != nil {
		return nil, invalidConfig()
	}
	workers := newWorkerSet(executor)
	state := sdkworker.New(connection.sdk, options.StateQueue, workers.options(options.WorkerIdentity, capacity))
	state.RegisterActivityWithOptions(withWorkflowID(func(ctx context.Context, payload json.RawMessage, workflowID string) (string, error) {
		return advanceRuntimeActivity(ctx, executor, options, payload, workflowID)
	}), activity.RegisterOptions{Name: advanceName})
	workers.pollers = []sdkworker.Worker{state}
	return workers, nil
}

func defaultCapacity(value, fallback int) int {
	if value == 0 {
		return fallback
	}
	return value
}

func installed(value any) bool {
	if value == nil {
		return false
	}
	bound := reflect.ValueOf(value)
	nullable := []reflect.Kind{reflect.Pointer, reflect.Func, reflect.Map, reflect.Slice, reflect.Chan, reflect.Interface}
	return !slices.Contains(nullable, bound.Kind()) || !bound.IsNil()
}

type workerSet struct {
	pollers    []sdkworker.Worker
	resources  []execution.LocalAdapter
	stop, done chan struct{}
	fatal      chan struct{}
	mu         sync.Mutex
	admitted   bool
	stopOnce   sync.Once
	result     error
}

func newWorkerSet(resources ...execution.LocalAdapter) *workerSet {
	return &workerSet{resources: resources, stop: make(chan struct{}), done: make(chan struct{}), fatal: make(chan struct{}, 1)}
}

func (w *workerSet) options(identity string, capacity int) sdkworker.Options {
	return sdkworker.Options{Identity: identity, MaxConcurrentActivityExecutionSize: capacity, DisableWorkflowWorker: capacity != 0,
		DisableEagerActivities: true, WorkerStopTimeout: 2 * time.Second, OnFatalError: func(error) {
			select {
			case w.fatal <- struct{}{}:
			default:
			}
		}}
}

func (w *workerSet) admit() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.admitted {
		return false
	}
	w.admitted = true
	return true
}

func (w *workerSet) Run(ctx context.Context) (result error) {
	if !w.admit() {
		return fault.New(fault.Conflict, "temporal-worker-already-started", nil)
	}
	started := 0
	defer func() {
		w.finish(started)
		result = errors.Join(result, w.result)
	}()
	for _, poller := range w.pollers {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		select {
		case <-w.stop:
			return nil
		default:
		}
		if err := poller.Start(); err != nil {
			return unavailable()
		}
		started++
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-w.stop:
		return nil
	case <-w.fatal:
		return unavailable()
	}
}

func (w *workerSet) finish(started int) {
	defer close(w.done)
	for index := started - 1; index >= 0; index-- {
		w.pollers[index].Stop()
	}
	for _, resource := range w.resources {
		w.result = errors.Join(w.result, resource.Close())
	}
}

func (w *workerSet) Close() error {
	w.stopOnce.Do(func() { close(w.stop) })
	if w.admit() {
		w.finish(0)
	}
	<-w.done
	return w.result
}
