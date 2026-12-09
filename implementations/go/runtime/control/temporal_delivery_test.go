package control

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/internal/runtime/delivery"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
	"github.com/OpenRAE/rae/implementations/go/runtime/temporal"
)

func TestTemporalLedgerDelivery(t *testing.T) {
	owner, ledger, component, dispatcher := startTemporalOperationFixture(t)
	actor := startupIdentity("operator")
	receipt, err := owner.submitProviderEffect(t.Context(), actor, workerEffectFixture())
	if accepted, _ := receipt.Accepted.Value(); err != nil || !accepted {
		t.Fatalf("operation refused: %v", err)
	}
	id, _ := receipt.OperationId.Value()
	waitTemporal(t, func() bool { return component.starts.Load() == 1 && hasTemporalAcknowledgement(t, ledger, id) })
	control := reconcileTemporalCancellation(t, owner, ledger, component, actor, id)
	close(component.cancelled)
	waitTemporal(t, func() bool {
		status, err := owner.Operation(t.Context(), actor, id)
		if err != nil {
			t.Fatal(err)
		}
		state, _ := status.State.Value()
		return state == stateCancelled
	})
	verifyTemporalCancellationReplay(t, ledger, dispatcher, id, control)
	if len(temporalInvocation(t, ledger, id).Delivered) == 0 || component.starts.Load() != 1 || component.controls.Load() != 1 {
		t.Fatal("repeat delivery changed the committed effect or control count")
	}
}

//nolint:ireturn // This fixture returns the public Temporal adapter and store interfaces.
func startTemporalOperationFixture(t *testing.T) (*runtimeOwner, store.DurableStore, *temporalLedgerProvider, temporal.Adapter) {
	t.Helper()
	address := temporalFixtureAddress(t)
	ledger, lease := temporalFixtureLedger(t, "target:stub")
	config := temporalFixtureConfiguration("operation")
	config.EffectQueue = strings.Repeat("é", 65) + "." + config.EffectQueue
	config.ControlQueue = strings.Repeat("é", 65) + "." + config.ControlQueue
	config.WorkerIdentity = "worker:temporal"
	config.RPCBudget = 10 * time.Second
	client, err := temporal.Dial(t.Context(), temporal.ClientOptions{Endpoint: address})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := client.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	dispatcher, err := temporal.New(client, config)
	if err != nil {
		t.Fatal(err)
	}
	component := newTemporalLedgerProvider(t, ledger)
	owner, err := newRuntimeOwner(t.Context(), &runtimeTarget{name: "stub", components: Components{Operations: component}}, Options{
		Profile: profile.P1, Store: ledger, Lease: lease, Authority: startupAuthority{}, Clock: testStartupClock,
		Evidence: providerExecutionEvidence{}, Distributed: dispatcher, Supervision: temporalSupervision(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := owner.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	authority, err := owner.WorkerAuthority(t.Context(), sequenceWorker(config.WorkerIdentity))
	if err != nil {
		t.Fatal(err)
	}
	workers, err := temporal.NewWorker(client, config, temporal.WorkerOptions{Provider: component, EffectAuthority: authority, ControlAuthority: authority})
	if err != nil {
		t.Fatal(err)
	}
	runTemporalFixtureWorker(t, workers)
	return owner, ledger, component, dispatcher
}

func temporalFixtureConfiguration(kind string) temporal.Configuration {
	config := temporal.DefaultConfiguration()
	config.WorkflowQueue = "raes.fixture." + kind + "." + strings.ToLower(rand.Text())
	config.EffectQueue = config.WorkflowQueue + ".effects"
	config.ControlQueue = config.WorkflowQueue + ".control"
	return config
}

func temporalFixtureAddress(t *testing.T) string {
	t.Helper()
	address := os.Getenv("RAES_TEST_TEMPORAL_ADDRESS")
	if address == "" {
		if os.Getenv("RAES_GO_TEMPORAL_INTEGRATION") == "1" {
			t.Fatal("the locked Temporal server address is required")
		}
		t.Skip("requires the locked Temporal test server")
	}
	return address
}

//nolint:ireturn // The fixture returns the durable store and its target owner lease.
func temporalFixtureLedger(t *testing.T, target string) (store.DurableStore, provider.OwnerLease) {
	t.Helper()
	ledger := temporalFixtureStore(t)()
	return ledger, acquireTemporalFixtureLease(t, ledger, target)
}

//nolint:ireturn // Reopening a fixture uses the same durable owner contract.
func acquireTemporalFixtureLease(t *testing.T, ledger store.DurableStore, target string) provider.OwnerLease {
	t.Helper()
	lease, err := ledger.Acquire(t.Context(), target)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := lease.Close(); err != nil {
			t.Error(err)
		}
	})
	return lease
}

func temporalFixtureStore(t *testing.T) func() store.DurableStore {
	t.Helper()
	var open func() (store.DurableStore, error)
	host := os.Getenv("RAES_TEST_PG_HOST")
	if host == "" {
		if os.Getenv("RAES_GO_TEMPORAL_INTEGRATION") == "1" {
			t.Fatal("the disposable PostgreSQL fixture is required")
		}
		directory := t.TempDir()
		open = func() (store.DurableStore, error) { return store.NewSQLite(directory) }
	} else {
		config := store.PostgreSQLConfig{Host: host, Database: "rae_ledger", User: "rae_ledger", Namespace: "go_temporal_" + strings.ToLower(rand.Text()), TLSMode: "disable"}
		const password = "integration-only" // Disposable fixture credential from the runtime-supervision job.
		if err := store.InitializePostgreSQL(t.Context(), config, password); err != nil {
			t.Fatal(err)
		}
		open = func() (store.DurableStore, error) { return store.NewPostgreSQL(config, password) }
	}
	return func() store.DurableStore {
		t.Helper()
		ledger, err := open()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := ledger.Close(); err != nil {
				t.Error(err)
			}
		})
		return ledger
	}
}

func temporalSupervision() Supervision {
	budget := productionStoreSupervision()
	budget.Admission = 12 * time.Second
	budget.Observation = 12 * time.Second
	budget.Execution = 45 * time.Second
	return budget
}

func runTemporalFixtureWorker(t *testing.T, workers temporal.Worker) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- workers.Run(ctx) }()
	stop := sync.OnceFunc(func() {
		cancel()
		if err := workers.Close(); err != nil {
			t.Error(err)
		}
		if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	})
	t.Cleanup(stop)
	return stop
}

func waitTemporal(t *testing.T, ready func() bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for !ready() {
		select {
		case <-ctx.Done():
			t.Fatal("expected Temporal delivery did not reach the ledger")
		case <-ticker.C:
		}
	}
}

func hasTemporalAcknowledgement(t *testing.T, ledger provider.AtomicStore, id string) bool {
	t.Helper()
	return len(temporalInvocation(t, ledger, id).Responses) >= 2
}

func temporalInvocation(t *testing.T, ledger provider.AtomicStore, id string) *provider.InvocationState {
	t.Helper()
	records, err := ledger.LoadRecords(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	invocation := provider.OperationData(records[id]).Invocation
	if invocation == nil {
		t.Fatal("ledger has no retained invocation")
	}
	return invocation
}

func reconcileTemporalCancellation(t *testing.T, owner *runtimeOwner, ledger provider.AtomicStore,
	component *temporalLedgerProvider, actor Identity, id string) binding.BackendOperationControlV1 {
	t.Helper()
	const controlID = "temporal-cancellation"
	defer func() {
		if t.Failed() {
			cut := temporalInvocation(t, ledger, id)
			t.Logf("control calls %d, controls retained %d, controls delivered %d, replies %d", component.controls.Load(), len(cut.Controls), len(cut.Delivered), len(cut.Responses))
			t.Logf("manual grant delivered: %t", slices.Contains(cut.Delivered, controlID))
		}
	}()
	before := temporalInvocation(t, ledger, id)
	if slices.Contains(before.Delivered, controlID) {
		t.Fatal("control appears before delivery")
	}
	rawControl, err := owner.newSupervisionControl(actor, supervisionProposal{operation: id, id: controlID, action: Cancel}, before.Request)
	if err != nil {
		t.Fatal(err)
	}
	explicit := differentControlDefaults(t, rawControl)
	control, err := owner.SubmitOperationControl(t.Context(), actor, explicit)
	if err != nil {
		t.Fatal(err)
	}
	waitTemporal(t, func() bool {
		response, readErr := owner.ControlResponse(t.Context(), actor, id, controlID)
		if readErr != nil {
			t.Fatal(readErr)
		}
		return response != nil
	})
	after := temporalInvocation(t, ledger, id)
	if !slices.Contains(after.Delivered, controlID) || component.controls.Load() != 1 {
		t.Fatal("control response has no one-use ledger claim")
	}
	verifyTemporalCancellationResponse(t, owner, actor, id, controlID, control)
	return control
}

func verifyTemporalCancellationResponse(t *testing.T, owner *runtimeOwner, actor Identity, id, controlID string, control binding.BackendOperationControlV1) {
	t.Helper()
	response, err := owner.ControlResponse(t.Context(), actor, id, controlID)
	if err != nil || response == nil {
		t.Fatalf("read retained cancellation response: %v", err)
	}
	message, ok := supervisionResponseMessage(*response)
	action, _ := control.Action.Value()
	requestDigest, _ := control.RequestDigest.Value()
	responseDigest, _ := response.RequestDigest.Value()
	if !ok || action != "cancel" || message != (supervisionMessage{Kind: "control", ControlID: controlID, Disposition: "accepted"}) ||
		responseDigest != requestDigest {
		t.Fatal("cancellation action and retained response differ from the wire contract")
	}
}

func verifyTemporalCancellationReplay(t *testing.T, ledger provider.AtomicStore, dispatcher temporal.Adapter,
	id string, control binding.BackendOperationControlV1) {
	t.Helper()
	before := temporalInvocation(t, ledger, id)
	audit, err := ledger.ReadAudit(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err = dispatcher.DeliverControl(t.Context(), before.Request, control); err != nil {
		t.Fatal(err)
	}
	after := temporalInvocation(t, ledger, id)
	replayedAudit, err := ledger.ReadAudit(t.Context())
	if err != nil || !sameCarrier(before.Delivery, after.Delivery) || !slices.Equal(before.Delivered, after.Delivered) ||
		!sameCarrier(before.Responses, after.Responses) || !sameCarrier(audit, replayedAudit) {
		t.Fatalf("redelivery changed the binding, delivered controls, responses or audit: %v", err)
	}
}

type temporalLedgerProvider struct {
	providerExecutionTestBackend

	ledger           provider.AtomicStore
	starts, controls atomic.Int32
	cancelled        chan struct{}
}

func newTemporalLedgerProvider(t *testing.T, ledger provider.AtomicStore) *temporalLedgerProvider {
	t.Helper()
	component := &temporalLedgerProvider{ledger: ledger, cancelled: make(chan struct{})}
	if err := encodeTo(map[string]any{"schema_version": "backend-operation-capabilities/v1", "backend_id": "stub",
		"revision": digest.SHA256([]byte("temporal fixture")), "supported_operation_kinds": []string{"provisioning"},
		"guarantees": []string{"effect-observation", "cessation-evidence"}}, &component.caps); err != nil {
		t.Fatal(err)
	}
	return component
}

func (component *temporalLedgerProvider) StartOperation(ctx context.Context, request binding.BackendOperationRequestV1) (binding.BackendOperationResponseV1, error) {
	bound, _ := request.Binding.Value()
	id, _ := bound.OperationId.Value()
	records, err := component.ledger.LoadRecords(ctx)
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	invocation := provider.OperationData(records[id]).Invocation
	if invocation == nil || !invocation.Consumed {
		return binding.BackendOperationResponseV1{}, errors.New("effect has no committed grant")
	}
	component.starts.Add(1)
	return makeProviderResponse(request, 3, map[string]any{"kind": "acknowledgement", "disposition": "accepted", "reason": nil})
}

func (component *temporalLedgerProvider) ObserveOperation(ctx context.Context, control binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	// The fixture publishes its terminal observation only after the cancel reply.
	select {
	case <-component.cancelled:
	case <-ctx.Done():
		return binding.BackendOperationResponseV1{}, ctx.Err()
	}
	invocation, err := component.controlInvocation(ctx, control)
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	message := map[string]any{"kind": "outcome", "proposed_state": "cancelled", "satisfaction": "unsatisfied", "release_gates_satisfied": true,
		"cancellation_established": true, "effects": map[string]any{"effect": "absent", "cessation_established": true, "residual_scope": []string{},
			"evidence_refs": []map[string]string{{"contract_id": "runtime-snapshot-v1", "artifact_id": "absence", "digest": digest.SHA256([]byte("absence fixture"))}}}}
	return makeProviderResponse(invocation.Request, nextResponseSequence(invocation), message)
}

func (component *temporalLedgerProvider) CancelOperation(ctx context.Context, control binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	invocation, err := component.controlInvocation(ctx, control)
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	commitment, err := delivery.ControlDigest(control)
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	id, _ := control.ControlId.Value()
	component.controls.Add(1)
	return makeProviderResponse(invocation.Request, nextResponseSequence(invocation), map[string]any{"kind": "control", "control_id": id, "control_digest": commitment, "disposition": "accepted"})
}

func (component *temporalLedgerProvider) controlInvocation(ctx context.Context, control binding.BackendOperationControlV1) (*provider.InvocationState, error) {
	bound, _ := control.Binding.Value()
	operation, _ := bound.OperationId.Value()
	id, _ := control.ControlId.Value()
	records, err := component.ledger.LoadRecords(ctx)
	if err != nil {
		return nil, err
	}
	invocation := provider.OperationData(records[operation]).Invocation
	if invocation == nil || !slices.Contains(invocation.Delivered, id) {
		return nil, errors.New("control has no committed grant")
	}
	return invocation, nil
}

func nextResponseSequence(invocation *provider.InvocationState) int {
	sequence, _ := invocation.Responses[len(invocation.Responses)-1].Sequence.Value()
	bound, _ := sequence.Int64()
	return int(bound) + 1
}

func differentControlDefaults(t *testing.T, control binding.BackendOperationControlV1) binding.BackendOperationControlV1 {
	t.Helper()
	schemas, err := supervisionSchemas()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(control)
	if err != nil {
		t.Fatal(err)
	}
	document, err := schemas.Defaulted("backend-operation-control-v1", raw, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	var altered binding.BackendOperationControlV1
	if err = encodeTo(document, &altered); err != nil {
		t.Fatal(err)
	}
	original, _ := control.Binding.Value()
	changed, _ := altered.Binding.Value()
	if !sameWire(original, changed) {
		return altered
	}
	// This fixture has the default target/run scope. Omit the optional effect scope.
	omitField(&changed.EffectScope)
	raw, err = json.Marshal(changed)
	if err != nil {
		t.Fatal(err)
	}
	if err = altered.Binding.UnmarshalJSON(raw); err != nil {
		t.Fatal(err)
	}
	return altered
}

func omitField[T any](field *binding.Field[T]) { *field = binding.Field[T]{} }
