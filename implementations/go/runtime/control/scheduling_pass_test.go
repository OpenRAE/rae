package control

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

const (
	autonomousPolicy   = "participant.autonomous-execution.participant-behavior"
	autonomousStateKey = autonomousPolicy + ".state.participant.behavior.participant-agent"
	autonomousClock    = "time.clock.scenario-clock"
)

func schedulingPassOwner(t *testing.T) (*runtimeOwner, *scheduledNativeFixture) {
	t.Helper()
	owner, _ := emptyOwner(t)
	installed, err := NewSchedulingBinding(schedulingModel(t))
	if err != nil {
		t.Fatal(err)
	}
	owner.scheduling = requireType[*schedulingInstallation](t, installed)
	fixture := schedulingReferenceFixture(t, owner)
	owner.target.components.Participant = fixture
	return owner, fixture
}

func editSnapshot(t *testing.T, snapshot binding.RuntimeSnapshotV1, edit func(map[string]any)) binding.RuntimeSnapshotV1 {
	t.Helper()
	document, err := transportObject(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	edit(document)
	var edited binding.RuntimeSnapshotV1
	if err = encodeTo(document, &edited); err != nil {
		t.Fatal(err)
	}
	return edited
}

func passService(document map[string]any) map[string]any {
	return asObject(asObject(document["participant_execution_services"])[autonomousPolicy])
}

func passState(document map[string]any) map[string]any {
	return asObject(asObject(document["participant_autonomous_execution_states"])[autonomousStateKey])
}

func passDocument(t *testing.T, snapshot binding.RuntimeSnapshotV1) map[string]any {
	t.Helper()
	document, err := transportObject(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	return document
}

func hasDiagnostic(findings []diagnostic.Diagnostic, code string) bool {
	return slices.ContainsFunc(findings, func(item diagnostic.Diagnostic) bool { return item.Code == code })
}

func TestSchedulingProtocolInvalidResultFailsParticipantWithoutNativeState(t *testing.T) {
	owner, fixture := schedulingPassOwner(t)
	fixture.mutate = func(result *runtimecontract.ParticipantActionApplyResult) {
		result.Snapshot = editSnapshot(t, result.Snapshot, func(document map[string]any) {
			passService(document)["capacity"] = 9
		})
	}
	ledger := &memoryLedger{owner: owner}
	result, err := owner.runSchedulingDue(t.Context(), fixture.reference.Before, ledger)
	if err != nil || result.Success || fixture.calls != 1 {
		t.Fatalf("success=%v calls=%d error=%v", result.Success, fixture.calls, err)
	}
	if !hasDiagnostic(result.Diagnostics, "runtime.participant-autonomous-action-protocol-invalid") {
		t.Fatalf("diagnostics=%v", result.Diagnostics)
	}
	before, after := passDocument(t, fixture.reference.Before), passDocument(t, result.Snapshot)
	if !sameWire(before["participant_behavior_history"], after["participant_behavior_history"]) {
		t.Fatal("protocol-invalid native history was committed")
	}
	state, service := passState(after), passService(after)
	if state["lifecycle_state"] != stateFailed || !sameNumber(state["attempted_actions"], 1) || !sameNumber(state["failed_actions"], 1) || !sameNumber(state["in_flight"], 0) || !sameNumber(service["in_flight"], 0) || !sameNumber(service["capacity"], 1) {
		t.Fatalf("state=%v service=%v", state, service)
	}
	if len(ledger.settled) != 1 || ledger.settled[0] == nil || ledger.settled[0].Success {
		t.Fatal("the dispatched action was not settled as failed")
	}
}

func TestSchedulingStaleCompletionCommitsNoOutcome(t *testing.T) {
	owner, fixture := schedulingPassOwner(t)
	ledger := &memoryLedger{owner: owner, stale: func(current binding.RuntimeSnapshotV1) binding.RuntimeSnapshotV1 {
		return editSnapshot(t, current, func(document map[string]any) {
			passService(document)["generation"] = 1
			passService(document)["observed_generation"] = 1
		})
	}}
	result, err := owner.runSchedulingDue(t.Context(), fixture.reference.Before, ledger)
	if err != nil || result.Success || !hasDiagnostic(result.Diagnostics, "runtime.participant-execution-stale-completion") {
		t.Fatalf("success=%v diagnostics=%v error=%v", result.Success, result.Diagnostics, err)
	}
	before, after := passDocument(t, fixture.reference.Before), passDocument(t, result.Snapshot)
	if !sameWire(before["participant_behavior_history"], after["participant_behavior_history"]) || !sameNumber(passState(after)["attempted_actions"], 0) {
		t.Fatal("a stale completion changed the committed outcome")
	}
}

func TestSchedulingBindingRefusalIsClassifiedBeforeDispatch(t *testing.T) {
	cases := []struct {
		name  string
		cause error
		code  string
	}{
		{"contract", fault.New(fault.Conflict, "binding-conflict", nil), "runtime.participant-autonomous-binding-invalid"},
		{"input", fault.New(fault.InvalidInput, "binding-input", nil), "runtime.participant-autonomous-binding-invalid"},
		{"backend", errors.New("backend failed"), "runtime.participant-autonomous-binding-failed"},
		{"integrity", fault.New(fault.EvidenceIntegrity, "binding-integrity", nil), ""},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) { checkSchedulingBindingRefusalIsClassifiedBeforeDispatch(t, item) })
	}
}

func checkSchedulingBindingRefusalIsClassifiedBeforeDispatch(t *testing.T, item struct {
	name  string
	cause error
	code  string
}) {
	t.Helper()
	owner, fixture := schedulingPassOwner(t)
	fixture.bindErr = item.cause
	ledger := &memoryLedger{owner: owner}
	result, err := owner.runSchedulingDue(t.Context(), fixture.reference.Before, ledger)
	if fixture.calls != 0 || ledger.claims != 0 {
		t.Fatal("a refused binding reached native dispatch")
	}
	if item.code == "" {
		if err == nil {
			t.Fatal("an integrity fault became a diagnostic")
		}
		return
	}
	if err != nil || result.Success || !hasDiagnostic(result.Diagnostics, item.code) {
		t.Fatalf("success=%v diagnostics=%v error=%v", result.Success, result.Diagnostics, err)
	}
}

func TestSchedulingCapacityBlocksDueWorkAfterMissedCadence(t *testing.T) {
	for _, item := range []struct {
		name string
		next int
		code string
	}{{"due", 0, "runtime.participant-execution-capacity-blocked"}, {"missed", -1, "runtime.participant-autonomous-cadence-missed"}} {
		t.Run(item.name, func(t *testing.T) {
			owner, fixture := schedulingPassOwner(t)
			before := editSnapshot(t, fixture.reference.Before, func(document map[string]any) {
				passService(document)["reserved"] = 1
				clock := requireType[map[string]any](t, requireType[map[string]any](t, requireType[map[string]any](t, document["time_model_state"])["clocks"])[autonomousClock])
				requireType[map[string]any](t, clock["coordinate"])["tick"] = 0 - item.next
			})
			result, err := owner.runSchedulingDue(t.Context(), before, &memoryLedger{owner: owner})
			if err != nil || result.Success || fixture.calls != 0 || !hasDiagnostic(result.Diagnostics, item.code) {
				t.Fatalf("success=%v calls=%d diagnostics=%v error=%v", result.Success, fixture.calls, result.Diagnostics, err)
			}
		})
	}
}

func TestSchedulingReleaseStartsAtTheNextAuthoredCadence(t *testing.T) {
	owner, fixture := schedulingPassOwner(t)
	policy := owner.scheduling.policies[0]
	start, period, err := schedulingCadence(policy, owner.scheduling.model.View().TimeModel)
	if err != nil {
		t.Fatal(err)
	}
	before := editSnapshot(t, fixture.reference.Before, func(document map[string]any) {
		delete(requireType[map[string]any](t, document["participant_autonomous_execution_states"]), autonomousStateKey)
		clock := requireType[map[string]any](t, requireType[map[string]any](t, requireType[map[string]any](t, document["time_model_state"])["clocks"])[autonomousClock])
		requireType[map[string]any](t, clock["coordinate"])["tick"] = start + 1
	})
	released, err := owner.releaseSchedulingPolicy(t.Context(), policy, before)
	if err != nil || !released.Success {
		t.Fatalf("release success=%v error=%v", released.Success, err)
	}
	if next := passState(passDocument(t, released.Snapshot))["next_tick"]; !sameNumber(next, start+period) {
		t.Fatalf("delayed release next_tick=%v, want %d", next, start+period)
	}
	initialized, err := owner.initializeScheduling(t.Context(), before)
	if err != nil || !initialized.Success {
		t.Fatalf("initialize success=%v error=%v", initialized.Success, err)
	}
	if next := passState(passDocument(t, initialized.Snapshot))["next_tick"]; !sameNumber(next, start) {
		t.Fatalf("setup next_tick=%v, want the authored start %d", next, start)
	}
	drained := editSnapshot(t, before, func(document map[string]any) {
		passService(document)["accepting_new_work"] = false
	})
	held, err := owner.releaseSchedulingPolicy(t.Context(), policy, drained)
	if err != nil || !held.Success || schedulingReleased(held.Snapshot, policy, "participant.behavior.participant-agent") {
		t.Fatal("a service that refuses new work released a participant")
	}
}

func TestSchedulingInitializationRefusesAChangedServiceIdentity(t *testing.T) {
	for _, field := range []string{"policy_digest", "binding_digest", "time_declaration_digest"} {
		t.Run(field, func(t *testing.T) {
			owner, fixture := schedulingPassOwner(t)
			before := editSnapshot(t, fixture.reference.Before, func(document map[string]any) {
				passService(document)[field] = "sha256:" + "0000000000000000000000000000000000000000000000000000000000000000"
			})
			result, err := owner.initializeScheduling(t.Context(), before)
			if err != nil || result.Success || !hasDiagnostic(result.Diagnostics, "runtime.participant-execution-state-conflict") {
				t.Fatalf("success=%v diagnostics=%v error=%v", result.Success, result.Diagnostics, err)
			}
		})
	}
}

func sameNumber(value any, want int64) bool {
	return fmt.Sprint(value) == strconv.FormatInt(want, 10)
}

// A pass-local change, such as a rejected attempt, precedes a later claim in
// the same pass. The claim retains that change and does not fail closed.
func TestSchedulingDurablePassRetainsLocalChangesWithTheNextClaim(t *testing.T) {
	owner, fixture := schedulingPassOwner(t)
	store := requireType[*startupStore](t, owner.store)
	store.snapshot.Snapshot = fixture.reference.Before
	const marker = "evidence:" + autonomousPolicy + ":pass-local-change"
	identity := startupIdentity("operator")
	request := SchedulingRequest{Action: "run-due", IdempotencyKey: "pass-local"}
	intent, err := owner.requestCommitment(compositionPhaseKind, map[string]any{"action": request.Action}, nil)
	if err != nil {
		t.Fatal(err)
	}
	record, baseline, replay, err := owner.claimSchedulingPass(t.Context(), identity, request, store.snapshot, intent)
	if err != nil || replay {
		t.Fatalf("pass claim replay=%v error=%v", replay, err)
	}
	// The pass owner releases the in-flight effect when it finishes the pass.
	defer func() { owner.mutation.Lock(); owner.inFlight = false; owner.mutation.Unlock() }()
	local := editSnapshot(t, baseline.Snapshot, func(document map[string]any) {
		service := passService(document)
		service["evidence_refs"] = append(requireType[[]any](t, service["evidence_refs"]), marker)
	})
	ledger := newDurableSchedulingLedger(owner, identity, record, baseline)
	result, err := owner.runSchedulingDue(t.Context(), local, ledger)
	if err != nil || !result.Success || fixture.calls != 1 {
		t.Fatalf("success=%v calls=%d error=%v diagnostics=%v", result.Success, fixture.calls, err, result.Diagnostics)
	}
	refs := requireType[[]any](t, passService(passDocument(t, store.snapshot.Snapshot))["evidence_refs"])
	if !slices.Contains(refs, any(marker)) {
		t.Fatal("the claim dropped the pass-local change")
	}
}
