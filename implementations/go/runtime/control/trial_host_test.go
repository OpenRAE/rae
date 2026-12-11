package control

import (
	"context"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/processor/trial"
	"github.com/OpenRAE/rae/implementations/go/runtime/experiment"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type trialStoreFixture struct {
	*startupStore

	leaseCalls int
}

//nolint:ireturn // The store returns the provider-owned lease interface.
func (store *trialStoreFixture) Acquire(_ context.Context, target string) (provider.OwnerLease, error) {
	if target != store.target {
		return nil, provider.ErrConflict
	}
	store.leaseCalls++
	return &ownerLease{}, nil
}

type trialServiceFixture struct {
	TrialRuntimeServices

	cleanup  binding.TrialCleanupReceiptV1
	verified int
	stops    int
	admitted int
}

func (service *trialServiceFixture) Admit(ctx context.Context, request TrialUnitRequest) error {
	if ctx.Value(extensionContextKey{}) == nil || request.PlanEntryID != "entry-a" {
		return errors.New("unbound trial admission")
	}
	service.admitted++
	return nil
}

func (*trialServiceFixture) Configure(_ context.Context, _ TrialUnitRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, TrialConfigurationObservation, error) {
	return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, TrialConfigurationObservation{}, nil
}

func (*trialServiceFixture) Observe(context.Context, TrialUnitRequest, binding.RuntimeSnapshotV1) (TrialExecutionObservation, error) {
	return TrialExecutionObservation{State: stateSucceeded, Ceased: true}, nil
}

func (*trialServiceFixture) Capture(_ context.Context, _ TrialUnitRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, TrialCaptureObservation, error) {
	return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, TrialCaptureObservation{Complete: true}, nil
}

func (service *trialServiceFixture) Cleanup(_ context.Context, _ TrialUnitRequest, _ string, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, TrialCleanupObservation, error) {
	return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, TrialCleanupObservation{Receipt: service.cleanup}, nil
}

func (service *trialServiceFixture) Stop(_ context.Context, _ TrialUnitRequest, _ string, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	service.stops++
	return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, nil
}

func (service *trialServiceFixture) Verify(context.Context, TrialUnitRequest, TrialObservation) error {
	service.verified++
	return nil
}

func (*trialServiceFixture) PrepareRetry(_ context.Context, _ TrialUnitRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, TrialRetryObservation, error) {
	return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, TrialRetryObservation{Ready: true}, nil
}

func TestTrialHostRetainsOneReceiptPerPhaseInItsRun(t *testing.T) {
	root, rootStore := emptyOwner(t)
	request := trialRequestFixture(t)
	input := experiment.Trial{RunID: "run-a", Plan: request.Plan, PlanEntryID: request.PlanEntryID, ExecutionAttemptID: request.ExecutionAttemptID,
		Realization: trial.Realization{SnapshotDigest: request.InstantiatedSDLDigest, ProvisioningPlan: request.ProvisioningPlan,
			OrchestrationPlan: request.OrchestrationPlan, EvaluationPlan: request.EvaluationPlan}}
	store := &trialStoreFixture{startupStore: pendingStore(t, stateRunning)}
	store.run = "run:run-a"
	clear(store.records)
	service := &trialServiceFixture{}
	readMaterializationFixture(t, "../../../../contracts/fixtures/control-plane/trial-cleanup-receipt-v1/valid/cancellation.json", &service.cleanup)
	actor := startupIdentity("operator")
	host := &trialHost{owner: root, identity: actor, actor: experimentIdentity(actor), services: service,
		storeFactory: func(_ context.Context, run string) (provider.AtomicStore, error) {
			if run != input.RunID {
				return nil, provider.ErrConflict
			}
			return store, nil
		}}
	input.Identity = host.actor
	checkRetainedTrialPhases(t, host, input)
	if err := host.Cancel(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	if err := host.Cancel(t.Context(), input); err != nil || service.stops != 1 {
		t.Fatalf("cancellation retry dispatched again: %v", err)
	}
	checkTrialRecordsRejectConflictingAttempt(t, host, input, store)
	checkTrialHostSummary(t, host, input, service, store, rootStore)
}

func TestTrialHostAdvancesOnlyItsMountedRun(t *testing.T) {
	root, rootStore, plan := plannerRuntimeConfigured(t, "name: example\nnodes:\n  server: {type: compute}\n", func(
		_ *binding.BackendManifestV2, _ *Components, options *planning.Options,
	) {
		options.Scope = &planning.Scope{RunID: new("run-a"), InstantiationID: new("entry-a")}
	})
	request := trialRequestFixture(t)
	input := experiment.Trial{RunID: "run-a", Plan: request.Plan, PlanEntryID: request.PlanEntryID, ExecutionAttemptID: request.ExecutionAttemptID,
		Realization: trial.Realization{SnapshotDigest: request.InstantiatedSDLDigest, ExecutionPlan: plan, ProvisioningPlan: plan.Provisioning(),
			OrchestrationPlan: plan.Orchestration(), EvaluationPlan: plan.Evaluation()}}
	store := &trialStoreFixture{startupStore: pendingStore(t, stateRunning)}
	store.run = "run:run-a"
	clear(store.records)
	service := &trialServiceFixture{}
	actor := startupIdentity("operator")
	host := &trialHost{owner: root, identity: actor, actor: experimentIdentity(actor), services: service,
		storeFactory: func(_ context.Context, run string) (provider.AtomicStore, error) {
			if run != input.RunID {
				return nil, provider.ErrConflict
			}
			return store, nil
		}}
	if err := host.Authorize(t.Context(), host.actor, "trial-1"); err != nil {
		t.Fatal(err)
	}
	if err := host.Authorize(t.Context(), experimentIdentity(startupIdentity("other")), "trial-1"); err == nil {
		t.Fatal("foreign actor obtained trial authority")
	}
	if cut, err := host.Admit(t.Context(), input); err != nil || !validReference(cut) || service.admitted != 1 {
		t.Fatalf("admission returned %q and called the service %d times: %v", cut, service.admitted, err)
	}
	checkTrialRunProgram(t, host, input)
	if len(rootStore.records) != 0 || len(store.records) != 1 || store.leaseCalls != 1 {
		t.Fatalf("trial executed outside its run: root %d, trial %d, leases %d", len(rootStore.records), len(store.records), store.leaseCalls)
	}
	checkTrialRecordsRejectAliasedReceipt(t, host, input, store)
	checkTrialRecordsExcludeForeignTarget(t, host, input, store)
}

func checkTrialRunProgram(t *testing.T, host *trialHost, input experiment.Trial) {
	t.Helper()
	for phase := range 6 {
		if progress, err := host.Advance(t.Context(), input); err != nil || progress.State != stateProgress {
			t.Fatalf("trial phase %d did not advance: %+v, %v", phase, progress, err)
		}
	}
	if progress, err := host.Advance(t.Context(), input); err != nil || progress.State != stateSucceeded {
		t.Fatalf("trial run did not retain completion: %+v, %v", progress, err)
	}
	record, err := host.Records(t.Context(), input)
	operations := record.OperationRefs[input.ExecutionAttemptID]
	if err != nil || len(operations) != 1 || record.OperationStates[operations[0]] != stateSucceeded ||
		len(record.OperationReceipts) != 1 {
		t.Fatalf("provisioning receipt did not join the trial attempt: %v, %v", operations, err)
	}
}

func checkTrialRecordsExcludeForeignTarget(t *testing.T, host *trialHost, input experiment.Trial, store *trialStoreFixture) {
	t.Helper()
	child, err := host.mountedRun(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	claim, err := child.bindClaim(host.identity, provisioningDomain, "foreign-target",
		requestCommitment{valueFree: digest.SHA256([]byte("foreign trial operation"))})
	if err != nil {
		t.Fatal(err)
	}
	claim.scope.TargetScope = "target:other"
	record, err := child.newClaim(claim, stateSucceeded)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := record.Receipt().OperationId.Value()
	store.records[id] = record
	decision, err := runtimeDecisionFrom(runPhaseRow{
		SchemaVersion: runPhaseVersion, RunScope: child.scope, ExecutionID: input.ExecutionAttemptID,
		Phase: 6, State: stateSucceeded, OperationIDs: []string{id},
	})
	if err != nil {
		t.Fatal(err)
	}
	store.decisions = append(store.decisions, decision)
	source, err := host.Records(t.Context(), input)
	if err != nil || len(source.OperationReceipts) != 1 || source.OperationStates[id] != "" {
		t.Fatalf("trial evidence admitted a receipt from another target: %v, %v", source.OperationStates, err)
	}
}

func checkTrialRecordsRejectAliasedReceipt(t *testing.T, host *trialHost, input experiment.Trial, store *trialStoreFixture) {
	t.Helper()
	const alias = "aliased-trial-operation"
	for _, record := range store.records {
		store.records[alias] = record
		break
	}
	source, err := host.Records(t.Context(), input)
	delete(store.records, alias)
	if category, _ := fault.CategoryOf(err); category != fault.EvidenceIntegrity || len(source.OperationReceipts) != 0 {
		t.Fatalf("trial supplied evidence from a ledger alias: %v", err)
	}
}

func checkTrialRecordsRejectConflictingAttempt(t *testing.T, host *trialHost, input experiment.Trial, store *trialStoreFixture) {
	t.Helper()
	var observedOperation string
	for id, record := range store.records {
		if len(provider.OperationData(record).TrialObservation) != 0 {
			observedOperation = id
			break
		}
	}
	if observedOperation == "" {
		t.Fatal("trial fixture did not retain a phase observation")
	}
	foreign, err := runtimeDecisionFrom(runPhaseRow{
		SchemaVersion: runPhaseVersion, RunScope: store.run, ExecutionID: "different-attempt",
		Phase: 1, State: stateSucceeded, OperationIDs: []string{observedOperation},
	})
	if err != nil {
		t.Fatal(err)
	}
	store.decisions = append(store.decisions, foreign)
	source, err := host.Records(t.Context(), input)
	store.decisions = store.decisions[:len(store.decisions)-1]
	if category, _ := fault.CategoryOf(err); category != fault.EvidenceIntegrity || len(source.OperationReceipts) != 0 {
		t.Fatalf("trial accepted conflicting attempt coordinates: %v", err)
	}
}

func checkRetainedTrialPhases(t *testing.T, host *trialHost, input experiment.Trial) {
	t.Helper()
	for _, test := range []struct {
		kind  string
		apply func(context.Context, experiment.Trial) (experiment.Phase, error)
	}{
		{"configuration", host.Configure},
		{"capture", host.Capture},
		{cleanupPhase, func(ctx context.Context, input experiment.Trial) (experiment.Phase, error) {
			return host.Cleanup(ctx, input, cancellationAction)
		}},
		{retryPhase, host.PrepareRetry},
	} {
		for range 2 {
			phase, err := test.apply(t.Context(), input)
			if err != nil || phase.State != stateSucceeded || phase.Observation == nil || phase.Observation.Kind != test.kind {
				t.Fatalf("%s did not replay the retained result: %+v, %v", test.kind, phase, err)
			}
		}
	}
}

func checkTrialHostSummary(t *testing.T, host *trialHost, input experiment.Trial, service *trialServiceFixture, store *trialStoreFixture, root *startupStore) {
	t.Helper()
	result, err := host.Observe(t.Context(), input)
	if err != nil || !result.Ceased || result.State != stateSucceeded || !sameWire(result.Snapshot, store.snapshot.Snapshot) {
		t.Fatalf("execution observation was detached from the retained run: %v", err)
	}
	if verifyErr := host.Verify(t.Context(), input, result); verifyErr != nil || service.verified != 5 {
		t.Fatalf("post-replay observations were verified again or missed verification: %v", verifyErr)
	}
	result.Kind = "unrecognized"
	if verifyErr := host.Verify(t.Context(), input, result); verifyErr == nil {
		t.Fatal("an unrecognized trial observation reached the service")
	}
	retained, err := host.Records(t.Context(), input)
	if err != nil || len(retained.OperationRefs[input.ExecutionAttemptID]) != 5 || len(retained.OperationReceipts) != 5 ||
		len(root.records) != 0 || store.leaseCalls != 1 {
		t.Fatalf("trial evidence was not isolated to one leased run: %v", err)
	}
	if retireErr := host.Retire(t.Context(), input); retireErr != nil {
		t.Fatal(retireErr)
	}
	if retired, retireErr := host.IsRetired(t.Context(), input); retireErr != nil || !retired {
		t.Fatalf("trial retirement was not retained: %v", retireErr)
	}
	if closeErr := host.owner.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	reopened := *host
	reopened.owner = reopenWorkflowFixture(t, host.owner, root)
	restored, err := reopened.Records(t.Context(), input)
	if err != nil || !sameWire(retained, restored) || store.leaseCalls != 2 || service.verified != 5 {
		t.Fatalf("reopened trial lost its retired run evidence: %v", err)
	}
}
