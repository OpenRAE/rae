package experiment

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

type assignmentReadFault struct {
	AtomicJournal

	failed atomic.Bool
}

func (j *assignmentReadFault) Load(ctx context.Context) ([]Decision, error) {
	if j.failed.Load() {
		return nil, errors.New("fixture journal unavailable")
	}
	return j.AtomicJournal.Load(ctx)
}

type assignedRecordFault struct {
	*testHost

	failed atomic.Bool
}

func (h *assignedRecordFault) Records(context.Context, Trial) (RecordSource, error) {
	if h.failed.Load() {
		return RecordSource{}, errors.New("fixture evidence owner unavailable")
	}
	return RecordSource{}, nil
}

func TestAssignedTrialBindingRefusesUntrustedCommitmentsWithoutEffects(t *testing.T) {
	c, host, _ := assignedCoordinator(t)
	assignment, err := c.Assign(t.Context(), c.options.Identity, c.slots[0].entry.PlanEntryID, "worker-a", 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"malformed", "budget", "target", "realization", "processor", "store-write", "store-read"} {
		t.Run(name, func(t *testing.T) { checkRefusedWorkerBinding(t, c, host, assignment, name) })
	}
}

func checkRefusedWorkerBinding(t *testing.T, c *coordinator, host *testHost, assignment binding.AssignedTrialV1, name string) {
	t.Helper()
	options := c.options
	options.Identity = Identity{ActorID: "worker-a", AuthorizationScope: []string{"run"}}
	journal := &testJournal{}
	options.Journal = atomicTestJournal{journal}
	view, err := transportView(assignment)
	if err != nil {
		t.Fatal(err)
	}
	switch name {
	case "malformed":
		assignment = binding.AssignedTrialV1{}
	case "budget":
		options.ExecutionBudget = 0
	case "target":
		options.TargetScope = "target:another"
	case "realization", "processor":
		checksum := "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		if name == "realization" {
			view["instantiated_sdl_digest"] = checksum
		} else {
			object(object(array(view["processor_plan_refs"])[0])["artifact_ref"])["ref_digest"] = checksum
		}
		if err = convert(view, &assignment); err != nil {
			t.Fatal(err)
		}
	case "store-write":
		options.Journal = unavailableAssignmentJournal{atomicTestJournal{journal}}
	case "store-read":
		failed := &assignmentReadFault{AtomicJournal: atomicTestJournal{journal}}
		failed.failed.Store(true)
		options.Journal = failed
	}
	if _, err = BindAssigned(t.Context(), assignment, options); err == nil {
		t.Fatal("untrusted or unavailable worker binding was admitted")
	}
	if len(journal.records) != 0 {
		t.Fatal("refused binding retained assignment authority")
	}
	checkAssignmentNoExecutionEffects(t, host.events)
}

func TestAssignedTrialWorkerOutagesRetainTheOriginalAuthority(t *testing.T) {
	c, base, _ := assignedCoordinator(t)
	assignment, err := c.Assign(t.Context(), c.options.Identity, c.slots[0].entry.PlanEntryID, "worker-a", 1)
	if err != nil {
		t.Fatal(err)
	}
	journal := &testJournal{}
	faults := &assignmentReadFault{AtomicJournal: atomicTestJournal{journal}}
	host := &assignedRecordFault{testHost: base}
	options := c.options
	options.Identity = Identity{ActorID: "worker-a", AuthorizationScope: []string{"run"}}
	options.Host, options.Journal = host, faults
	worker, err := BindAssigned(t.Context(), assignment, options)
	if err != nil {
		t.Fatal(err)
	}
	checkAssignedWorkerReadOutage(t, worker, options.Identity, faults)
	host.failed.Store(true)
	if _, err = worker.Outcome(t.Context(), options.Identity); err == nil {
		t.Fatal("missing original evidence owner produced an outcome")
	}
	host.failed.Store(false)
	if _, err = worker.Outcome(t.Context(), Identity{ActorID: "foreign"}); err == nil {
		t.Fatal("foreign actor read original worker evidence")
	}
	var control binding.AssignedTrialControlV1
	if err = convert(map[string]any{"assignment_digest": "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}, &control); err != nil {
		t.Fatal(err)
	}
	if _, err = worker.Advance(t.Context(), options.Identity, &control); err == nil {
		t.Fatal("foreign assignment control dispatched worker effects")
	}
	if len(journal.records) != 2 || !same(worker.Assignment(), assignment) {
		t.Fatal("failed read or foreign control changed original authority")
	}
	checkAssignmentNoExecutionEffects(t, base.events)
	checkAssignedPendingExecution(t, worker, options.Identity, base)
}

func checkAssignmentNoExecutionEffects(t *testing.T, events []string) {
	t.Helper()
	for _, event := range events {
		if event != "admit" {
			t.Fatalf("binding or refused control dispatched execution: %s", event)
		}
	}
}

func checkAssignedWorkerReadOutage(t *testing.T, worker AssignedTrial, identity Identity, faults *assignmentReadFault) {
	t.Helper()
	faults.failed.Store(true)
	if _, err := worker.Outcome(t.Context(), identity); err == nil {
		t.Fatal("journal outage produced an outcome")
	}
	if _, err := worker.Advance(t.Context(), identity, nil); err == nil {
		t.Fatal("journal outage advanced the worker")
	}
	if _, err := worker.ExecuteTrial(t.Context(), identity, worker.Request()); err == nil {
		t.Fatal("journal outage completed the original attempt")
	}
	faults.failed.Store(false)
}

func checkAssignedPendingExecution(t *testing.T, worker AssignedTrial, identity Identity, host *testHost) {
	t.Helper()
	if _, err := worker.ExecuteTrial(t.Context(), identity, worker.Request()); err == nil {
		t.Fatal("running execution invented a completed result")
	}
	host.fail = true
	if _, err := worker.Advance(t.Context(), identity, nil); err == nil {
		t.Fatal("native advance failure was hidden")
	}
}

func TestAssignedTrialCoordinatorRefusalsNeverPublishAuthority(t *testing.T) {
	c, _, journal := assignedCoordinator(t)
	entry := c.slots[0].entry.PlanEntryID
	for _, grant := range []int{0, c.schedule.AdmittedParallelismCeiling + 1} {
		if _, err := c.Assign(t.Context(), c.options.Identity, entry, "worker-a", grant); err == nil {
			t.Fatal("invalid parallelism grant was admitted")
		}
	}
	if _, err := c.Assign(t.Context(), c.options.Identity, "missing-entry", "worker-a", 1); err == nil {
		t.Fatal("foreign entry was assigned")
	}
	c.options.Journal = journal
	if _, err := c.Assign(t.Context(), c.options.Identity, entry, "worker-a", 1); err == nil {
		t.Fatal("non-atomic journal published assignment authority")
	}
	if len(journal.records) != 1 {
		t.Fatal("refused assignment changed the admitted experiment")
	}
	c.options.Journal = atomicTestJournal{journal}
	if _, err := c.Advance(t.Context(), c.options.Identity); err != nil {
		t.Fatal(err)
	}
	before := len(journal.records)
	if _, err := c.Assign(t.Context(), c.options.Identity, entry, "worker-a", 1); err == nil {
		t.Fatal("locally started entry was also assigned remotely")
	}
	if _, err := c.AdvanceSelected(t.Context(), c.options.Identity, entry); err == nil {
		t.Fatal("remote progress selected a local entry")
	}
	if len(journal.records) != before {
		t.Fatal("local/remote ownership refusal changed retained authority")
	}
}

func TestAssignedTrialCoordinatorReadOutageKeepsTheOriginalGrant(t *testing.T) {
	c, host, journal := assignedCoordinator(t)
	entry := c.slots[0].entry.PlanEntryID
	assignment, err := c.Assign(t.Context(), c.options.Identity, entry, "worker-a", 1)
	if err != nil {
		t.Fatal(err)
	}
	view, err := transportView(assignment)
	if err != nil {
		t.Fatal(err)
	}
	faults := &assignmentReadFault{AtomicJournal: atomicTestJournal{journal}}
	c.options.Journal = faults
	faults.failed.Store(true)
	before := len(journal.records)
	if _, err = c.Assign(t.Context(), c.options.Identity, entry, "worker-a", 1); err == nil {
		t.Fatal("journal outage returned new assignment authority")
	}
	if _, err = c.AssignmentControl(t.Context(), c.options.Identity, assignmentDigest(view)); err == nil {
		t.Fatal("journal outage invented a worker control")
	}
	if _, err = c.AdvanceSelected(t.Context(), c.options.Identity, entry); err == nil {
		t.Fatal("journal outage advanced assigned policy")
	}
	faults.failed.Store(false)
	if _, err = c.AssignmentControl(t.Context(), c.options.Identity, "foreign-assignment"); err == nil {
		t.Fatal("foreign assignment received controls")
	}
	if _, err = c.AdvanceSelected(t.Context(), c.options.Identity, "foreign-entry"); err == nil {
		t.Fatal("foreign entry received remote progress")
	}
	replay, err := c.Assign(t.Context(), c.options.Identity, entry, "worker-a", 1)
	if err != nil || !same(replay, assignment) || len(journal.records) != before {
		t.Fatal("recovery changed the original grant", err)
	}
	checkAssignmentNoExecutionEffects(t, host.events)
}
