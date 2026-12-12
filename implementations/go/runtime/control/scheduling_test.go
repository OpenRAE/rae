package control

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"os"
	"strconv"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/sdl"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestSchedulingCoordinateRefusesMissingClock(t *testing.T) {
	for _, raw := range []string{`{}`, `{"time_model_state":{"clocks":{}}}`} {
		var snapshot binding.RuntimeSnapshotV1
		if err := json.Unmarshal([]byte(raw), &snapshot); err != nil {
			t.Fatal(err)
		}
		if _, _, err := schedulingCoordinate(snapshot, "time.clock.shared"); err == nil {
			t.Fatal("missing clock granted a scheduling coordinate")
		}
	}
	var snapshot binding.RuntimeSnapshotV1
	if err := json.Unmarshal([]byte(`{"time_model_state":{"clocks":{"time.clock.shared":{"coordinate":{"segment":2,"tick":7,"microstep":0}}}}}`), &snapshot); err != nil {
		t.Fatal(err)
	}
	segment, tick, err := schedulingCoordinate(snapshot, "time.clock.shared")
	if err != nil || segment != 2 || tick != 7 {
		t.Fatalf("coordinate = %d, %d, %v", segment, tick, err)
	}
}

func TestSchedulingBindingRejectsUnissuedModel(t *testing.T) {
	if _, err := NewSchedulingBinding(nil); err == nil {
		t.Fatal("nil model accepted")
	}
}

func TestSchedulingCadenceRequiresOneExactClockConstraint(t *testing.T) {
	period := json.Number("4")
	start := json.Number("2")
	policy := scheduledPolicy{Clock: "time.clock.shared", Constraints: []string{"time.constraint.cadence"}}
	model := processor.CompiledTimeModel{Constraints: []processor.TemporalConstraint{{Address: "time.constraint.cadence", ClockAddress: policy.Clock, Kind: "cadence", StartTick: &start, CadenceTicks: &period}}}
	tick, step, err := schedulingCadence(policy, model)
	if err != nil || tick != 2 || step != 4 {
		t.Fatalf("cadence=%d,%d,%v", tick, step, err)
	}
	model.Constraints = append(model.Constraints, model.Constraints[0])
	if _, _, err = schedulingCadence(policy, model); err == nil {
		t.Fatal("ambiguous cadence accepted")
	}
}

func TestSchedulingNextCadenceRejectsOverflow(t *testing.T) {
	next, err := nextSchedulingCadence(2, 4, 7)
	if err != nil || next != 10 {
		t.Fatalf("next=%d,%v", next, err)
	}
	if _, err = nextSchedulingCadence(2, 4, math.MaxInt64); err == nil {
		t.Fatal("cadence overflow accepted")
	}
}

//nolint:ireturn // The compiled runtime model type is sealed.
func schedulingModel(t *testing.T) processor.RuntimeModel {
	t.Helper()
	raw, err := os.ReadFile("testdata/scheduling-reference.sdl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	scenario, err := sdl.Parse(raw, sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := processor.Compile(scenario, nil)
	if err != nil {
		t.Fatal(err)
	}
	return compiled.Model()
}

func TestSchedulingBindingRetainsCompiledPolicies(t *testing.T) {
	binding, err := NewSchedulingBinding(schedulingModel(t))
	if err != nil {
		t.Fatal(err)
	}
	installed := requireType[*schedulingInstallation](t, binding)
	if len(installed.policies) != 1 || installed.policies[0].Attempts != "2" {
		t.Fatal("lost compiled scheduling bounds")
	}
}

func TestSchedulingServiceRequiresAnInstalledOwner(t *testing.T) {
	owner, _ := emptyOwner(t)
	if _, err := SchedulingServiceFor(owner); err == nil {
		t.Fatal("uninstalled scheduler exposed")
	}
}

func TestSchedulingInitializationMatchesReferenceState(t *testing.T) {
	owner, _ := emptyOwner(t)
	installed, err := NewSchedulingBinding(schedulingModel(t))
	if err != nil {
		t.Fatal(err)
	}
	owner.scheduling = requireType[*schedulingInstallation](t, installed)
	component, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	owner.target.components.Participant = component
	raw, err := os.ReadFile("testdata/scheduling-initialization.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference struct {
		Before binding.RuntimeSnapshotV1 `json:"before"`
		After  binding.RuntimeSnapshotV1 `json:"after"`
	}
	if err = json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	result, err := owner.initializeScheduling(t.Context(), reference.Before)
	if err != nil || !result.Success {
		t.Fatalf("initialize=%v,%v", result.Diagnostics, err)
	}
	if !sameWire(result.Snapshot.ParticipantExecutionServices, reference.After.ParticipantExecutionServices) {
		t.Fatal("execution-service state differs from Python")
	}
	states, _ := result.Snapshot.ParticipantAutonomousExecutionStates.Value()
	expected, _ := reference.After.ParticipantAutonomousExecutionStates.Value()
	if len(states) != len(expected) {
		t.Fatal("lost scheduler states")
	}
	for key, state := range states {
		prior := expected[key]
		digest, _ := state.PolicyDigest.Value()
		want, _ := prior.PolicyDigest.Value()
		if digest != want {
			t.Fatalf("policy digest=%s, want %s", digest, want)
		}
	}
}

func TestSchedulingCompositionRejectsUnsupportedNativeRole(t *testing.T) {
	model := schedulingModel(t)
	binding, err := NewSchedulingBinding(model)
	if err != nil {
		t.Fatal(err)
	}
	component, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	target := &runtimeTarget{components: Components{Participant: component}}
	if _, err = admitSchedulingBinding(target, Options{Scheduling: binding}); err == nil {
		t.Fatal("manifest and native role mismatch accepted")
	}
}

func TestSchedulingActivityInitializationMatchesReference(t *testing.T) {
	owner, _ := emptyOwner(t)
	source, err := os.ReadFile("testdata/activity-reference.sdl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	scenario, err := sdl.Parse(source, sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := processor.Compile(scenario, nil)
	if err != nil {
		t.Fatal(err)
	}
	installed, err := NewSchedulingBinding(compiled.Model())
	if err != nil {
		t.Fatal(err)
	}
	owner.scheduling = requireType[*schedulingInstallation](t, installed)
	raw, err := os.ReadFile("testdata/activity-initialization.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference struct {
		Control map[string]any            `json:"control"`
		Before  binding.RuntimeSnapshotV1 `json:"before"`
		After   binding.RuntimeSnapshotV1 `json:"after"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err = decoder.Decode(&reference); err != nil {
		t.Fatal(err)
	}
	control, err := admission.AdmitFragment(owner.validator, admission.StochasticControl, reference.Control, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	owner.stochastic = map[string]admission.Fragment{"green-activity-policy": control}
	component, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	owner.target.components.Participant = component
	result, err := owner.initializeScheduling(t.Context(), reference.Before)
	if err != nil || !result.Success {
		t.Fatalf("activity initialization=%v,%v", result.Diagnostics, err)
	}
	if !sameWire(result.Snapshot.ParticipantAutonomousExecutionStates, reference.After.ParticipantAutonomousExecutionStates) {
		t.Fatal("activity state differs from Python")
	}
	if !sameWire(result.Snapshot.ParticipantExecutionServices, reference.After.ParticipantExecutionServices) {
		t.Fatal("activity service differs from Python")
	}
}

func TestSchedulingResetMatchesReferenceAndRetainsIndependentDrain(t *testing.T) {
	for _, draining := range []bool{false, true} {
		t.Run(strconv.FormatBool(draining), func(t *testing.T) { checkSchedulingReset(t, draining) })
	}
}

func checkSchedulingReset(t *testing.T, draining bool) {
	t.Helper()
	owner, _ := emptyOwner(t)
	installed, err := NewSchedulingBinding(schedulingModel(t))
	if err != nil {
		t.Fatal(err)
	}
	owner.scheduling = requireType[*schedulingInstallation](t, installed)
	component, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	owner.target.components.Participant = component
	raw, err := os.ReadFile("testdata/scheduling-reset.json")
	if err != nil {
		t.Fatal(err)
	}
	var ref struct {
		Before binding.RuntimeSnapshotV1 `json:"before"`
		After  binding.RuntimeSnapshotV1 `json:"after"`
		Clock  string                    `json:"clock"`
	}
	if err = json.Unmarshal(raw, &ref); err != nil {
		t.Fatal(err)
	}
	if draining {
		drainSchedulingServices(t, &ref.Before)
	}
	result, err := owner.resetSchedulingClock(t.Context(), ref.Before, ref.Clock, true)
	if err != nil || !result.Success {
		t.Fatalf("reset=%v,%v", result.Diagnostics, err)
	}
	if !sameWire(result.Snapshot.ParticipantAutonomousExecutionStates, ref.After.ParticipantAutonomousExecutionStates) {
		t.Fatal("reset state differs from Python")
	}
	if !draining && !sameWire(result.Snapshot.ParticipantExecutionServices, ref.After.ParticipantExecutionServices) {
		t.Fatal("reset service differs from Python")
	}
	checkResetServices(t, result.Snapshot, draining)
}

func drainSchedulingServices(t *testing.T, snapshot *binding.RuntimeSnapshotV1) {
	t.Helper()
	rows, _ := snapshot.ParticipantExecutionServices.Value()
	for key, service := range rows {
		if err := errors.Join(setField(&service.DesiredLifecycle, "draining"), setField(&service.ObservedLifecycle, "draining"),
			setField(&service.AcceptingNewWork, false), setField(&service.Draining, true)); err != nil {
			t.Fatal(err)
		}
		rows[key] = service
	}
	if err := setField(&snapshot.ParticipantExecutionServices, rows); err != nil {
		t.Fatal(err)
	}
}

func checkResetServices(t *testing.T, snapshot binding.RuntimeSnapshotV1, draining bool) {
	t.Helper()
	services, _ := snapshot.ParticipantExecutionServices.Value()
	for _, service := range services {
		if generation, _ := service.Generation.Value(); generation != "1" {
			t.Fatal("reset did not advance generation")
		}
		accepting, _ := service.AcceptingNewWork.Value()
		lifecycle, _ := service.ObservedLifecycle.Value()
		if draining && (accepting || lifecycle != "draining") {
			t.Fatal("clock reset reopened an independently drained service")
		}
	}
}
