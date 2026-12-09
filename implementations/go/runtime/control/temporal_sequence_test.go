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
	config := temporal.DefaultConfiguration()
	config.WorkflowQueue = "raes.sequence-fixture"
	config.EffectQueue = "raes.sequence-fixture.effects"
	config.ControlQueue = "raes.sequence-fixture.controls"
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
}

func assertRunSequence(t *testing.T, connection temporal.Client, historyClient sdkclient.Client, dispatcher temporal.Adapter, config temporal.Configuration) {
	t.Helper()
	owner, ledger, plan := plannerRuntime(t)
	actor := startupIdentity("operator")
	worker := sequenceWorker("run-state-worker")
	options := SequenceOptions{Kind: "run", ScopeID: owner.scope, ExecutionID: "temporal-ledger-run", WorkerID: worker.ActorRef(), StateQueue: "run-state", Plan: plan}
	ref := assertSequenceDelivered(t, connection, historyClient, dispatcher, config, owner, actor, worker, options, "succeeded")
	if len(ledger.records) != 1 {
		t.Fatalf("run dispatched %d operations", len(ledger.records))
	}
	authority, err := owner.WorkerAuthority(t.Context(), worker)
	if err != nil {
		t.Fatal(err)
	}
	if state, err := authority.AdvanceRuntime(t.Context(), ref); err != nil || state != "succeeded" || len(ledger.records) != 1 {
		t.Fatalf("state replay changed effects: %q, %v", state, err)
	}
}

func assertExperimentSequence(t *testing.T, connection temporal.Client, historyClient sdkclient.Client, dispatcher temporal.Adapter, config temporal.Configuration) {
	t.Helper()
	input := experimentRealizationFixture(t)
	owner, ledger := experimentRuntimeOwner(t, input)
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
	options := SequenceOptions{Kind: "experiment", ScopeID: id, ExecutionID: "temporal-ledger-experiment", WorkerID: worker.ActorRef(), StateQueue: "experiment-state"}
	assertSequenceDelivered(t, connection, historyClient, dispatcher, config, owner, actor, worker, options, "cancelled")
	if len(ledger.decisions) != 3 || len(ledger.records) != 0 {
		t.Fatal("experiment delivery repeated a decision or mounted a run")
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
	if options.Kind == "run" {
		startAuthority = probe
	}
	stop := startTemporalStateWorker(t, connection, config, ref, startAuthority)
	id, err := dispatcher.SubmitRuntime(t.Context(), ref)
	if err != nil {
		t.Fatal(err)
	}
	if options.Kind == "run" {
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
	if err = engine.GetWorkflow(ctx, id, "").Get(ctx, &state); err != nil || state != want {
		t.Fatalf("sequence ended with %q, %v, want %q", state, err, want)
	}
	if replayed, err := dispatcher.SubmitRuntime(t.Context(), ref); err != nil || replayed != id {
		t.Fatalf("sequence replay: %q, %v", replayed, err)
	}
	stop()
	return ref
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
