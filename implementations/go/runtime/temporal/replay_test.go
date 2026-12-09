package temporal

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	enum "go.temporal.io/api/enums/v1"
	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/sdk/activity"
	sdkclient "go.temporal.io/sdk/client"
	sdkworker "go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/OpenRAE/rae/implementations/go/internal/runtime/delivery"
)

const replayPollingID = "replay-polling"

func TestTemporalReplay(t *testing.T) {
	address := os.Getenv("RAES_TEST_TEMPORAL_ADDRESS")
	if address == "" {
		if os.Getenv("RAES_GO_TEMPORAL_INTEGRATION") == "1" {
			t.Fatal("the locked Temporal server address is required")
		}
		t.Skip("requires the locked Temporal test server")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	connection, err := Dial(ctx, ClientOptions{Endpoint: address})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := connection.Close(); err != nil {
			t.Error(err)
		}
	})
	engine, ok := connection.(*temporalClient)
	if !ok {
		t.Fatal("Dial did not return a Temporal client")
	}
	config := DefaultConfiguration()
	release := make(chan struct{})
	invokeEntered := make(chan struct{}, 1)
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})
	startReplayWorkers(t, engine.sdk, config, invokeEntered, release)
	replayer := sdkworker.NewWorkflowReplayer()
	registerWorkflows(replayer)
	vectors := readPythonVectors(t)
	for _, vector := range vectors.Starts {
		t.Run(vector.Workflow, func(t *testing.T) {
			replayVector(ctx, t, engine.sdk, replayer, vector, invokeEntered, release)
		})
	}
	t.Run("rollover", func(t *testing.T) { replayRollover(ctx, t, engine.sdk, replayer, vectors.Starts[2]) })
	t.Run("sequence polling", func(t *testing.T) { replaySequencePolling(ctx, t, engine.sdk, replayer, vectors.Starts[2]) })
	t.Run("activity failure", func(t *testing.T) { replayOperationFailure(ctx, t, engine, replayer, vectors) })
}

func replayVector(ctx context.Context, t *testing.T, engine sdkclient.Client, replayer sdkworker.WorkflowReplayer,
	vector wireVector, invokeEntered <-chan struct{}, release chan struct{}) {
	t.Helper()
	run, err := engine.ExecuteWorkflow(ctx, sdkclient.StartWorkflowOptions{ID: vector.ID, TaskQueue: vector.Queue}, vector.Workflow, vector.Payload)
	if err != nil {
		t.Fatal(err)
	}
	query := sequenceQuery
	want := "succeeded"
	switch vector.Workflow {
	case operationName:
		query = operationQuery
		select {
		case <-invokeEntered:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		checkQuery(ctx, t, engine, run, query, vector.Payload)
		close(release)
	case supervisionName:
		query = controlQuery
		want = "cancelled"
	case experimentName:
		want = "completed"
	}
	var state string
	if err = run.Get(ctx, &state); err != nil || state != want {
		t.Fatalf("workflow state = %q, %v, want %q", state, err, want)
	}
	checkQuery(ctx, t, engine, run, query, vector.Payload)
	if vector.Workflow == supervisionName {
		checkSupervisionReplay(ctx, t, engine, run, vector)
	}
	replayExecution(t, replayer, run, workflowHistory(ctx, t, engine, run))
}

func checkSupervisionReplay(ctx context.Context, t *testing.T, engine sdkclient.Client, before sdkclient.WorkflowRun, vector wireVector) {
	t.Helper()
	control, err := decodeControl(vector.Payload)
	if err != nil {
		t.Fatal(err)
	}
	adapter := &dispatcher{client: &temporalClient{sdk: engine}, config: DefaultConfiguration()}
	intent := startIntent{supervisionName, before.GetID(), controlQuery, 3 * control.Reference.controlBudget()}
	id, err := start(ctx, adapter, intent, control, decodeControl)
	if err != nil || id != before.GetID() {
		t.Fatalf("supervision redelivery changed the workflow: %q, %v", id, err)
	}
	description, err := engine.DescribeWorkflow(ctx, id, "")
	if err != nil || description.RawResponse.GetWorkflowExecutionInfo().GetExecution().GetRunId() != before.GetRunID() {
		t.Fatalf("supervision redelivery changed the retained run: %v", err)
	}
	checkQuery(ctx, t, engine, before, controlQuery, vector.Payload)
}

func startReplayWorkers(t *testing.T, engine sdkclient.Client, config Configuration, entered chan<- struct{}, release <-chan struct{}) {
	t.Helper()
	workflows := sdkworker.New(engine, config.WorkflowQueue, sdkworker.Options{})
	effects := sdkworker.New(engine, config.EffectQueue, sdkworker.Options{DisableWorkflowWorker: true})
	controls := sdkworker.New(engine, config.ControlQueue, sdkworker.Options{DisableWorkflowWorker: true})
	states := sdkworker.New(engine, "runtime-state", sdkworker.Options{DisableWorkflowWorker: true})
	registerWorkflows(workflows)
	effects.RegisterActivityWithOptions(func(ctx context.Context, payload json.RawMessage) (string, error) {
		reference, err := decodeOperation(payload)
		if err != nil || reference.OperationID == "replay-failed-operation" {
			return "", activityFailure()
		}
		select {
		case entered <- struct{}{}:
		default:
		}
		select {
		case <-release:
			return "running", nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}, activity.RegisterOptions{Name: invokeName})
	controls.RegisterActivityWithOptions(func(context.Context, json.RawMessage) (string, error) { return "succeeded", nil }, activity.RegisterOptions{Name: observeName})
	controls.RegisterActivityWithOptions(func(context.Context, json.RawMessage) (string, error) { return "cancelled", nil }, activity.RegisterOptions{Name: controlName})
	controls.RegisterActivityWithOptions(func(context.Context, json.RawMessage) (string, error) { return indeterminateState, nil }, activity.RegisterOptions{Name: indeterminateName})
	states.RegisterActivityWithOptions(replayStateActivity(), activity.RegisterOptions{Name: advanceName})
	for _, worker := range []sdkworker.Worker{effects, controls, states, workflows} {
		if err := worker.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(worker.Stop)
	}
}

func replayStateActivity() func(context.Context, json.RawMessage) (string, error) {
	var advances, polls atomic.Int32
	return func(_ context.Context, payload json.RawMessage) (string, error) {
		reference, err := decodeSequenceReference(payload)
		if err != nil {
			return "", errors.New("invalid fixture reference")
		}
		if reference.ExecutionID == "replay-rollover" && advances.Add(1) <= sequenceWindow {
			return progressState, nil
		}
		if reference.ExecutionID == replayPollingID {
			return replayPollingResult(polls.Add(1))
		}
		if reference.Kind == "experiment" {
			return "completed", nil
		}
		return "succeeded", nil
	}
}

func replayPollingResult(step int32) (string, error) {
	switch step {
	case 1:
		return "pending", nil
	case 2:
		return indeterminateState, nil
	case 3:
		return unavailableState, nil
	case 4:
		return "", activityFailure()
	default:
		return "succeeded", nil
	}
}

func replaySequencePolling(ctx context.Context, t *testing.T, engine sdkclient.Client, replayer sdkworker.WorkflowReplayer, vector wireVector) {
	t.Helper()
	value, err := delivery.DecodeSequence(vector.Payload)
	if err != nil {
		t.Fatal(err)
	}
	value.ExecutionID, value.PollInterval = replayPollingID, 250
	id, err := sequenceWorkflowID(value)
	if err != nil {
		t.Fatal(err)
	}
	run, err := engine.ExecuteWorkflow(ctx, sdkclient.StartWorkflowOptions{ID: id, TaskQueue: vector.Queue}, runName, value)
	if err != nil {
		t.Fatal(err)
	}
	readTerminalState(ctx, t, run, "succeeded")
	history := workflowHistory(ctx, t, engine, run)
	assertSequencePollHistory(t, history, time.Duration(value.PollInterval)*time.Millisecond)
	replayExecution(t, replayer, run, history)
}

func assertSequencePollHistory(t *testing.T, history *historypb.History, interval time.Duration) {
	t.Helper()
	const scheduled, completed, failed = enum.EVENT_TYPE_ACTIVITY_TASK_SCHEDULED, enum.EVENT_TYPE_ACTIVITY_TASK_COMPLETED, enum.EVENT_TYPE_ACTIVITY_TASK_FAILED
	const timerStarted, timerFired = enum.EVENT_TYPE_TIMER_STARTED, enum.EVENT_TYPE_TIMER_FIRED
	tracked := []enum.EventType{scheduled, completed, failed, timerStarted, timerFired}
	var events []enum.EventType
	for _, event := range history.GetEvents() {
		kind := event.GetEventType()
		if !slices.Contains(tracked, kind) {
			continue
		}
		if kind == timerStarted {
			if duration := event.GetTimerStartedEventAttributes().GetStartToFireTimeout().AsDuration(); duration != interval {
				t.Fatalf("poll timer duration = %s, want %s", duration, interval)
			}
		}
		events = append(events, kind)
	}
	want := []enum.EventType{
		scheduled, completed, timerStarted, timerFired, // pending
		scheduled, completed, timerStarted, timerFired, // indeterminate
		scheduled, completed, timerStarted, timerFired, // unavailable
		scheduled, failed, timerStarted, timerFired, // activity failure becomes unavailable
		scheduled, completed, // succeeded
	}
	if !slices.Equal(events, want) {
		t.Fatalf("activity and timer history = %v, want %v", events, want)
	}
}

func checkQuery(ctx context.Context, t *testing.T, engine sdkclient.Client, run sdkclient.WorkflowRun, name string, want json.RawMessage) {
	t.Helper()
	response, err := engine.QueryWorkflow(ctx, run.GetID(), run.GetRunID(), name)
	var value json.RawMessage
	if err != nil || response.Get(&value) != nil || !equalJSON(want, value) {
		t.Fatalf("%s query returned %s, error %v", name, value, err)
	}
}

func workflowHistory(ctx context.Context, t *testing.T, engine sdkclient.Client, run sdkclient.WorkflowRun) *historypb.History {
	t.Helper()
	events := engine.GetWorkflowHistory(ctx, run.GetID(), run.GetRunID(), false, enum.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT)
	history := &historypb.History{}
	for events.HasNext() {
		event, err := events.Next()
		if err != nil {
			t.Fatal(err)
		}
		history.Events = append(history.Events, event)
	}
	if len(history.GetEvents()) == 0 {
		t.Fatal("Temporal returned an empty workflow history")
	}
	return history
}

func replayExecution(t *testing.T, replayer sdkworker.WorkflowReplayer, run sdkclient.WorkflowRun, events *historypb.History) {
	t.Helper()
	options := sdkworker.ReplayWorkflowHistoryOptions{OriginalExecution: workflow.Execution{ID: run.GetID(), RunID: run.GetRunID()}}
	if err := replayer.ReplayWorkflowHistoryWithOptions(nil, events, options); err != nil {
		t.Fatal(err)
	}
}

func replayRollover(ctx context.Context, t *testing.T, engine sdkclient.Client, replayer sdkworker.WorkflowReplayer, vector wireVector) {
	t.Helper()
	value, err := delivery.DecodeSequence(vector.Payload)
	if err != nil {
		t.Fatal(err)
	}
	value.ExecutionID = "replay-rollover"
	id, err := sequenceWorkflowID(value)
	if err != nil {
		t.Fatal(err)
	}
	first, err := engine.ExecuteWorkflow(ctx, sdkclient.StartWorkflowOptions{ID: id, TaskQueue: vector.Queue}, runName, value)
	if err != nil {
		t.Fatal(err)
	}
	initialRunID := first.GetRunID()
	readTerminalState(ctx, t, first, "succeeded")
	initial := engine.GetWorkflow(ctx, first.GetID(), initialRunID)
	history := workflowHistory(ctx, t, engine, initial)
	checkSequenceAttempts(t, history)
	replayExecution(t, replayer, initial, history)
	events := history.GetEvents()
	continuation := events[len(events)-1].GetWorkflowExecutionContinuedAsNewEventAttributes()
	if continuation.GetNewExecutionRunId() == "" {
		t.Fatal("runtime sequence did not continue as new")
	}
	latest := engine.GetWorkflow(ctx, first.GetID(), continuation.GetNewExecutionRunId())
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	checkQuery(ctx, t, engine, latest, sequenceQuery, raw)
	replayExecution(t, replayer, latest, workflowHistory(ctx, t, engine, latest))
}

func checkSequenceAttempts(t *testing.T, history *historypb.History) {
	t.Helper()
	deliveries := 0
	for _, event := range history.GetEvents() {
		scheduled := event.GetActivityTaskScheduledEventAttributes()
		if scheduled == nil {
			continue
		}
		if name, attempts := scheduled.GetActivityType().GetName(), scheduled.GetRetryPolicy().GetMaximumAttempts(); name != advanceName || attempts != 1 {
			t.Fatalf("sequence activity %q has %d attempts, want %q with one attempt", name, attempts, advanceName)
		}
		deliveries++
	}
	if deliveries != sequenceWindow {
		t.Fatalf("scheduled %d sequence activities before rollover, want %d", deliveries, sequenceWindow)
	}
}

func replayOperationFailure(ctx context.Context, t *testing.T, engine *temporalClient, replayer sdkworker.WorkflowReplayer, vectors pythonVectors) {
	t.Helper()
	bound, _ := vectors.Request.Binding.Value()
	if err := bound.OperationId.UnmarshalJSON([]byte(`"replay-failed-operation"`)); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(bound)
	if err != nil || vectors.Request.Binding.UnmarshalJSON(raw) != nil {
		t.Fatal("could not update the replay fixture binding")
	}
	config := DefaultConfiguration()
	config.WorkerIdentity = "worker-1"
	adapter := dispatcher{client: engine, config: config}
	payload, id, err := adapter.bind(vectors.Request)
	if err != nil {
		t.Fatal(err)
	}
	run, err := engine.sdk.ExecuteWorkflow(ctx, sdkclient.StartWorkflowOptions{ID: id, TaskQueue: config.WorkflowQueue}, operationName, payload)
	if err != nil {
		t.Fatal(err)
	}
	readTerminalState(ctx, t, run, indeterminateState)
	replayExecution(t, replayer, run, workflowHistory(ctx, t, engine.sdk, run))
}

func readTerminalState(ctx context.Context, t *testing.T, run sdkclient.WorkflowRun, want string) {
	t.Helper()
	var state string
	if err := run.Get(ctx, &state); err != nil || state != want {
		t.Fatalf("workflow state = %q, %v, want %q", state, err, want)
	}
}
