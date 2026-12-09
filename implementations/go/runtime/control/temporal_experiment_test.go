package control

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	sdkclient "go.temporal.io/sdk/client"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
	"github.com/OpenRAE/rae/implementations/go/runtime/temporal"
)

type temporalExperimentLedger struct {
	open func() store.DurableStore
	live store.DurableStore
}

func openTemporalExperimentLedger(t *testing.T) temporalExperimentLedger {
	t.Helper()
	open := temporalFixtureStore(t)
	return temporalExperimentLedger{open: open, live: open()}
}

func assertExperimentWorkerReplacement(t *testing.T, connection temporal.Client, engine sdkclient.Client, dispatcher temporal.Adapter, config temporal.Configuration) {
	t.Helper()
	input := experimentRealizationFixture(t)
	trialStores := make(map[string]temporalExperimentLedger)
	entries, _ := input.Plan.Entries.Value()
	for _, entry := range entries {
		run, _ := entry.RunId.Value()
		trialStores[run] = openTemporalExperimentLedger(t)
	}
	root := openTemporalExperimentLedger(t)
	lease := acquireTemporalFixtureLease(t, root.live, "target:"+input.BackendKey.ComponentName)
	owner := experimentOwnerWithLedger(t, input, root.live, lease)
	configureTemporalExperimentBackend(t, owner, input.RealizationEnvelope.JSON())
	actor := experimentTestActor{startupIdentity("operator"), owner.targetRef()}
	worker := experimentSequenceWorker{sequenceWorker("experiment-replacement-worker"), owner.targetRef()}
	services := readTemporalExperimentServices(t)
	id, err := owner.AdmitExperiment(t.Context(), actor, ExperimentRequest{Inputs: input, Services: services, StoreFactory: func(_ context.Context, run string) (provider.AtomicStore, error) {
		return trialStores[run].live, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	options := SequenceOptions{Kind: "experiment", ScopeID: id, ExecutionID: "temporal-experiment-replacement",
		WorkerID: worker.ActorRef(), StateQueue: config.WorkflowQueue + ".experiment-replacement", PollInterval: 250 * time.Millisecond}
	ref := assertSequenceDelivered(t, connection, engine, dispatcher, config, owner, actor, worker, options, "completed")
	assertRetainedExperiment(t, owner, actor, worker, ref, trialStores, root)
}

func assertRetainedExperiment(t *testing.T, owner *runtimeOwner, actor, worker Identity, ref execution.RuntimeSequenceReference,
	trialStores map[string]temporalExperimentLedger, root temporalExperimentLedger) {
	t.Helper()
	results, err := owner.ExperimentResults(t.Context(), actor, ref.ScopeID)
	if err != nil || len(results) != len(trialStores) {
		t.Fatalf("experiment retained %d trial results, want %d: %v", len(results), len(trialStores), err)
	}
	decisions, err := root.live.LoadRuntimeDecisions(t.Context())
	terminals := 0
	for _, decision := range decisions {
		if decision.SchemaVersion() == "runtime-trial-terminal/v1" {
			terminals++
		}
	}
	if err != nil || terminals != len(trialStores) {
		t.Fatalf("experiment retained %d trial terminal decisions, want %d: %v", terminals, len(trialStores), err)
	}
	if state, advanceErr := owner.AdvanceSequence(t.Context(), worker, ref); advanceErr != nil || state != "completed" {
		t.Fatalf("experiment replay = %q, %v", state, advanceErr)
	}
	assertRetainedExperimentDecisions(t, root.live, decisions)
	assertReopenedExperimentLedgers(t, owner, root, trialStores, decisions, results)
}

func assertReopenedExperimentLedgers(t *testing.T, owner *runtimeOwner, root temporalExperimentLedger,
	trialStores map[string]temporalExperimentLedger, decisions []provider.RuntimeDecision, results []TrialUnitResult) {
	t.Helper()
	snapshots := make(map[string]provider.SnapshotState, len(trialStores))
	for run, fixture := range trialStores {
		before, err := fixture.live.LoadSnapshotState(t.Context())
		if err != nil || before.Revision == 0 {
			t.Fatalf("trial %q did not retain a snapshot: %v", run, err)
		}
		snapshots[run] = before
	}
	if err := owner.Close(); err != nil {
		t.Fatal(err)
	}
	target := owner.targetRef()
	reopened := root.reopen(t, target, owner.scope)
	assertRetainedExperimentDecisions(t, reopened, decisions)
	assertSequenceOperationCount(t, reopened, 0)
	for _, result := range results {
		run, _ := result.CleanupReceipt.RunId.Value()
		before, ok := snapshots[run]
		if !ok {
			t.Fatalf("unexpected result for trial %q", run)
		}
		ledger := trialStores[run].reopen(t, target, "run:"+run)
		after, err := ledger.LoadSnapshotState(t.Context())
		if err != nil || after.Revision != before.Revision || !sameWire(after.Snapshot, before.Snapshot) {
			t.Fatalf("trial %q reopened with a different snapshot: %v", run, err)
		}
		assertRetainedTrialOperations(t, run, result, ledger)
		delete(snapshots, run)
	}
}

//nolint:ireturn // Reopening acquires an ordinary store lease.
func (fixture temporalExperimentLedger) reopen(t *testing.T, target, scope string) store.DurableStore {
	t.Helper()
	ledger := fixture.open()
	acquireTemporalFixtureLease(t, ledger, target)
	if err := ledger.AdmitRuntime(t.Context(), target, scope); err != nil {
		t.Fatal(err)
	}
	return ledger
}

func assertRetainedExperimentDecisions(t *testing.T, ledger provider.AtomicStore, decisions []provider.RuntimeDecision) {
	t.Helper()
	retained, err := ledger.LoadRuntimeDecisions(t.Context())
	if err != nil || !slices.EqualFunc(decisions, retained, func(a, b provider.RuntimeDecision) bool {
		return provider.ValidateIdenticalDecision(a, b) == nil
	}) {
		t.Fatalf("retained experiment decisions changed: %v", err)
	}
}

func assertRetainedTrialOperations(t *testing.T, run string, result TrialUnitResult, ledger provider.AtomicStore) {
	t.Helper()
	outcome, _ := result.CleanupReceipt.TrialOutcome.Value()
	if outcome != stateSucceeded || len(result.OperationReceipts) == 0 {
		t.Fatalf("trial %q did not retain successful operation and cleanup receipts", run)
	}
	records, err := ledger.LoadRecords(t.Context())
	if err != nil || len(records) != len(result.OperationReceipts) {
		t.Fatalf("trial %q retained %d operations, want %d: %v", run, len(records), len(result.OperationReceipts), err)
	}
	for _, receipt := range result.OperationReceipts {
		id, _ := receipt.OperationId.Value()
		record, found := records[id]
		if !found || !sameWire(record.Receipt(), receipt) {
			t.Fatalf("trial %q is missing succeeded operation %q", run, id)
		}
		state, _ := record.Status().State.Value()
		if string(state) != stateSucceeded {
			t.Fatalf("trial %q operation %q did not succeed: %s", run, id, state)
		}
	}
}

func configureTemporalExperimentBackend(t *testing.T, owner *runtimeOwner, input json.RawMessage) {
	t.Helper()
	var envelope binding.RealizationEnvelopeV1
	if err := json.Unmarshal(input, &envelope); err != nil {
		t.Fatal(err)
	}
	provisioner, err := stub.NewProvisionerWithConfiguration(stub.Configuration{Envelope: &envelope})
	if err != nil {
		t.Fatal(err)
	}
	configuration, _ := envelope.Configuration.Value()
	configurationDigest, _ := configuration.ConfigurationDigest.Value()
	envelopeDigest, _ := envelope.Digest.Value()
	owner.target.components.Provisioner = temporalExperimentProvisioner{provisioner, envelopeDigest, configurationDigest}
}

type temporalExperimentProvisioner struct {
	backend.Provisioner

	envelope, configuration string
}

func (p temporalExperimentProvisioner) Apply(ctx context.Context, plan binding.ProvisioningPlanV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	result, err := p.Provisioner.Apply(ctx, plan, snapshot)
	if err != nil || !result.Success {
		return result, err
	}
	// This synthetic backend reports the Linux guest from the compiler fixture.
	operationID, _ := plan.OperationId.Value()
	var operation string
	if err = json.Unmarshal(operationID, &operation); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	result.OperationalRealizationObservations = append(result.OperationalRealizationObservations, runtimecontract.RealizationObservationDisclosure{
		Address: "provision.node.primary", FieldPath: "nodes.primary.operating-system", Domain: "runtime-realization", RequirementKind: "operating-system",
		VerificationScope: "presence", ObservationStrength: "guest-observed", BindingVerified: true,
		OperationID: &operation, EnvelopeDigest: &p.envelope, ConfigurationDigest: &p.configuration,
		ObserverVersion: new("guest-os-release/v1"), Sequence: new(int64(1)),
		OperatingSystem: &runtimecontract.ObservedOperatingSystemIdentity{Family: "linux", Distribution: "ubuntu", Version: "22.04"},
	})
	return result, nil
}

type temporalExperimentServices struct {
	experimentAdmissionFixture

	evidence binding.ExperimentEvidenceRecordV1
	receipt  binding.TrialCleanupReceiptV1
}

func readTemporalExperimentServices(t *testing.T) *temporalExperimentServices {
	t.Helper()
	var reference struct {
		Cases []struct {
			Name         string `json:"name"`
			Observations []struct {
				Observation struct {
					Kind     string                               `json:"kind"`
					Evidence []binding.ExperimentEvidenceRecordV1 `json:"evidence"`
					Receipt  binding.TrialCleanupReceiptV1        `json:"receipt"`
				} `json:"observation"`
			} `json:"observations"`
		} `json:"cases"`
	}
	readMaterializationFixture(t, "../experiment/testdata/records-reference.json", &reference)
	result := &temporalExperimentServices{}
	for _, candidate := range reference.Cases {
		if candidate.Name != "cleaned-without-science" {
			continue
		}
		for _, row := range candidate.Observations {
			switch row.Observation.Kind {
			case "capture":
				if len(row.Observation.Evidence) == 1 {
					result.evidence = row.Observation.Evidence[0]
				}
			case "cleanup":
				result.receipt = row.Observation.Receipt
			}
		}
	}
	if !result.receipt.ReceiptId.Present() || !result.evidence.EvidenceRecordId.Present() {
		t.Fatal("experiment reference evidence is missing")
	}
	return result
}

func (service *temporalExperimentServices) Observe(_ context.Context, request TrialUnitRequest, _ binding.RuntimeSnapshotV1) (TrialExecutionObservation, error) {
	evidence, err := service.trialEvidence(request, "evidence:ceased")
	return TrialExecutionObservation{State: stateSucceeded, Ceased: true, Evidence: []binding.ExperimentEvidenceRecordV1{evidence}}, err
}

func (service *temporalExperimentServices) Cleanup(_ context.Context, request TrialUnitRequest, outcome string, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, TrialCleanupObservation, error) {
	entries, _ := request.Plan.Entries.Value()
	entry := entries[request.PlanEntryID]
	run, _ := entry.RunId.Value()
	controls, _ := entry.ExecutionControls.Value()
	plan, _ := controls.CleanupPlanRef.Value()
	receipt := service.receipt
	clean, cleanErr := service.trialEvidence(request, "evidence:clean")
	destroy, destroyErr := service.trialEvidence(request, "evidence:destroy")
	resources, _ := snapshot.Entries.Value()
	err := errors.Join(cleanErr, destroyErr, setField(&receipt.RunId, run), setField(&receipt.CleanupPlanRef, plan),
		setField(&receipt.ReceiptId, "cleanup:"+request.ExecutionAttemptID), setField(&receipt.PlanEntryId, request.PlanEntryID),
		setField(&receipt.ExecutionAttemptId, request.ExecutionAttemptID), setField(&receipt.TrialOutcome, outcome),
		setField(&snapshot.Entries, map[string]json.RawMessage{}))
	return runtimecontract.ApplyResult{Success: err == nil, Snapshot: snapshot, ChangedAddresses: slices.Sorted(maps.Keys(resources))}, TrialCleanupObservation{
		Receipt: receipt, Evidence: []binding.ExperimentEvidenceRecordV1{clean, destroy},
	}, err
}

func (service *temporalExperimentServices) trialEvidence(request TrialUnitRequest, id string) (binding.ExperimentEvidenceRecordV1, error) {
	entries, _ := request.Plan.Entries.Value()
	run, _ := entries[request.PlanEntryID].RunId.Value()
	evidence := service.evidence
	ref, _ := evidence.RunRef.Value()
	err := errors.Join(setField(&ref.RefId, run), setField(&evidence.RunRef, ref), setField(&evidence.EvidenceRecordId, id))
	return evidence, err
}
