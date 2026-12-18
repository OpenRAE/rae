package control

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor/trial"
	"github.com/OpenRAE/rae/implementations/go/runtime/experiment"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
)

func TestAssignedTrialPublicRoundTripKeepsTheOriginalAttempt(t *testing.T) {
	for _, captureFailure := range []bool{false, true} {
		t.Run(map[bool]string{false: "complete-capture", true: "failed-capture"}[captureFailure], func(t *testing.T) { checkAssignedPublicRoundTrip(t, captureFailure) })
	}
}

func checkAssignedPublicRoundTrip(t *testing.T, captureFailure bool) {
	t.Helper()

	inputs := experimentRealizationFixture(t)
	fixture, _ := experimentRuntimeOwner(t, inputs)
	coordinator := assignedPublicOwner(t, fixture.target, inputs)
	workerDirectory := t.TempDir()
	worker := assignedPublicOwnerWithStore(t, fixture.target, inputs, assignedSQLiteStore(t, workerDirectory))
	actor := experimentTestActor{startupIdentity("operator"), coordinator.targetRef()}
	workerActor := experimentTestActor{startupIdentity("worker-a"), worker.targetRef()}
	var services TrialRuntimeServices = readTemporalExperimentServices(t)
	if captureFailure {
		services = &failedAssignedCapture{readTemporalExperimentServices(t)}
	}
	verifier := &originalAssignedReader{t: t, identity: workerActor}
	factory := assignedSQLiteRunStores(t, inputs)
	id, err := coordinator.AdmitExperiment(t.Context(), actor, ExperimentRequest{Inputs: inputs, Services: services, StoreFactory: factory, OutcomeVerifier: verifier})
	if err != nil {
		t.Fatal(err)
	}
	schedule, err := experimentSchedule(inputs)
	if err != nil {
		t.Fatal(err)
	}
	assignment, err := coordinator.AssignTrial(t.Context(), actor, id, schedule[0], "worker-a", 1)
	if err != nil {
		t.Fatal(err)
	}
	bound, err := worker.BindAssignedTrial(t.Context(), workerActor, AssignedTrialRequest{Assignment: assignment, Inputs: inputs, Services: services, StoreFactory: factory})
	if err != nil {
		t.Fatal(err)
	}
	checkAssignedPublicRedelivery(t, worker, workerActor, assignment, inputs, services, factory, bound)
	verifier.binding = bound
	checkAssignedPublicControls(t, coordinator, actor, id, bound, workerActor)
	partial, err := coordinator.ExperimentRecords(t.Context(), actor, id, experiment.RecordOptions{})
	if err != nil || partial.Accounting.StartedRuns != 1 || partial.Accounting.UnresolvedRuns != 1 {
		t.Fatalf("assigned start accounting: %+v %v", partial.Accounting, err)
	}
	verifier.binding = bound
	if _, err = worker.AdvanceExperiment(t.Context(), workerActor, id); err == nil {
		t.Fatal("worker admitted a second experiment")
	}
	result, err := bound.ExecuteTrial(t.Context(), workerActor, bound.Request())
	if err != nil {
		t.Fatal(err)
	}
	if result.CleanupReceipt.ExecutionAttemptId.IsZero() {
		t.Fatal("worker lost the original attempt")
	}
	outcome, err := bound.Outcome(t.Context(), workerActor)
	if err != nil {
		t.Fatal(err)
	}
	checkAssignedOutcomeRefusals(t, coordinator, actor, id, outcome, verifier)
	bound = resumeAssignedPublicWorker(t, worker, fixture.target, inputs, workerActor, assignment, services, factory, workerDirectory)
	verifier.binding = bound
	resumed, err := bound.Outcome(t.Context(), workerActor)
	if err != nil || !sameWire(resumed, outcome) {
		t.Fatalf("worker recovery changed original facts: %v", err)
	}
	checkAssignedPublicResult(t, coordinator, actor, id, outcome, result)
	capture, _ := outcome.CaptureState.Value()
	if (capture == "failed") != captureFailure {
		t.Fatalf("worker changed capture result: %s", capture)
	}
}

func checkAssignedPublicResult(t *testing.T, coordinator *runtimeOwner, actor Identity, id string, outcome binding.TrialOutcomeV1, result TrialUnitResult) {
	t.Helper()
	progress, err := coordinator.IngestTrialOutcome(t.Context(), actor, id, outcome)
	if err != nil || progress.State != "completed" {
		t.Fatalf("ingestion: %+v %v", progress, err)
	}
	if _, err = coordinator.IngestTrialOutcome(t.Context(), actor, id, outcome); err != nil {
		t.Fatal(err)
	}
	results, err := coordinator.ExperimentResults(t.Context(), actor, id)
	if err != nil || len(results) != 1 || !sameWire(results[0], result) {
		t.Fatalf("original results: %d %v", len(results), err)
	}
	entry, _ := result.CleanupReceipt.PlanEntryId.Value()
	selected, err := coordinator.AdvanceTrial(t.Context(), actor, id, entry)
	if err != nil || selected.State != "completed" {
		t.Fatalf("assigned terminal policy: %+v %v", selected, err)
	}
	complete, err := coordinator.ExperimentRecords(t.Context(), actor, id, experiment.RecordOptions{})
	if err != nil || complete.Accounting.StartedRuns != 1 || complete.Accounting.UnresolvedRuns != 0 {
		t.Fatalf("assigned completion accounting: %+v %v", complete.Accounting, err)
	}
}

type originalAssignedReader struct {
	t        *testing.T
	identity Identity
	binding  AssignedTrial
	failure  error
}

func (r *originalAssignedReader) VerifyOutcome(ctx context.Context, request TrialUnitRequest, outcome binding.TrialOutcomeV1) error {
	if r.failure != nil {
		return r.failure
	}
	// This installed reader uses its native evidence owner. The public control
	// plane keeps refusing callback reentry through its administration API.
	bound, ok := r.binding.(*assignedTrialBinding)
	if !ok {
		return invalidJournalRecord()
	}
	original, err := bound.bound.Outcome(ctx, experimentIdentity(r.identity))
	if err != nil {
		return err
	}
	left, leftErr := commitmentOf(r.binding.Request())
	right, rightErr := commitmentOf(request)
	if leftErr != nil || rightErr != nil || left != right || !sameWire(original, outcome) {
		return invalidJournalRecord()
	}
	return nil
}

func experimentSchedule(input trial.RealizationInputs) ([]string, error) {
	schedule, err := trial.PlanBatchSchedule(input.Plan)
	entries := make([]string, len(schedule.Entries))
	for i, entry := range schedule.Entries {
		entries[i] = entry.PlanEntryID
	}
	return entries, err
}

func assignedPublicOwner(t *testing.T, target *runtimeTarget, inputs trial.RealizationInputs) *runtimeOwner {
	t.Helper()
	return assignedPublicOwnerWithStore(t, target, inputs, store.NewMemory())
}

func assignedPublicOwnerWithStore(t *testing.T, target *runtimeTarget, inputs trial.RealizationInputs, ledger provider.AtomicStore) *runtimeOwner {
	t.Helper()
	options := Options{Profile: profile.P0, Store: ledger, Authority: startupAuthority{}, Clock: testStartupClock}
	if durable, ok := ledger.(store.DurableStore); ok {
		options.Profile = profile.P1
		options.Lease = acquireTemporalFixtureLease(t, durable, "target:"+target.name)
		options.Supervision = productionStoreSupervision()
	}
	owner, err := newRuntimeOwner(t.Context(), &runtimeTarget{name: target.name, manifest: target.manifest}, options)
	if err != nil {
		t.Fatal(err)
	}
	configureTemporalExperimentBackend(t, owner, inputs.RealizationEnvelope.JSON())
	t.Cleanup(func() {
		if err := owner.Close(); err != nil {
			t.Error(err)
		}
	})
	return owner
}

func resumeAssignedPublicWorker(t *testing.T, worker *runtimeOwner, target *runtimeTarget, inputs trial.RealizationInputs, identity Identity, assignment binding.AssignedTrialV1, services TrialRuntimeServices, factory func(context.Context, string) (provider.AtomicStore, error), directory string) AssignedTrial { //nolint:ireturn // Recovery must return the same sealed public owner type.
	t.Helper()
	if err := worker.Close(); err != nil {
		t.Fatal(err)
	}
	recovered := assignedPublicOwnerWithStore(t, target, inputs, assignedSQLiteStore(t, directory))
	bound, err := recovered.BindAssignedTrial(t.Context(), identity, AssignedTrialRequest{Assignment: assignment, Inputs: inputs, Services: services, StoreFactory: factory})
	if err != nil {
		t.Fatal(err)
	}
	return bound
}

func checkAssignedOutcomeRefusals(t *testing.T, coordinator *runtimeOwner, actor Identity, id string, outcome binding.TrialOutcomeV1, verifier *originalAssignedReader) {
	t.Helper()
	before, err := coordinator.store.LoadRuntimeDecisions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"assignment_digest", "progress", "facts", "operations", "observed_at", "owner"} {
		changed := mutatedAssignedOutcome(t, outcome, field)
		if _, err = coordinator.IngestTrialOutcome(t.Context(), actor, id, changed); err == nil {
			t.Fatal("foreign or regressed outcome accepted")
		}
	}
	verifier.failure = errors.New("fixture original evidence unavailable")
	if _, err = coordinator.IngestTrialOutcome(t.Context(), actor, id, outcome); err == nil {
		t.Fatal("missing original evidence accepted")
	}
	verifier.failure = nil
	after, err := coordinator.store.LoadRuntimeDecisions(t.Context())
	if err != nil || len(before) != len(after) {
		t.Fatalf("refusal changed retained cut: %v", err)
	}
}

func assignedSQLiteStore(t *testing.T, directory string) store.DurableStore { //nolint:ireturn // Exercise the existing durable store contract.
	t.Helper()
	ledger, err := store.NewSQLite(directory)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := ledger.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	return ledger
}

func assignedSQLiteRunStores(t *testing.T, inputs trial.RealizationInputs) func(context.Context, string) (provider.AtomicStore, error) {
	t.Helper()
	directories := map[string]string{}
	entries, _ := inputs.Plan.Entries.Value()
	for _, entry := range entries {
		run, _ := entry.RunId.Value()
		directories[run] = t.TempDir()
	}
	return func(_ context.Context, run string) (provider.AtomicStore, error) {
		directory, ok := directories[run]
		if !ok {
			return nil, invalidCommand()
		}
		return store.NewSQLite(directory)
	}
}

func checkAssignedPublicControls(t *testing.T, coordinator *runtimeOwner, actor Identity, id string, bound AssignedTrial, worker Identity) {
	t.Helper()
	initial, err := bound.Outcome(t.Context(), worker)
	if err != nil {
		t.Fatal(err)
	}
	checksum, _ := initial.AssignmentDigest.Value()
	if _, err = coordinator.IngestTrialOutcome(t.Context(), actor, id, initial); err != nil {
		t.Fatal(err)
	}
	control, err := coordinator.AssignedTrialControl(t.Context(), actor, id, checksum)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = bound.Advance(t.Context(), worker, &control); err != nil {
		t.Fatal(err)
	}
	partial, err := bound.Outcome(t.Context(), worker)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = coordinator.IngestTrialOutcome(t.Context(), actor, id, partial); err != nil {
		t.Fatal(err)
	}
	request := bound.Request()
	progress, err := coordinator.AdvanceTrial(t.Context(), actor, id, request.PlanEntryID)
	if err != nil || progress.State != "pending" {
		t.Fatalf("unverified worker progress: %+v %v", progress, err)
	}
	request.ExecutionAttemptID = "foreign"
	if _, err = bound.ExecuteTrial(t.Context(), worker, request); err == nil {
		t.Fatal("worker executed a foreign attempt")
	}
}

func mutatedAssignedOutcome(t *testing.T, outcome binding.TrialOutcomeV1, field string) binding.TrialOutcomeV1 {
	t.Helper()
	raw, err := json.Marshal(outcome)
	if err != nil {
		t.Fatal(err)
	}
	var view map[string]any
	if err = json.Unmarshal(raw, &view); err != nil {
		t.Fatal(err)
	}
	view[field] = "foreign"
	if field == "facts" || field == "operations" {
		view[field] = []any{}
	}
	if field == "observed_at" {
		delete(view, field)
		facts, ok := view["facts"].([]any)
		if !ok || len(facts) == 0 {
			t.Fatal("fixture facts missing")
		}
		fact, ok := facts[0].(map[string]any)
		if !ok {
			t.Fatal("fixture fact invalid")
		}
		fact[field] = "2000-01-01T00:00:00Z"
	}
	if field == "owner" {
		delete(view, field)
		changeAssignedOperationOwner(t, view)
	}
	raw, err = json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	var changed binding.TrialOutcomeV1
	if err = json.Unmarshal(raw, &changed); err != nil {
		t.Fatal(err)
	}
	return changed
}

type failedAssignedCapture struct{ *temporalExperimentServices }

func (*failedAssignedCapture) Capture(_ context.Context, _ TrialUnitRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, TrialCaptureObservation, error) {
	return runtimecontract.ApplyResult{Success: false, Snapshot: snapshot}, TrialCaptureObservation{}, nil
}

func checkAssignedPublicRedelivery(t *testing.T, worker *runtimeOwner, workerActor Identity, assignment binding.AssignedTrialV1, inputs trial.RealizationInputs, services TrialRuntimeServices, factory func(context.Context, string) (provider.AtomicStore, error), bound AssignedTrial) {
	t.Helper()
	replay, err := worker.BindAssignedTrial(t.Context(), workerActor, AssignedTrialRequest{Assignment: assignment, Inputs: inputs, Services: services, StoreFactory: factory})
	if err != nil || replay != bound {
		t.Fatalf("worker redelivery: %v", err)
	}
	changed := inputs
	changed.Plan = binding.AdmittedTrialPlanV1{}
	if _, err = worker.BindAssignedTrial(t.Context(), workerActor, AssignedTrialRequest{Assignment: assignment, Inputs: changed, Services: services, StoreFactory: factory}); err == nil {
		t.Fatal("cached worker accepted changed original inputs")
	}
}

func changeAssignedOperationOwner(t *testing.T, view map[string]any) {
	t.Helper()
	operations, ok := view["operations"].([]any)
	if !ok || len(operations) == 0 {
		t.Fatal("fixture operations missing")
	}
	for _, operation := range operations {
		fields := assignedFixtureObject(t, operation)
		for _, kind := range []string{"receipt", "status"} {
			record := assignedFixtureObject(t, fields[kind])
			context := assignedFixtureObject(t, record["context"])
			context["actor_id"] = "foreign"
		}
	}
}

func assignedFixtureObject(t *testing.T, value any) map[string]any {
	t.Helper()
	object, ok := value.(map[string]any)
	if !ok {
		t.Fatal("fixture object invalid")
	}
	return object
}
