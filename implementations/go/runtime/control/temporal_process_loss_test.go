package control

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sdkclient "go.temporal.io/sdk/client"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
	"github.com/OpenRAE/rae/implementations/go/runtime/temporal"
)

const (
	crashBeforeGrant   = "before-grant"
	crashAfterGrant    = "after-grant"
	crashAfterDispatch = "after-dispatch"
	crashAfterTerminal = "after-terminal"
	crashExitCode      = 86
)

func TestTemporalOperationProcessLoss(t *testing.T) {
	address := temporalFixtureAddress(t)
	host := os.Getenv("RAES_TEST_PG_HOST")
	if host == "" {
		if os.Getenv("RAES_GO_TEMPORAL_INTEGRATION") == "1" {
			t.Fatal("process-loss verification requires the PostgreSQL fixture")
		}
		t.Skip("requires the disposable PostgreSQL fixture")
	}
	for _, test := range []struct {
		phase, state         string
		consumed, dispatched bool
	}{
		{crashBeforeGrant, stateCancelled, false, false},
		{crashAfterGrant, stateIndeterminate, true, false},
		{crashAfterDispatch, stateIndeterminate, true, true},
		{crashAfterTerminal, stateSucceeded, true, true},
	} {
		t.Run(test.phase, func(t *testing.T) {
			namespace := "go_crash_" + strings.ToLower(rand.Text())
			fixture := crashFixture{phase: test.phase, address: address, host: host, namespace: namespace, witness: filepath.Join(t.TempDir(), "effect-witness")}
			if err := store.InitializePostgreSQL(t.Context(), fixture.database(), "integration-only"); err != nil {
				t.Fatal(err)
			}
			crashOperationProcess(t, fixture)
			verifyCrashRecovery(t, fixture, test.state, test.consumed, test.dispatched)
		})
	}
}

type crashFixture struct{ phase, address, host, namespace, witness string }

func (fixture crashFixture) database() store.PostgreSQLConfig {
	return store.PostgreSQLConfig{Host: fixture.host, Database: "rae_ledger", User: "rae_ledger", Namespace: fixture.namespace, TLSMode: "disable"}
}

func (fixture crashFixture) configuration() temporal.Configuration {
	cfg := temporal.DefaultConfiguration()
	cfg.WorkerIdentity = "worker:temporal-crash"
	cfg.WorkflowQueue = "raes.crash." + fixture.namespace
	cfg.EffectQueue = cfg.WorkflowQueue + ".effects"
	cfg.ControlQueue = cfg.WorkflowQueue + ".control"
	cfg.RPCBudget = 10 * time.Second
	return cfg
}

func crashOperationProcess(t *testing.T, fixture crashFixture) {
	t.Helper()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	process := exec.CommandContext(ctx, binary, "-test.run=^TestTemporalCrashFixture$", "-test.timeout=35s") //nolint:gosec // Re-exec uses the current test executable with fixed arguments.
	process.Env = []string{"RAES_GO_CRASH_PHASE=" + fixture.phase, "RAES_TEST_TEMPORAL_ADDRESS=" + fixture.address,
		"RAES_TEST_PG_HOST=" + fixture.host, "RAES_GO_CRASH_LEDGER=" + fixture.namespace, "RAES_GO_CRASH_WITNESS=" + fixture.witness}
	output, err := process.CombinedOutput()
	stopped, ok := errors.AsType[*exec.ExitError](err)
	if !ok || stopped.ExitCode() != crashExitCode {
		t.Fatalf("fixture missed the controlled exit: %v\n%s", err, output)
	}
}

// TestTemporalCrashFixture runs only in the isolated test child. Each crash
// deliberately terminates the worker and ledger owner without a clean shutdown.
func TestTemporalCrashFixture(t *testing.T) {
	phase := os.Getenv("RAES_GO_CRASH_PHASE")
	switch phase {
	case "":
		t.Skip("process-loss child only")
	case crashBeforeGrant, crashAfterGrant, crashAfterDispatch, crashAfterTerminal:
	default:
		t.Fatal("unknown process-loss boundary")
	}
	fixture := crashFixture{phase: phase, address: os.Getenv("RAES_TEST_TEMPORAL_ADDRESS"), host: os.Getenv("RAES_TEST_PG_HOST"),
		namespace: os.Getenv("RAES_GO_CRASH_LEDGER"), witness: os.Getenv("RAES_GO_CRASH_WITNESS")}
	ledger, lease := openCrashLedger(t, fixture)
	component := &crashingTemporalProvider{temporalLedgerProvider: newTemporalLedgerProvider(t, ledger), fixture: fixture}
	owner, client := openCrashOwner(t, fixture, ledger, lease, component)
	config := fixture.configuration()
	authority, err := owner.WorkerAuthority(t.Context(), sequenceWorker(config.WorkerIdentity))
	if err != nil {
		t.Fatal(err)
	}
	crash := crashingWorkerAuthority{WorkerAuthority: authority, phase: phase}
	workers, err := temporal.NewWorker(client, config, temporal.WorkerOptions{Provider: component, EffectAuthority: crash, ControlAuthority: crash})
	if err != nil {
		t.Fatal(err)
	}
	runTemporalFixtureWorker(t, workers)
	receipt, err := owner.submitProviderEffect(t.Context(), startupIdentity("operator"), workerEffectFixture())
	if accepted, _ := receipt.Accepted.Value(); err != nil || !accepted {
		t.Fatalf("process-loss operation was refused: %v", err)
	}
	// The parent checks the exit code and retained ledger. Waiting here leaves
	// the worker's PostgreSQL ownership session free to reach the crash boundary.
	timer := time.NewTimer(25 * time.Second)
	defer timer.Stop()
	<-timer.C
	t.Fatalf("process-loss fixture did not reach %q", phase)
}

//nolint:ireturn // Only an owned production ledger leaves this fixture.
func openCrashLedger(t *testing.T, fixture crashFixture) (store.DurableStore, provider.OwnerLease) {
	t.Helper()
	ledger, err := store.NewPostgreSQL(fixture.database(), "integration-only")
	if err != nil {
		t.Fatal(err)
	}
	var lease provider.OwnerLease
	waitTemporal(t, func() bool { lease, err = ledger.Acquire(t.Context(), "target:stub"); return err == nil })
	t.Cleanup(func() {
		if closeErr := errors.Join(ledger.Close(), lease.Close()); closeErr != nil {
			t.Error(closeErr)
		}
	})
	return ledger, lease
}

//nolint:ireturn // The host keeps the approved Temporal client interface.
func openCrashOwner(t *testing.T, fixture crashFixture, ledger provider.AtomicStore, lease provider.OwnerLease, component backend.OperationProvider) (*runtimeOwner, temporal.Client) {
	t.Helper()
	client, err := temporal.Dial(t.Context(), temporal.ClientOptions{Endpoint: fixture.address})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := client.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	dispatcher, err := temporal.New(client, fixture.configuration())
	if err != nil {
		t.Fatal(err)
	}
	supervision := temporalSupervision()
	supervision.Execution = 15 * time.Second
	owner, err := newRuntimeOwner(t.Context(), &runtimeTarget{name: "stub", components: Components{Operations: component}}, Options{
		Profile: profile.P1, Store: ledger, Lease: lease, Authority: startupAuthority{}, Clock: testStartupClock,
		Evidence: providerExecutionEvidence{}, Distributed: dispatcher, Supervision: supervision,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := owner.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	return owner, client
}

func verifyCrashRecovery(t *testing.T, fixture crashFixture, want string, consumed, dispatched bool) {
	t.Helper()
	ledger, lease := openCrashLedger(t, fixture)
	component := newTemporalLedgerProvider(t, ledger)
	owner, connection := openCrashOwner(t, fixture, ledger, lease, component)
	startRecoveredOperationWorker(t, owner, connection, fixture, component)
	awaitRecoveredOperation(t, fixture, retainedCrashOperation(t, ledger), want)
	assertRecoveredOperation(t, owner, retainedCrashOperation(t, ledger), want, consumed)
	data, err := os.ReadFile(fixture.witness)
	switch {
	case dispatched && (err != nil || string(data) != "one-effect\n"):
		t.Fatalf("effect witness = %q, %v", data, err)
	case !dispatched && !errors.Is(err, os.ErrNotExist):
		t.Fatal("an unused or unreturned grant produced an effect")
	}
	if component.starts.Load() != 0 {
		t.Fatal("the restarted owner repeated the effect")
	}
	audit, err := ledger.ReadAudit(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, entry := range audit {
		if strings.HasSuffix(entry.Action, "_terminal") {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("terminal audit events = %d, want one", count)
	}
}

//nolint:ireturn // Only the ledger-owned operation record leaves this fixture.
func retainedCrashOperation(t *testing.T, ledger store.DurableStore) provider.OperationRecord {
	t.Helper()
	records, err := ledger.LoadRecords(t.Context())
	if err != nil || len(records) != 1 {
		t.Fatalf("recovered record count = %d, %v", len(records), err)
	}
	for _, record := range records {
		return record
	}
	return nil
}

func awaitRecoveredOperation(t *testing.T, fixture crashFixture, record provider.OperationRecord, want string) {
	t.Helper()
	invocation := provider.OperationData(record).Invocation
	if invocation == nil || invocation.Delivery == nil {
		t.Fatal("startup recovery lost the Temporal delivery binding")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
	defer cancel()
	engine, err := sdkclient.DialContext(ctx, sdkclient.Options{HostPort: fixture.address, Namespace: fixture.configuration().Namespace})
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	var state string
	if err = engine.GetWorkflow(ctx, invocation.Delivery.WorkflowID, "").Get(ctx, &state); err != nil || state != want {
		t.Fatalf("recovered Temporal workflow state = %q, %v, want %q", state, err, want)
	}
}

func startRecoveredOperationWorker(t *testing.T, owner *runtimeOwner, connection temporal.Client, fixture crashFixture, component backend.OperationProvider) {
	t.Helper()
	config := fixture.configuration()
	authority, err := owner.WorkerAuthority(t.Context(), sequenceWorker(config.WorkerIdentity))
	if err != nil {
		t.Fatal(err)
	}
	workers, err := temporal.NewWorker(connection, config, temporal.WorkerOptions{Provider: component, EffectAuthority: authority, ControlAuthority: authority})
	if err != nil {
		t.Fatal(err)
	}
	runTemporalFixtureWorker(t, workers)
}

func assertRecoveredOperation(t *testing.T, owner *runtimeOwner, record provider.OperationRecord, want string, consumed bool) {
	t.Helper()
	state, _ := record.Status().State.Value()
	invocation := provider.OperationData(record).Invocation
	if string(state) != want || invocation == nil || invocation.Consumed != consumed {
		t.Fatalf("recovered state = %s, expected %s and consumption %t", state, want, consumed)
	}
	if want != stateSucceeded {
		assertStartupRecoveryDiagnostic(t, record.Status(), consumed)
	}
	replay, err := owner.submitProviderEffect(t.Context(), startupIdentity("operator"), workerEffectFixture())
	if err != nil || !sameCarrier(replay, record.Receipt()) {
		t.Fatalf("restart did not replay the retained receipt: %v", err)
	}
}

func assertStartupRecoveryDiagnostic(t *testing.T, status binding.OperationStatusV1, consumed bool) {
	t.Helper()
	want := "runtime.control-plane.recovery-effect-absent"
	if consumed {
		want = "runtime.control-plane.recovery-effect-unobservable"
	}
	diagnostics, _ := status.Diagnostics.Value()
	for _, diagnostic := range diagnostics {
		code, _ := diagnostic.Code.Value()
		if code == want {
			return
		}
	}
	t.Fatalf("the terminal status lacks the startup recovery diagnostic %q", want)
}

type crashingWorkerAuthority struct {
	execution.WorkerAuthority

	phase string
}

func (authority crashingWorkerAuthority) Claim(ctx context.Context, reference execution.EngineReference, caps binding.BackendOperationCapabilitiesV1,
	response binding.BackendOperationResponseV1) (execution.InvocationGrant, error) {
	if authority.phase == crashBeforeGrant {
		os.Exit(crashExitCode)
	}
	grant, err := authority.WorkerAuthority.Claim(ctx, reference, caps, response)
	if err == nil && authority.phase == crashAfterGrant {
		os.Exit(crashExitCode)
	}
	return grant, err
}

func (authority crashingWorkerAuthority) Publish(ctx context.Context, reference execution.EngineReference, response binding.BackendOperationResponseV1) (binding.OperationStatusV1, error) {
	status, err := authority.WorkerAuthority.Publish(ctx, reference, response)
	state, _ := status.State.Value()
	if err == nil && state == stateSucceeded && authority.phase == crashAfterTerminal {
		os.Exit(crashExitCode)
	}
	return status, err
}

type crashingTemporalProvider struct {
	*temporalLedgerProvider

	fixture crashFixture
}

func (component *crashingTemporalProvider) StartOperation(ctx context.Context, request binding.BackendOperationRequestV1) (binding.BackendOperationResponseV1, error) {
	response, err := component.temporalLedgerProvider.StartOperation(ctx, request)
	if err != nil {
		return response, err
	}
	file, err := os.OpenFile(component.fixture.witness, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return response, err
	}
	_, writeErr := file.WriteString("one-effect\n")
	if err = errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return response, err
	}
	if component.fixture.phase == crashAfterDispatch {
		os.Exit(crashExitCode)
	}
	return response, nil
}

func (component *crashingTemporalProvider) ObserveOperation(ctx context.Context, control binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	invocation, err := component.controlInvocation(ctx, control)
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	snapshot, err := component.ledger.LoadSnapshotState(ctx)
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	result, err := commitmentOf(snapshot.Snapshot)
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	return makeProviderResponse(invocation.Request, nextResponseSequence(invocation), map[string]any{
		"kind": "outcome", "proposed_state": "succeeded", "satisfaction": "satisfied", "release_gates_satisfied": true, "cancellation_established": false,
		"result": map[string]any{"contract_id": "runtime-snapshot-v1", "artifact_id": "fixture-result", "digest": result},
		"effects": map[string]any{"effect": "complete", "cessation_established": true, "residual_scope": []string{}, "residual_state": nil, "external_fence": nil,
			"evidence_refs": []map[string]string{{"contract_id": "backend-materialization-attestation-v1", "artifact_id": "fixture-evidence", "digest": digest.SHA256([]byte("effect"))}}},
	})
}
