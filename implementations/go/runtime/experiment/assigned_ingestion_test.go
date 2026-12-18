package experiment

import (
	"context"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

// The native worker owns these records. The coordinator receives them only
// through Outcome and Ingest, with an independent readback from that worker.
type ingestionRetryHost struct {
	*retryHost

	result         *resultHost
	operationState string
	retryState     string
	retryReady     bool
}

func (h *ingestionRetryHost) Observe(ctx context.Context, request Trial) (Observation, error) {
	observation, err := h.retryHost.Observe(ctx, request)
	observation.Snapshot = h.result.snapshot
	return observation, err
}

func (h *ingestionRetryHost) PrepareRetry(ctx context.Context, request Trial) (Phase, error) {
	phase, err := h.retryHost.PrepareRetry(ctx, request)
	phase.State = h.retryState
	if phase.Observation != nil {
		phase.Observation.Reusable = h.retryReady
	}
	if settled(h.retryState) && h.retryState != termSucceeded {
		phase.Observation = nil
	}
	return phase, err
}

func (h *ingestionRetryHost) Records(ctx context.Context, request Trial) (RecordSource, error) {
	source, err := h.result.Records(ctx, request)
	if err != nil {
		return source, err
	}
	receipt, err := transportView(source.OperationReceipts[0])
	if err != nil {
		return source, err
	}
	receipt["submitted_at"] = request.StartedAt
	var retained binding.OperationReceiptV1
	if err = convert(receipt, &retained); err != nil {
		return source, err
	}
	status := map[string]any{
		"schema_version": "runtime-operation/v1", "operation_id": receipt["operation_id"],
		"domain": receipt["domain"], "state": h.operationState,
		"submitted_at": request.StartedAt, "updated_at": request.StartedAt,
		"context": receipt["context"], "diagnostics": []any{}, "changed_addresses": []any{},
	}
	if h.operationState == termIndeterminate {
		status["diagnostics"] = []any{map[string]any{
			"code": "runtime.control-plane.operation-indeterminate", "domain": "runtime",
			"address": "/state", "message": "Operation outcome could not be established; explicit resolution is required.", "severity": "error",
		}}
	}
	var observed binding.OperationStatusV1
	if err = convert(status, &observed); err != nil {
		return source, err
	}
	id := text(receipt, "operation_id")
	source.OperationReceipts = []binding.OperationReceiptV1{retained}
	source.OperationStatuses = map[string]binding.OperationStatusV1{id: observed}
	source.PhaseStates = map[string]string{}
	if h.preparations > 0 {
		source.PhaseStates[request.ExecutionAttemptID+":4"] = h.retryState
	}
	return source, nil
}

type ingestionWorkerVerifier struct{ worker AssignedTrial }

func (v ingestionWorkerVerifier) VerifyOutcome(ctx context.Context, request Trial, supplied binding.TrialOutcomeV1) error {
	original := v.worker.Request()
	if request.ExecutionAttemptID != original.ExecutionAttemptID || request.RunID != original.RunID || !same(request.Plan, original.Plan) {
		return integrity()
	}
	known, err := v.worker.Outcome(ctx, original.Identity)
	if err != nil {
		return err
	}
	if !same(known, supplied) {
		return integrity()
	}
	return nil
}

type ingestionRetryFixture struct {
	coordinator *coordinator
	worker      AssignedTrial
	host        *ingestionRetryHost
	journal     *testJournal
}

func ingestedRetry(t *testing.T, policy string, effectsAbsent bool) ingestionRetryFixture {
	t.Helper()
	host := &ingestionRetryHost{
		retryHost: &retryHost{testHost: &testHost{}, evidence: fixtureEvidence(t), effectsAbsent: effectsAbsent},
		result:    resultFixture(t), operationState: termSucceeded, retryState: termSucceeded, retryReady: true,
	}
	journal := &testJournal{}
	var c *coordinator
	for _, reference := range retryReferences(t) {
		if reference.Name == policy {
			c = runtimeCoordinator(t, newRuntimeWithInputs(t, host, journal, runtimeInputFixture(t, reference)))
			break
		}
	}
	if c == nil {
		t.Fatal("missing retry policy fixture")
	}
	c.options.Journal = atomicTestJournal{journal}
	c.options.TargetScope = "target:stub"
	assignment, err := c.Assign(t.Context(), c.options.Identity, c.slots[0].entry.PlanEntryID, "worker-a", 1)
	if err != nil {
		t.Fatal(err)
	}
	options := c.options
	options.Identity = Identity{ActorID: "worker-a", AuthorizationScope: []string{"run"}}
	options.Journal = atomicTestJournal{&testJournal{}}
	worker, err := BindAssigned(t.Context(), assignment, options)
	if err != nil {
		t.Fatal(err)
	}
	c.options.OutcomeVerifier = ingestionWorkerVerifier{worker}
	if _, err = worker.ExecuteTrial(t.Context(), options.Identity, worker.Request()); err != nil {
		t.Fatal(err)
	}
	return ingestionRetryFixture{c, worker, host, journal}
}

func (f ingestionRetryFixture) ingest(t *testing.T) {
	t.Helper()
	outcome, err := f.worker.Outcome(t.Context(), f.worker.Request().Identity)
	if err != nil {
		t.Fatal("native outcome", err)
	}
	if _, err = f.coordinator.Ingest(t.Context(), f.coordinator.options.Identity, outcome); err != nil {
		t.Fatal("original outcome ingestion", err)
	}
}

func (f ingestionRetryFixture) assertBlocked(t *testing.T, state string) {
	t.Helper()
	c := f.coordinator
	entry := c.slots[0].entry.PlanEntryID
	events := len(f.host.events)
	selected, err := c.AdvanceSelected(t.Context(), c.options.Identity, entry)
	if err != nil || selected.State != state {
		t.Fatalf("selected progress: %+v %v; want %s", selected, err, state)
	}
	general, err := c.Advance(t.Context(), c.options.Identity)
	if err != nil || general.State != state {
		t.Fatalf("general progress: %+v %v; want %s", general, err, state)
	}
	if len(slotAttempts(f.journal.records, c.id, entry)) != 1 || c.occupiedEntries(f.journal.records, "") != 1 {
		t.Fatal("unsettled original attempt released capacity or allocated a retry")
	}
	if len(f.host.events) != events {
		t.Fatal("coordinator dispatched native worker effects")
	}
	assignment, err := c.Assign(t.Context(), c.options.Identity, entry, "worker-a", 1)
	if err != nil || !same(assignment, f.worker.Assignment()) {
		t.Fatalf("unsettled original attempt changed its authorization: %v", err)
	}
	if len(c.slots) > 1 {
		if _, err = c.Assign(t.Context(), c.options.Identity, c.slots[1].entry.PlanEntryID, "worker-b", 1); err == nil {
			t.Fatal("another entry consumed occupied capacity")
		}
	}
}

func TestAssignedTrialIngestedOperationsFenceRetry(t *testing.T) {
	f := ingestedRetry(t, termReset, true)
	for _, state := range []string{"accepted", "running", termIndeterminate} {
		t.Run(state, func(t *testing.T) {
			f.host.operationState = state
			f.ingest(t)
			f.assertBlocked(t, termPending)
		})
	}
	f.host.operationState = termSucceeded
	f.ingest(t)
	c := f.coordinator
	progress, err := c.AdvanceSelected(t.Context(), c.options.Identity, c.slots[0].entry.PlanEntryID)
	if err != nil || progress.State != "ready" || len(slotAttempts(f.journal.records, c.id, c.slots[0].entry.PlanEntryID)) != 2 {
		t.Fatalf("settled operation did not release the retry: %+v %v", progress, err)
	}
	if f.host.preparations != 0 {
		t.Fatal("effects-absent retry invoked preparation")
	}
}

func (f ingestionRetryFixture) control(t *testing.T) binding.AssignedTrialControlV1 {
	t.Helper()
	view, err := transportView(f.worker.Assignment())
	if err != nil {
		t.Fatal(err)
	}
	c := f.coordinator
	control, err := c.AssignmentControl(t.Context(), c.options.Identity, assignmentDigest(view))
	if err != nil {
		t.Fatal(err)
	}
	return control
}

func (f ingestionRetryFixture) advancePreparation(t *testing.T) {
	t.Helper()
	control := f.control(t)
	prepare, _ := control.PrepareRetry.Value()
	if !prepare {
		t.Fatal("original preparation was not requested")
	}
	if _, err := f.worker.Advance(t.Context(), f.worker.Request().Identity, &control); err != nil {
		t.Fatal(err)
	}
	f.ingest(t)
}

func (f ingestionRetryFixture) assertPreparationRequest(t *testing.T, want bool) {
	t.Helper()
	control := f.control(t)
	prepare, _ := control.PrepareRetry.Value()
	if prepare != want {
		t.Fatal("preparation request did not retain the native phase state")
	}
}

func TestAssignedTrialIngestedPreparationStates(t *testing.T) {
	for _, policy := range []string{termReset, termCompensate} {
		for _, state := range []string{termFailed, termCancelled, termSucceeded, termPending, termIndeterminate} {
			t.Run(policy+"/"+state, func(t *testing.T) { checkIngestedPreparation(t, policy, state) })
		}
	}
}

func checkIngestedPreparation(t *testing.T, policy, state string) {
	t.Helper()
	f := ingestedRetry(t, policy, false)
	f.host.retryState, f.host.retryReady = state, false
	f.ingest(t)
	f.advancePreparation(t)
	want := termCleanupFailed
	if state == termPending || state == termIndeterminate {
		want = state
	}
	f.assertBlocked(t, want)
	f.assertPreparationRequest(t, state == termPending || state == termIndeterminate)
	if f.host.preparations != 1 {
		t.Fatal("coordinator invoked worker preparation")
	}
	c := f.coordinator
	if err := c.Cancel(t.Context(), c.options.Identity); err != nil {
		t.Fatal(err)
	}
	f.assertBlocked(t, want)
	f.assertPreparationRequest(t, false)
}

func TestAssignedTrialIngestedPreparationSettles(t *testing.T) {
	for _, policy := range []string{termReset, termCompensate} {
		t.Run(policy, func(t *testing.T) { checkPreparationSettlement(t, policy) })
	}
}

func checkPreparationSettlement(t *testing.T, policy string) {
	t.Helper()
	f := ingestedRetry(t, policy, false)
	f.ingest(t)
	// The same original ready observation can precede native settlement.
	for _, state := range []string{termPending, termIndeterminate, termSucceeded} {
		f.host.retryState = state
		f.advancePreparation(t)
		if state != termSucceeded {
			f.assertBlocked(t, state)
		}
	}
	c := f.coordinator
	progress, err := c.AdvanceSelected(t.Context(), c.options.Identity, c.slots[0].entry.PlanEntryID)
	if err != nil || progress.State != "ready" || len(slotAttempts(f.journal.records, c.id, c.slots[0].entry.PlanEntryID)) != 2 {
		t.Fatalf("verified preparation did not release retry: %+v %v", progress, err)
	}
}
