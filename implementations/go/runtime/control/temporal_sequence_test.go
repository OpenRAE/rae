package control

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	sdkclient "go.temporal.io/sdk/client"

	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/runtime/temporal"
)

func TestTemporalSequenceDelivery(t *testing.T) {
	address := temporalFixtureAddress(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	connection, err := temporal.Dial(ctx, temporal.ClientOptions{Endpoint: address})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := connection.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	historyClient, err := sdkclient.DialContext(ctx, sdkclient.Options{HostPort: address, Namespace: "default"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(historyClient.Close)
	config := temporalFixtureConfiguration("sequence")
	// A workflow-only Go worker has no reason to invoke the operation fixture in this test.
	backendAuthority := unusedTemporalAuthority{}
	workflows, err := temporal.NewWorker(connection, config, temporal.WorkerOptions{Provider: &providerExecutionTestBackend{},
		EffectAuthority: backendAuthority, ControlAuthority: backendAuthority})
	if err != nil {
		t.Fatal(err)
	}
	runTemporalFixtureWorker(t, workflows)
	dispatcher, err := temporal.New(connection, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("run", func(t *testing.T) {
		assertRunSequence(t, connection, historyClient, dispatcher, config)
	})
	t.Run("experiment", func(t *testing.T) {
		assertExperimentSequence(t, connection, historyClient, dispatcher, config)
	})
	t.Run("experiment replacement", func(t *testing.T) {
		assertExperimentWorkerReplacement(t, connection, historyClient, dispatcher, config)
	})
}

func assertRunSequence(t *testing.T, connection temporal.Client, historyClient sdkclient.Client, dispatcher temporal.Adapter, config temporal.Configuration) {
	t.Helper()
	ledger, lease := temporalFixtureLedger(t, "target:stub")
	owner, plan := plannerRuntimeWithLedger(t, "name: example\nnodes:\n  server: {type: compute}\n", nil, ledger, lease)
	actor := startupIdentity("operator")
	worker := sequenceWorker("run-state-worker")
	options := SequenceOptions{Kind: "run", ScopeID: owner.scope, ExecutionID: "temporal-ledger-run",
		WorkerID: worker.ActorRef(), StateQueue: config.WorkflowQueue + ".run", Plan: plan}
	ref := assertSequenceDelivered(t, connection, historyClient, dispatcher, config, owner, actor, worker, options, "succeeded")
	assertSequenceOperationCount(t, ledger, 1)
	authority, err := owner.WorkerAuthority(t.Context(), worker)
	if err != nil {
		t.Fatal(err)
	}
	if state, err := authority.AdvanceRuntime(t.Context(), ref); err != nil || state != "succeeded" {
		t.Fatalf("state replay changed effects: %q, %v", state, err)
	}
	assertSequenceOperationCount(t, ledger, 1)
}

func assertExperimentSequence(t *testing.T, connection temporal.Client, historyClient sdkclient.Client, dispatcher temporal.Adapter, config temporal.Configuration) {
	t.Helper()
	input := experimentRealizationFixture(t)
	ledger, lease := temporalFixtureLedger(t, "target:"+input.BackendKey.ComponentName)
	owner := experimentOwnerWithLedger(t, input, ledger, lease)
	actor := experimentTestActor{startupIdentity("operator"), owner.targetRef()}
	worker := experimentSequenceWorker{sequenceWorker("experiment-state-worker"), owner.targetRef()}
	id, err := owner.AdmitExperiment(t.Context(), actor, ExperimentRequest{Inputs: input, Services: &experimentAdmissionFixture{}, StoreFactory: func(context.Context, string) (provider.AtomicStore, error) {
		return nil, errors.New("cancelled experiment must not mount a run")
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err = owner.CancelExperiment(t.Context(), actor, id); err != nil {
		t.Fatal(err)
	}
	options := SequenceOptions{Kind: "experiment", ScopeID: id, ExecutionID: "temporal-ledger-experiment",
		WorkerID: worker.ActorRef(), StateQueue: config.WorkflowQueue + ".experiment"}
	assertSequenceDelivered(t, connection, historyClient, dispatcher, config, owner, actor, worker, options, "cancelled")
	decisions, err := ledger.LoadRuntimeDecisions(t.Context())
	if err != nil || len(decisions) != 3 {
		t.Fatalf("experiment delivery retained %d decisions, want 3: %v", len(decisions), err)
	}
	assertSequenceOperationCount(t, ledger, 0)
}

func assertSequenceOperationCount(t *testing.T, ledger provider.AtomicStore, want int) {
	t.Helper()
	records, err := ledger.LoadRecords(t.Context())
	if err != nil || len(records) != want {
		t.Fatalf("sequence ledger retained %d operations, want %d: %v", len(records), want, err)
	}
}

// Only the sequence workflows in this test use an authority.
type unusedTemporalAuthority struct{ execution.WorkerAuthority }

func assertSequenceDelivered(t *testing.T, connection temporal.Client, engine sdkclient.Client, dispatcher temporal.Adapter,
	config temporal.Configuration, owner *runtimeOwner, actor, worker Identity, options SequenceOptions, want string) execution.RuntimeSequenceReference {
	t.Helper()
	owner.distributed = dispatcher
	rejected := options
	rejected.StateQueue = config.EffectQueue
	if _, err := owner.BindSequence(t.Context(), actor, rejected); err == nil {
		t.Fatal("bound a sequence to a reserved queue")
	}
	ref, err := owner.BindSequence(t.Context(), actor, options)
	if err != nil {
		t.Fatal(err)
	}
	// This fixture runs provider operations locally.
	owner.distributed = nil
	authority, err := owner.WorkerAuthority(t.Context(), worker)
	if err != nil {
		t.Fatal(err)
	}
	first := make(chan struct{})
	probe := &replacementProbe{WorkerAuthority: authority, first: first}
	startAuthority := authority
	replace := want != "cancelled"
	if replace {
		startAuthority = probe
	}
	stop := startTemporalStateWorker(t, connection, config, ref, startAuthority)
	id, err := dispatcher.SubmitRuntime(t.Context(), ref)
	if err != nil {
		t.Fatal(err)
	}
	runID := temporalSequenceRunID(t, engine, id)
	if replace {
		select {
		case <-first:
		case <-time.After(15 * time.Second):
			t.Fatal("first worker did not commit progress")
		}
		stop()
		stop = startTemporalStateWorker(t, connection, config, ref, authority)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	var state string
	if err = engine.GetWorkflow(ctx, id, runID).Get(ctx, &state); err != nil || state != want {
		t.Fatalf("sequence ended with %q, %v, want %q", state, err, want)
	}
	if replayed, replayErr := dispatcher.SubmitRuntime(t.Context(), ref); replayErr != nil || replayed != id {
		t.Fatalf("sequence replay: %q, %v", replayed, replayErr)
	}
	if after := temporalSequenceRunID(t, engine, id); after != runID {
		t.Fatalf("sequence replay replaced Temporal execution %q with %q", runID, after)
	}
	stop()
	return ref
}

func temporalSequenceRunID(t *testing.T, engine sdkclient.Client, id string) string {
	t.Helper()
	description, err := engine.DescribeWorkflow(t.Context(), id, "")
	if err != nil {
		t.Fatal(err)
	}
	runID := description.RawResponse.GetWorkflowExecutionInfo().GetExecution().GetRunId()
	if runID == "" {
		t.Fatal("Temporal did not return an execution run ID")
	}
	return runID
}

func startTemporalStateWorker(t *testing.T, connection temporal.Client, config temporal.Configuration, ref execution.RuntimeSequenceReference, authority execution.WorkerAuthority) func() {
	t.Helper()
	worker, err := temporal.NewRuntimeWorker(connection, config, temporal.RuntimeWorkerOptions{StateQueue: ref.StateQueue, WorkerIdentity: ref.WorkerID, Authority: authority})
	if err != nil {
		t.Fatal(err)
	}
	return runTemporalFixtureWorker(t, worker)
}

type replacementProbe struct {
	execution.WorkerAuthority

	first    chan struct{}
	advanced atomic.Bool
}

func (probe *replacementProbe) AdvanceRuntime(ctx context.Context, reference execution.RuntimeSequenceReference) (string, error) {
	if probe.advanced.Load() {
		return "pending", nil
	}
	state, err := probe.WorkerAuthority.AdvanceRuntime(ctx, reference)
	if err == nil && state == stateProgress && probe.advanced.CompareAndSwap(false, true) {
		close(probe.first)
		return "pending", nil
	}
	return state, err
}
