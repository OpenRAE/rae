package experiment

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor/trial"
)

type atomicTestJournal struct{ *testJournal }

func (j atomicTestJournal) ClaimBatch(_ context.Context, candidates []Decision, expected []string) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(expected) != len(j.records) {
		return fault.New(fault.Conflict, "fixture-stale-journal", nil)
	}
	for i, prior := range j.records {
		if prior.ID() != expected[i] {
			return fault.New(fault.Conflict, "fixture-stale-journal", nil)
		}
	}
	j.records = append(j.records, candidates...)
	return nil
}

func TestAssignedTrialWorkerRejectsAnotherOwnerBeforeEffects(t *testing.T) {
	c, _, _ := assignedCoordinator(t)
	a, err := c.Assign(t.Context(), c.options.Identity, c.slots[0].entry.PlanEntryID, "worker-a", 1)
	if err != nil {
		t.Fatal(err)
	}
	opts := c.options
	opts.Identity = Identity{ActorID: "worker-b", AuthorizationScope: []string{"run"}}
	opts.Journal = atomicTestJournal{&testJournal{}}
	if _, err = BindAssigned(t.Context(), a, opts); err == nil {
		t.Fatal("worker bound another actor's assignment")
	}
}

func TestAssignedTrialPartialOutcomeRequiresOriginalEvidence(t *testing.T) {
	c, _, journal := assignedCoordinator(t)
	a, err := c.Assign(t.Context(), c.options.Identity, c.slots[0].entry.PlanEntryID, "worker-a", 1)
	if err != nil {
		t.Fatal(err)
	}
	view, err := transportView(a)
	if err != nil {
		t.Fatal(err)
	}
	var outcome binding.TrialOutcomeV1
	if err = convert(map[string]any{"schema_version": "trial-outcome/v1", "assignment_digest": assignmentDigest(view), "progress": "pending", "facts": []any{}, "operations": []any{}, "configuration_state": "unobserved", "capture_state": "unobserved", "retry_state": "unobserved"}, &outcome); err != nil {
		t.Fatal(err)
	}
	before := len(journal.records)
	if _, err = c.Ingest(t.Context(), c.options.Identity, outcome); err == nil {
		t.Fatal("remote self-assertion accepted without an evidence owner")
	}
	if len(journal.records) != before {
		t.Fatal("unverified remote facts were retained")
	}
	verifier := &assignmentVerifier{}
	c.options.OutcomeVerifier = verifier
	if _, err = c.Ingest(t.Context(), c.options.Identity, outcome); err != nil {
		t.Fatal(err)
	}
	if verifier.calls != 1 {
		t.Fatal("original evidence owner was not called")
	}
	if _, err = c.Ingest(t.Context(), c.options.Identity, outcome); err != nil || verifier.calls != 1 {
		t.Fatal("identical readback did not reconcile the retained cut", err)
	}
}

type assignmentVerifier struct {
	calls int
	err   error
}

func (v *assignmentVerifier) VerifyOutcome(context.Context, Trial, binding.TrialOutcomeV1) error {
	v.calls++
	return v.err
}

func assignedCoordinator(t *testing.T) (*coordinator, *testHost, *testJournal) {
	t.Helper()
	h, j := &testHost{}, &testJournal{}
	c := runtimeCoordinator(t, newRuntime(t, h, j))
	c.options.Journal = atomicTestJournal{j}
	c.options.TargetScope = "target:stub"
	return c, h, j
}

func TestAssignedTrialRetainsOriginalAttemptWithoutLocalExecution(t *testing.T) {
	c, host, journal := assignedCoordinator(t)
	entry := c.slots[0].entry.PlanEntryID
	assignment, err := c.Assign(t.Context(), c.options.Identity, entry, "worker-a", 1)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := c.Assign(t.Context(), c.options.Identity, entry, "worker-a", 1)
	if err != nil || !same(assignment, replay) {
		t.Fatalf("assignment retry changed its original authorization: %v", err)
	}
	if len(journal.records) != 3 {
		t.Fatalf("assignment did not atomically retain one attempt and one assignment: %d", len(journal.records))
	}
	before := len(host.events)
	progress, err := c.Advance(t.Context(), c.options.Identity)
	if err != nil || progress.State != termPending || len(host.events) != before {
		t.Fatalf("coordinator executed remote work: %+v, %v, %v", progress, err, host.events)
	}
	if _, err = c.Assign(t.Context(), c.options.Identity, entry, "worker-b", 1); err == nil {
		t.Fatal("existing assignment changed owner")
	}
}

func TestAssignedTrialRefusesForeignActorOrderAndCancellation(t *testing.T) {
	c, _, journal := assignedCoordinator(t)
	entry := c.slots[0].entry.PlanEntryID
	if _, err := c.Assign(t.Context(), Identity{ActorID: "other"}, entry, "worker-a", 1); err == nil {
		t.Fatal("foreign actor assigned work")
	}
	if len(c.slots) > 1 {
		if _, err := c.Assign(t.Context(), c.options.Identity, c.slots[1].entry.PlanEntryID, "worker-a", 1); err == nil {
			t.Fatal("assignment skipped canonical dispatch order")
		}
	}
	if len(journal.records) != 1 {
		t.Fatal("refused assignment retained an attempt")
	}
	if err := c.Cancel(t.Context(), c.options.Identity); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Assign(t.Context(), c.options.Identity, entry, "worker-a", 1); err == nil {
		t.Fatal("cancellation admitted a new assignment")
	}
}

func TestAssignedTrialRecoveryKeepsDeadlineAndCancellationCarrier(t *testing.T) {
	c, host, journal := assignedCoordinator(t)
	entry := c.slots[0].entry.PlanEntryID
	assigned, err := c.Assign(t.Context(), c.options.Identity, entry, "worker-a", 1)
	if err != nil {
		t.Fatal(err)
	}
	options := c.options
	options.Clock = func() time.Time { return c.now().Add(time.Hour) }
	recovered, err := New(t.Context(), options)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := recovered.Assign(t.Context(), options.Identity, entry, "worker-a", 1)
	if err != nil || !same(assigned, replayed) {
		t.Fatalf("recovery renewed assignment: %v", err)
	}
	view, err := transportView(assigned)
	if err != nil {
		t.Fatal(err)
	}
	before := len(host.events)
	if err = recovered.Cancel(t.Context(), options.Identity); err != nil {
		t.Fatal(err)
	}
	if len(host.events) != before {
		t.Fatal("coordinator dispatched cancellation effects for remote work")
	}
	control, err := recovered.AssignmentControl(t.Context(), options.Identity, assignmentDigest(view))
	if err != nil {
		t.Fatal(err)
	}
	carrier, err := transportView(control)
	if err != nil || !truth(carrier["cancelled"]) || truth(carrier["prepare_retry"]) {
		t.Fatalf("lost cancellation: %v %v", carrier, err)
	}
	if len(slotAttempts(journal.records, c.id, entry)) != 1 {
		t.Fatal("replay allocated a second attempt")
	}
}

func TestAssignedTrialWorkerRechecksInputsAndExportsProgress(t *testing.T) {
	c, _, _ := assignedCoordinator(t)
	assigned, err := c.Assign(t.Context(), c.options.Identity, c.slots[0].entry.PlanEntryID, "worker-a", 1)
	if err != nil {
		t.Fatal(err)
	}
	options := c.options
	options.Identity = Identity{ActorID: "worker-a", AuthorizationScope: []string{"run"}}
	options.Journal = atomicTestJournal{&testJournal{}}
	bound, err := BindAssigned(t.Context(), assigned, options)
	if err != nil {
		t.Fatal(err)
	}
	outcome, err := bound.Outcome(t.Context(), options.Identity)
	if err != nil {
		t.Fatal(err)
	}
	view, err := transportView(outcome)
	if err != nil || text(view, "progress") != termProgress {
		t.Fatalf("initial lifecycle cut: %v %v", view, err)
	}
	if _, err = bound.Advance(t.Context(), Identity{ActorID: "foreign"}, nil); err == nil {
		t.Fatal("foreign worker advanced")
	}
	for _, field := range []string{"run", "attempt", "deadline"} {
		request := bound.Request()
		switch field {
		case "run":
			request.RunID = "foreign"
		case "attempt":
			request.Attempt++
		case "deadline":
			request.Deadline = "2030-01-01T00:00:00Z"
		}
		if _, err = bound.ExecuteTrial(t.Context(), options.Identity, request); err == nil {
			t.Fatal("changed original attempt request accepted")
		}
	}
	options.Inputs.Plan = binding.AdmittedTrialPlanV1{}
	if _, err = BindAssigned(t.Context(), assigned, options); err == nil {
		t.Fatal("changed original plan was accepted")
	}
}

func TestAssignedTrialOutcomeCannotEraseRetainedFactsOrSettledStates(t *testing.T) {
	previous := map[string]any{"progress": termCompleted, "capture_state": termSucceeded, "facts": []any{map[string]any{"observation": map[string]any{"kind": termCapture}}}, "operations": []any{map[string]any{"receipt": map[string]any{"operation_id": "operation:one"}, "status": map[string]any{"state": termSucceeded}}}}
	for _, field := range []string{"facts", "operations", "capture_state", "progress"} {
		t.Run(field, func(t *testing.T) {
			candidate, err := transportView(previous)
			if err != nil {
				t.Fatal(err)
			}
			if field == "facts" || field == "operations" {
				candidate[field] = []any{}
			} else {
				candidate[field] = termPending
			}
			if outcomeExtends(previous, candidate) == nil {
				t.Fatal("retained outcome regressed")
			}
		})
	}
}

type unavailableAssignmentJournal struct{ atomicTestJournal }

func (unavailableAssignmentJournal) ClaimBatch(context.Context, []Decision, []string) error {
	return errors.New("fixture store unavailable")
}

func TestAssignedTrialAtomicFailurePublishesNoAttempt(t *testing.T) {
	c, _, journal := assignedCoordinator(t)
	c.options.Journal = unavailableAssignmentJournal{atomicTestJournal{journal}}
	if _, err := c.Assign(t.Context(), c.options.Identity, c.slots[0].entry.PlanEntryID, "worker-a", 1); err == nil {
		t.Fatal("assignment write failure was accepted")
	}
	if len(journal.records) != 1 {
		t.Fatal("failed assignment retained a partial attempt")
	}
}

func TestAssignedTrialCapacitySurvivesRecovery(t *testing.T) {
	c, _, _ := assignedCoordinator(t)
	if len(c.slots) < 2 {
		t.Fatal("fixture needs sibling entries")
	}
	if _, err := c.Assign(t.Context(), c.options.Identity, c.slots[0].entry.PlanEntryID, "worker-a", 1); err != nil {
		t.Fatal(err)
	}
	recovered, err := New(t.Context(), c.options)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = recovered.Assign(t.Context(), c.options.Identity, c.slots[1].entry.PlanEntryID, "worker-b", 1); err == nil {
		t.Fatal("recovery released unknown remote work's capacity")
	}
}

func TestAssignedTrialWorkerCancellationCannotBeCleared(t *testing.T) {
	c, _, _ := assignedCoordinator(t)
	assignment, err := c.Assign(t.Context(), c.options.Identity, c.slots[0].entry.PlanEntryID, "worker-a", 1)
	if err != nil {
		t.Fatal(err)
	}
	options := c.options
	options.Identity = Identity{ActorID: "worker-a", AuthorizationScope: []string{"run"}}
	journal := &testJournal{}
	options.Journal = atomicTestJournal{journal}
	bound, err := BindAssigned(t.Context(), assignment, options)
	if err != nil {
		t.Fatal(err)
	}
	view, err := transportView(assignment)
	if err != nil {
		t.Fatal(err)
	}
	var control binding.AssignedTrialControlV1
	for _, cancelled := range []bool{true, false} {
		if err = convert(map[string]any{"schema_version": "assigned-trial-control/v1", "assignment_digest": assignmentDigest(view), "cancelled": cancelled, "prepare_retry": false}, &control); err != nil {
			t.Fatal(err)
		}
		if _, err = bound.Advance(t.Context(), options.Identity, &control); err != nil {
			t.Fatal(err)
		}
	}
	if !experimentCancelled(journal.records, c.id) {
		t.Fatal("stale control cleared cancellation")
	}
}

func TestAssignedTrialReplacementAllocatesWithoutLocalWorkerEffects(t *testing.T) {
	fixture := prepareReplacementRuntime(t, false)
	c, journal := fixture.c, fixture.journal
	observed := append([]Decision(nil), journal.records...)
	journal.records = journal.records[:1]
	c.options.Journal = atomicTestJournal{journal}
	c.options.TargetScope = "target:stub"
	c.options.Clock = func() time.Time { return time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC) }
	if _, err := c.Assign(t.Context(), c.options.Identity, fixture.ref.EntryID, "worker-a", 1); err != nil {
		t.Fatal(err)
	}
	// The native phase fixtures supply already-checked original worker observations.
	// Public ingestion and its evidence reader are exercised by the control-plane round trip.
	for _, record := range observed {
		if record.SchemaVersion() != observationSchema {
			continue
		}
		if _, err := journal.Claim(t.Context(), record); err != nil {
			t.Fatal(err)
		}
	}
	slot, found := c.assignmentSlot(fixture.ref.EntryID)
	if !found {
		t.Fatal("original entry missing")
	}
	records, err := c.load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	attempts := slotAttempts(records, c.id, slot.entry.PlanEntryID)
	request := slot.request(attempts[0])
	if err = c.recordTerminal(t.Context(), slot, request, attemptObservations(records, request.ExecutionAttemptID), termSucceeded); err != nil {
		t.Fatal(err)
	}
	progress, err := c.AdvanceSelected(t.Context(), c.options.Identity, slot.entry.PlanEntryID)
	if err != nil || progress.State != "ready" || progress.PlanEntryID == nil || *progress.PlanEntryID == slot.entry.PlanEntryID {
		t.Fatalf("replacement allocation: %+v %v", progress, err)
	}
	checkAssignedChildWaits(t, c, fixture.host, *progress.PlanEntryID)
	if fixture.host.retireCalls != 0 {
		t.Fatal("coordinator retired a remote worker's run")
	}
	if len(c.slotSnapshot()) != 3 {
		t.Fatal("replacement child was not retained")
	}
}

type assignedRetryFixture struct {
	coordinator            *coordinator
	worker                 AssignedTrial
	host                   *retryHost
	journal, workerJournal *testJournal
}

func assignedRetry(t *testing.T, effectsAbsent bool) assignedRetryFixture {
	t.Helper()
	var input trial.RealizationInputs
	for _, reference := range retryReferences(t) {
		if reference.Name == "reset" {
			input = runtimeInputFixture(t, reference)
			break
		}
	}
	host := &retryHost{testHost: &testHost{}, evidence: fixtureEvidence(t), pending: true, effectsAbsent: effectsAbsent}
	journal := &testJournal{}
	c := runtimeCoordinator(t, newRuntimeWithInputs(t, host, journal, input))
	c.options.Journal = atomicTestJournal{journal}
	c.options.TargetScope = "target:stub"
	assignment, err := c.Assign(t.Context(), c.options.Identity, c.slots[0].entry.PlanEntryID, "worker-a", 1)
	if err != nil {
		t.Fatal(err)
	}
	workerJournal := &testJournal{}
	options := c.options
	options.Identity = Identity{ActorID: "worker-a", AuthorizationScope: []string{"run"}}
	options.Journal = atomicTestJournal{workerJournal}
	worker, err := BindAssigned(t.Context(), assignment, options)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = worker.ExecuteTrial(t.Context(), options.Identity, worker.Request()); err != nil {
		t.Fatal(err)
	}
	fixture := assignedRetryFixture{c, worker, host, journal, workerJournal}
	fixture.retainNativePhases(t)
	return fixture
}

func (f assignedRetryFixture) retainNativePhases(t *testing.T) {
	t.Helper()
	// These are the existing engine's verified phase decisions. Transport admission
	// and the mandatory original-evidence callback have separate public API coverage.
	for _, record := range f.workerJournal.records {
		if record.SchemaVersion() != observationSchema && record.SchemaVersion() != terminalSchema {
			continue
		}
		if _, err := f.journal.Claim(t.Context(), record); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAssignedTrialRetryNeedsSettledWorkerPreparation(t *testing.T) {
	fixture := assignedRetry(t, false)
	c := fixture.coordinator
	view, err := transportView(fixture.worker.Assignment())
	if err != nil {
		t.Fatal(err)
	}
	control, err := c.AssignmentControl(t.Context(), c.options.Identity, assignmentDigest(view))
	if err != nil {
		t.Fatal(err)
	}
	prepare, _ := control.PrepareRetry.Value()
	if !prepare {
		t.Fatal("coordinator lost required retry preparation")
	}
	if _, err = fixture.worker.Advance(t.Context(), fixture.worker.Request().Identity, &control); err != nil {
		t.Fatal(err)
	}
	fixture.retainNativePhases(t)
	progress, err := c.AdvanceSelected(t.Context(), c.options.Identity, c.slots[0].entry.PlanEntryID)
	if err != nil || progress.State != termPending {
		t.Fatalf("pending preparation released capacity: %+v %v", progress, err)
	}
	if fixture.host.preparations != 1 || len(slotAttempts(fixture.journal.records, c.id, c.slots[0].entry.PlanEntryID)) != 1 {
		t.Fatal("coordinator prepared effects locally or allocated another attempt")
	}
}

func TestAssignedTrialRetryAllocatesOnlyOnCoordinator(t *testing.T) {
	fixture := assignedRetry(t, true)
	c := fixture.coordinator
	entry := c.slots[0].entry.PlanEntryID
	events := len(fixture.host.events)
	progress, err := c.Advance(t.Context(), c.options.Identity)
	if err != nil || progress.State != "ready" {
		t.Fatalf("retry allocation: %+v %v", progress, err)
	}
	next, err := c.Assign(t.Context(), c.options.Identity, entry, "worker-a", 1)
	if err != nil {
		t.Fatal(err)
	}
	attempt, _ := next.Attempt.Value()
	if attempt.String() != "2" || len(fixture.host.events) != events {
		t.Fatal("retry changed attempt allowance or dispatched worker effects")
	}
	workerAttempts := slotAttempts(fixture.workerJournal.records, c.id, entry)
	if len(workerAttempts) != 1 {
		t.Fatal("worker allocated its own next attempt")
	}
}

func TestAssignedTrialChecksActorAndScopeOnEveryCoordinatorCall(t *testing.T) {
	c, _, _ := assignedCoordinator(t)
	operations := map[string]func(Identity) error{
		"assign": func(id Identity) error {
			_, err := c.Assign(t.Context(), id, c.slots[0].entry.PlanEntryID, "worker-a", 1)
			return err
		},
		"ingest":  func(id Identity) error { _, err := c.Ingest(t.Context(), id, binding.TrialOutcomeV1{}); return err },
		"control": func(id Identity) error { _, err := c.AssignmentControl(t.Context(), id, "foreign"); return err },
		"advance-selected": func(id Identity) error {
			_, err := c.AdvanceSelected(t.Context(), id, c.slots[0].entry.PlanEntryID)
			return err
		},
	}
	for _, id := range []Identity{{ActorID: "foreign", AuthorizationScope: c.options.Identity.AuthorizationScope}, {ActorID: c.options.Identity.ActorID, AuthorizationScope: []string{"foreign"}}} {
		for name, operation := range operations {
			t.Run(id.ActorID+"/"+id.AuthorizationScope[0]+"/"+name, func(t *testing.T) {
				err := operation(id)
				category, known := fault.CategoryOf(err)
				if !known || category != fault.Authorization {
					t.Fatalf("foreign identity crossed the coordinator boundary: %v", err)
				}
			})
		}
	}
}

func checkAssignedChildWaits(t *testing.T, c *coordinator, host *retirementHost, childID string) {
	t.Helper()
	selected, err := c.AdvanceSelected(t.Context(), c.options.Identity, childID)
	if err != nil || selected.State != "ready" || selected.ExecutionAttemptID != nil {
		t.Fatalf("replacement started before assignment: %+v %v", selected, err)
	}
	events := len(host.events)
	general, err := c.Advance(t.Context(), c.options.Identity)
	if err != nil || general.State != "ready" || general.PlanEntryID == nil || *general.PlanEntryID != childID || len(host.events) != events {
		t.Fatalf("general progress executed remote lineage: %+v %v", general, err)
	}
}

func TestAssignedTrialRedeliveryAppliesPublishedDefaults(t *testing.T) {
	c, _, journal := assignedCoordinator(t)
	assignment, err := c.Assign(t.Context(), c.options.Identity, c.slots[0].entry.PlanEntryID, "worker-a", 1)
	if err != nil {
		t.Fatal(err)
	}
	original, err := transportView(assignment)
	if err != nil {
		t.Fatal(err)
	}
	omitted, err := transportView(assignment)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"schema_version", "owner_generation", "effective_parallelism"} {
		delete(omitted, field)
	}
	assignment = binding.AssignedTrialV1{}
	if err = convert(omitted, &assignment); err != nil {
		t.Fatal(err)
	}
	options := c.options
	options.Identity = Identity{ActorID: "worker-a", AuthorizationScope: []string{"run"}}
	options.Journal = atomicTestJournal{&testJournal{}}
	bound, err := BindAssigned(t.Context(), assignment, options)
	if err != nil {
		t.Fatal(err)
	}
	if !same(bound.Assignment(), original) {
		t.Fatal("omitted defaults changed the original worker authorization")
	}
	verifier := &assignmentVerifier{}
	c.options.OutcomeVerifier = verifier
	var minimal binding.TrialOutcomeV1
	if err = convert(map[string]any{"assignment_digest": assignmentDigest(original), "progress": termPending}, &minimal); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Ingest(t.Context(), c.options.Identity, minimal); err != nil {
		t.Fatal(err)
	}
	count := len(journal.records)
	var expanded binding.TrialOutcomeV1
	if err = convert(map[string]any{"schema_version": "trial-outcome/v1", "assignment_digest": assignmentDigest(original), "progress": termPending, "configuration_state": termUnobserved, "capture_state": termUnobserved, "retry_state": termUnobserved, "facts": []any{}, "operations": []any{}}, &expanded); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Ingest(t.Context(), c.options.Identity, expanded); err != nil {
		t.Fatal(err)
	}
	if len(journal.records) != count || verifier.calls != 1 {
		t.Fatal("equivalent defaulted outcome created a second accepted cut")
	}
}

func TestAssignedTrialRequiresAllocatorForAdmittedParallelFloor(t *testing.T) {
	c, host, journal := parallelAssignmentCoordinator(t)
	before := len(host.events)
	if _, err := c.Advance(t.Context(), c.options.Identity); err == nil {
		t.Fatal("parallel floor ran without an allocator assignment")
	}
	if len(host.events) != before || len(journal.records) != 1 {
		t.Fatal("unassigned parallel work reached native execution")
	}
	for i, slot := range c.slots {
		if _, err := c.Assign(t.Context(), c.options.Identity, slot.entry.PlanEntryID, "worker-a", 2); err != nil {
			t.Fatalf("explicit allocator assignment %d: %v", i, err)
		}
	}
}

func parallelAssignmentCoordinator(t *testing.T) (*coordinator, *testHost, *testJournal) {
	t.Helper()
	input := runtimeInputs(t)
	view, err := transportView(input.Plan)
	if err != nil {
		t.Fatal(err)
	}
	view["trial_parallelism"] = map[string]any{"posture": "exact", "count": 2}
	raw, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := experimentOwner()
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := admission.SealTrialPlan(owner, raw, runtimeIngress())
	if err != nil {
		t.Fatal(err)
	}
	if err = convert(json.RawMessage(sealed.JSON()), &input.Plan); err != nil {
		t.Fatal(err)
	}
	host, journal := &testHost{}, &testJournal{}
	c := runtimeCoordinator(t, newRuntimeWithInputs(t, host, journal, input))
	c.options.Journal = atomicTestJournal{journal}
	c.options.TargetScope = "target:stub"
	return c, host, journal
}

func TestAssignedTrialCancellationReconcilesDifferentWorkersOnOneHost(t *testing.T) {
	c, _, _ := parallelAssignmentCoordinator(t)
	journal := &testJournal{}
	for i, slot := range c.slots {
		owner := []string{"worker-a", "worker-b"}[i]
		assignment, err := c.Assign(t.Context(), c.options.Identity, slot.entry.PlanEntryID, owner, 2)
		if err != nil {
			t.Fatal(err)
		}
		options := c.options
		options.Identity = Identity{ActorID: owner, AuthorizationScope: []string{"run"}}
		options.Journal = atomicTestJournal{journal}
		bound, err := BindAssigned(t.Context(), assignment, options)
		if err != nil {
			t.Fatal(err)
		}
		original, err := transportView(assignment)
		if err != nil {
			t.Fatal(err)
		}
		var control binding.AssignedTrialControlV1
		if err = convert(map[string]any{"assignment_digest": assignmentDigest(original), "cancelled": true}, &control); err != nil {
			t.Fatal(err)
		}
		if _, err = bound.Advance(t.Context(), options.Identity, &control); err != nil {
			t.Fatalf("worker %d could not reconcile original cancellation: %v", i, err)
		}
	}
	if !experimentCancelled(journal.records, c.id) {
		t.Fatal("shared host lost cancellation")
	}
}
