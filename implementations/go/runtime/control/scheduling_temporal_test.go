package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

// The Python reference records the rejected attempt with isoformat. The Go
// owner records the same instant in its reference timestamp form.
const (
	temporalPythonInstant = `"2026-01-02T03:04:05.123456+00:00"`
	temporalGoInstant     = `"2026-01-02T03:04:05.123456Z"`
)

// temporalOutcome is the pass result that Python recorded for one case.
type temporalOutcome struct {
	Success     bool     `json:"success"`
	Diagnostics []string `json:"diagnostics"`
	Changed     []string `json:"pass_changed_addresses"`
}

// temporalSources returns the authored scenario of each Python case.
func temporalSources() map[string]string {
	return map[string]string{
		"deadline-rejected":      "temporal-deadline-late.sdl.yaml",
		"deadline-indeterminate": "temporal-deadline.sdl.yaml",
		"deadline-met":           "temporal-deadline.sdl.yaml",
		"dwell-met":              "temporal-dwell.sdl.yaml",
		"dwell-gap":              "temporal-dwell.sdl.yaml",
		"activity-rejected":      "temporal-activity.sdl.yaml",
		"activity-no-retry":      "temporal-activity-late.sdl.yaml",
		"budget-rejected":        "temporal-budget.sdl.yaml",
	}
}

// temporalReference assembles one Python case. The file keeps only the
// top-level snapshot members that a pass or a native call changed.
func temporalReference(t *testing.T, name string) (schedulingDueReference, temporalOutcome) {
	t.Helper()
	raw, err := os.ReadFile("testdata/temporal-due.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases map[string]json.RawMessage
	if err = json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	document, err := transportObject(json.RawMessage(bytes.ReplaceAll(cases[name], []byte(temporalPythonInstant), []byte(temporalGoInstant))))
	if err != nil {
		t.Fatal(err)
	}
	before, _ := document["before"].(map[string]any)
	for _, key := range []string{"after", "after_native"} {
		if changes, ok := document[key].(map[string]any); ok {
			merged := maps.Clone(before)
			maps.Copy(merged, changes)
			document[key] = merged
		}
	}
	var reference schedulingDueReference
	var outcome temporalOutcome
	if err = encodeTo(document, &reference); err != nil {
		t.Fatal(err)
	}
	if err = encodeTo(document, &outcome); err != nil {
		t.Fatal(err)
	}
	return reference, outcome
}

// temporalOwner installs the case scenario, its fixture, a fixed clock and
// the activity control and resource pools that the case needs.
func temporalOwner(t *testing.T, name string) (*runtimeOwner, *scheduledNativeFixture, temporalOutcome) {
	t.Helper()
	owner := schedulingOwnerForSource(t, temporalSources()[name])
	owner.clock = func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 123456000, time.UTC) }
	reference, outcome := temporalReference(t, name)
	fixture := schedulingFixtureFor(t, owner, reference)
	owner.target.components.Participant = fixture
	if policy := owner.scheduling.policies[0]; policy.Profile != autonomousV1 {
		owner.stochastic = map[string]admission.Fragment{policy.Stochastic: temporalActivityControl(t, owner)}
	}
	if name == "budget-rejected" {
		pools := readSchedulingResourceReference(t).Pools
		capabilities, _ := owner.target.manifest.Capabilities.Value()
		if err := setField(&capabilities.ParticipantRuntime, map[string]any{"resource_budgets": map[string]any{"configured_pools": pools}}); err != nil {
			t.Fatal(err)
		}
		if err := setField(&owner.target.manifest.Capabilities, capabilities); err != nil {
			t.Fatal(err)
		}
	}
	return owner, fixture, outcome
}

//nolint:ireturn // The admitted fragment type is sealed.
func temporalActivityControl(t *testing.T, owner *runtimeOwner) admission.Fragment {
	t.Helper()
	raw, err := os.ReadFile("testdata/activity-progress.json")
	if err != nil {
		t.Fatal(err)
	}
	var control struct {
		Control json.RawMessage `json:"control"`
	}
	if err = json.Unmarshal(raw, &control); err != nil {
		t.Fatal(err)
	}
	document, err := transportObject(control.Control)
	if err != nil {
		t.Fatal(err)
	}
	fragment, err := admission.AdmitFragment(owner.validator, admission.StochasticControl, document, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	return fragment
}

func TestSchedulingTemporalGuaranteesMatchPython(t *testing.T) {
	names := slices.Sorted(maps.Keys(temporalSources()))
	for _, name := range names {
		t.Run(name, func(t *testing.T) { checkSchedulingTemporalGuaranteesMatchPython(t, name) })
	}
}

func checkSchedulingTemporalGuaranteesMatchPython(t *testing.T, name string) {
	t.Helper()
	owner, fixture, outcome := temporalOwner(t, name)
	ledger := &memoryLedger{owner: owner}
	result, err := owner.runSchedulingDue(t.Context(), fixture.reference.Before, ledger)
	if err != nil || fixture.bindingMismatch {
		t.Fatalf("error=%v bindingMismatch=%v", err, fixture.bindingMismatch)
	}
	dispatched := len(fixture.reference.Outcome) > 0
	if want := map[bool]int{true: 1}[dispatched]; fixture.calls != want || ledger.claims != want {
		t.Fatalf("native calls=%d claims=%d, want %d", fixture.calls, ledger.claims, want)
	}
	if result.Success != outcome.Success {
		t.Fatalf("success=%v, Python=%v: %v", result.Success, outcome.Success, result.Diagnostics)
	}
	for _, code := range outcome.Diagnostics {
		if !hasDiagnostic(result.Diagnostics, code) {
			t.Fatalf("missing diagnostic %s in %v", code, result.Diagnostics)
		}
	}
	if !slices.Equal(result.ChangedAddresses, outcome.Changed) {
		t.Fatalf("changed=%v, Python=%v", result.ChangedAddresses, outcome.Changed)
	}
	if got, want := passDocument(t, result.Snapshot), passDocument(t, fixture.reference.After); !sameWire(got, want) {
		for key := range want {
			if !sameWire(got[key], want[key]) {
				t.Errorf("snapshot member %s differs from Python", key)
			}
		}
		t.FailNow()
	}
}

// nativeProofEdit changes each deadline proof that the native component
// reports, in its action result and in its terminal history event.
func nativeProofEdit(t *testing.T, owner *runtimeOwner, edit func(proof map[string]any)) func(*runtimecontract.ParticipantActionApplyResult) {
	t.Helper()
	return func(result *runtimecontract.ParticipantActionApplyResult) {
		outcome, err := transportObject(result.ActionResult.Document())
		if err != nil {
			t.Fatal(err)
		}
		for _, proof := range asList(outcome["temporal_evidence"]) {
			edit(asObject(proof))
		}
		if result.ActionResult, err = admission.AdmitFragment(owner.validator, admission.ParticipantActionResult, outcome, snapshotLimits()); err != nil {
			t.Fatal(err)
		}
		result.Snapshot = editSnapshot(t, result.Snapshot, func(document map[string]any) {
			for _, events := range asObject(document["participant_behavior_history"]) {
				history := asList(events)
				terminal := asObject(asObject(history[len(history)-1])["action_result"])
				for _, proof := range asList(terminal["temporal_evidence"]) {
					edit(asObject(proof))
				}
			}
		})
	}
}

func terminalEvent(t *testing.T, snapshot binding.RuntimeSnapshotV1) map[string]any {
	t.Helper()
	for _, events := range asObject(passDocument(t, snapshot)["participant_behavior_history"]) {
		history := asList(events)
		return asObject(history[len(history)-1])
	}
	t.Fatal("no participant behavior history")
	return nil
}

func TestSchedulingTemporalDeadlineEvidenceStaysInItsBoundContext(t *testing.T) {
	foreign := map[string]func(map[string]any){
		"boundary": func(proof map[string]any) {
			proof["observation_boundary_address"] = "participant.observation-boundary.other"
		},
		"episode_id":           func(proof map[string]any) { asObject(proof["context"])["episode_id"] = "another" },
		"action_instance_id":   func(proof map[string]any) { asObject(proof["context"])["action_instance_id"] = "another" },
		"execution_generation": func(proof map[string]any) { asObject(proof["context"])["execution_generation"] = json.Number("1") },
	}
	unproven := map[string]func(map[string]any){
		"future":  func(proof map[string]any) { asObject(proof["coordinate"])["tick"] = json.Number("10") },
		"event":   func(proof map[string]any) { proof["event_point"] = "start" },
		"segment": func(proof map[string]any) { asObject(proof["coordinate"])["segment"] = json.Number("1") },
	}
	run := func(t *testing.T, edit func(map[string]any)) (runtimecontract.ApplyResult, *scheduledNativeFixture) {
		t.Helper()
		owner, fixture, _ := temporalOwner(t, "deadline-met")
		fixture.mutate = nativeProofEdit(t, owner, edit)
		result, err := owner.runSchedulingDue(t.Context(), fixture.reference.Before, &memoryLedger{owner: owner})
		if err != nil || fixture.calls != 1 || result.Success {
			t.Fatalf("error=%v calls=%d success=%v", err, fixture.calls, result.Success)
		}
		return result, fixture
	}
	for name, edit := range foreign {
		t.Run(name, func(t *testing.T) {
			result, fixture := run(t, edit)
			before, _ := fixture.reference.Before.ParticipantBehaviorHistory.Value()
			after, _ := result.Snapshot.ParticipantBehaviorHistory.Value()
			if !hasDiagnostic(result.Diagnostics, "runtime.participant-autonomous-action-protocol-invalid") || !sameWire(before, after) {
				t.Fatalf("foreign proof was not refused: %v", result.Diagnostics)
			}
		})
	}
	for name, edit := range unproven {
		t.Run(name, func(t *testing.T) {
			result, _ := run(t, edit)
			terminal := terminalEvent(t, result.Snapshot)
			assessment := asObject(asList(terminal["temporal_assessments"])[0])
			if !hasDiagnostic(result.Diagnostics, temporalUnsatisfied) || asObject(terminal["action_result"])["status"] != "succeeded" || assessment["status"] != "indeterminate" || assessment["native_execution"] != "reported" {
				t.Fatalf("assessment=%v diagnostics=%v", assessment, result.Diagnostics)
			}
		})
	}
}

func TestSchedulingTemporalNativeActionCannotMoveTheSharedClock(t *testing.T) {
	owner, fixture, _ := temporalOwner(t, "deadline-met")
	fixture.mutate = func(result *runtimecontract.ParticipantActionApplyResult) {
		result.Snapshot = editSnapshot(t, result.Snapshot, func(document map[string]any) {
			for _, clock := range asObject(asObject(document["time_model_state"])["clocks"]) {
				asObject(asObject(clock)["coordinate"])["tick"] = json.Number("10")
			}
		})
	}
	result, err := owner.runSchedulingDue(t.Context(), fixture.reference.Before, &memoryLedger{owner: owner})
	if err != nil || result.Success || !hasDiagnostic(result.Diagnostics, "runtime.participant-autonomous-action-protocol-invalid") {
		t.Fatalf("error=%v success=%v diagnostics=%v", err, result.Success, result.Diagnostics)
	}
	if got, want := passDocument(t, result.Snapshot)["time_model_state"], passDocument(t, fixture.reference.Before)["time_model_state"]; !sameWire(got, want) {
		t.Fatalf("the native action moved the shared clock: %v", got)
	}
}

// recordedBinding refuses each binding after it records the bound identity.
type recordedBinding struct {
	*scheduledNativeFixture

	bound []backend.AutonomousActionBinding
}

//nolint:ireturn // The fake implements the backend binding interface.
func (r *recordedBinding) BindAutonomousAction(_ context.Context, bound backend.AutonomousActionBinding, _ binding.RuntimeSnapshotV1) (runtimecontract.ParticipantActionRequest, error) {
	r.bound = append(r.bound, bound)
	return nil, errors.New("recorded")
}

func TestSchedulingTemporalBindingIsFreshAfterResetAndReplay(t *testing.T) {
	owner, fixture, _ := temporalOwner(t, "deadline-met")
	recorder := &recordedBinding{scheduledNativeFixture: fixture}
	owner.target.components.Participant = recorder
	reset := editSnapshot(t, fixture.reference.Before, func(document map[string]any) {
		for _, clock := range asObject(asObject(document["time_model_state"])["clocks"]) {
			asObject(asObject(clock)["coordinate"])["segment"] = json.Number("1")
		}
		for _, service := range asObject(document["participant_execution_services"]) {
			asObject(service)["generation"], asObject(service)["observed_generation"] = json.Number("1"), json.Number("1")
		}
	})
	for _, snapshot := range []binding.RuntimeSnapshotV1{fixture.reference.Before, reset} {
		if _, err := owner.runSchedulingDue(t.Context(), snapshot, &memoryLedger{owner: owner}); err != nil {
			t.Fatal(err)
		}
	}
	if len(recorder.bound) != 2 || recorder.bound[0].ActionInstanceID != fixture.reference.Input.Instance || recorder.bound[1].ActionInstanceID == recorder.bound[0].ActionInstanceID {
		t.Fatalf("bound instances=%v", recorder.bound)
	}
	scope := asObject(asObject(recorder.bound[1].TemporalContexts[0].Document())["shared_time"])
	submitted, end := asObject(scope["submitted_at"]), asObject(scope["bound_end"])
	if submitted["segment"] != json.Number("1") || end["segment"] != json.Number("1") || scope["execution_generation"] != json.Number("1") || scope["action_instance_id"] != recorder.bound[1].ActionInstanceID {
		t.Fatalf("reset scope=%v", scope)
	}
}
