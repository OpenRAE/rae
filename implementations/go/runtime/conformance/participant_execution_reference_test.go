package conformance

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
)

type executionControlReference struct {
	Request  binding.ParticipantExecutionControlV1 `json:"request"`
	Services map[string]any                        `json:"services"`
	Success  bool                                  `json:"success"`
	Changed  []string                              `json:"changed"`
}
type nativeActionReference struct {
	Result   json.RawMessage           `json:"action_result"`
	Snapshot binding.RuntimeSnapshotV1 `json:"snapshot"`
	Success  bool                      `json:"success"`
}
type executionReferenceRuntime struct {
	backend.ParticipantRuntime

	controls     []executionControlReference
	bindings     []json.RawMessage
	actions      []nativeActionReference
	controlIndex int
}

func (r *executionReferenceRuntime) ControlExecution(_ context.Context, request binding.ParticipantExecutionControlV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	if r.controlIndex >= len(r.controls) {
		return runtimecontract.ApplyResult{}, invalid()
	}
	row := r.controls[r.controlIndex]
	if !equalValue(document(request), document(row.Request)) {
		return runtimecontract.ApplyResult{}, invalid()
	}
	r.controlIndex++
	raw, err := json.Marshal(row.Services)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	err = snapshot.ParticipantExecutionServices.UnmarshalJSON(raw)
	return runtimecontract.ApplyResult{Success: row.Success, Snapshot: snapshot, ChangedAddresses: row.Changed}, err
}
func (*executionReferenceRuntime) ExecutionState(_ context.Context, scope string, snapshot binding.RuntimeSnapshotV1) (binding.ParticipantExecutionServiceStateV1, error) {
	var state binding.ParticipantExecutionServiceStateV1
	raw, err := json.Marshal(mapValue(mapValue(snapshotDocument(snapshot), "participant_execution_services"), scope))
	if err != nil {
		return state, err
	}
	return state, json.Unmarshal(raw, &state)
}

//nolint:ireturn // The backend protocol returns an owner-admitted action request.
func (r *executionReferenceRuntime) BindAutonomousAction(_ context.Context, bound backend.AutonomousActionBinding, _ binding.RuntimeSnapshotV1) (runtimecontract.ParticipantActionRequest, error) {
	for _, raw := range r.bindings {
		request, err := runtimecontract.UnmarshalParticipantAction(raw)
		if err != nil {
			return nil, err
		}
		input, err := runtimecontract.ParticipantActionInputFor(request)
		if err != nil {
			return nil, err
		}
		if input.ParticipantAddress == bound.ParticipantAddress {
			return request, nil
		}
	}
	return nil, invalid()
}
func (r *executionReferenceRuntime) AdmitAutonomousAction(_ context.Context, request runtimecontract.ParticipantActionRequest, _ binding.RuntimeSnapshotV1) (runtimecontract.ParticipantActionApplyResult, error) {
	input, err := runtimecontract.ParticipantActionInputFor(request)
	if err != nil {
		return runtimecontract.ParticipantActionApplyResult{}, err
	}
	for _, row := range r.actions {
		var resultDoc map[string]any
		if err = json.Unmarshal(row.Result, &resultDoc); err != nil {
			return runtimecontract.ParticipantActionApplyResult{}, err
		}
		if stringValue(resultDoc, "participant_address") != input.ParticipantAddress {
			continue
		}
		owner, ownerErr := liveAdmission()
		if ownerErr != nil {
			return runtimecontract.ParticipantActionApplyResult{}, ownerErr
		}
		fragment, fragmentErr := admission.AdmitFragment(owner, admission.ParticipantActionResult, resultDoc, ingress.Limits{MaxBytes: 1 << 20, MaxDepth: 64})
		return runtimecontract.ParticipantActionApplyResult{Success: row.Success, Snapshot: row.Snapshot, ActionResult: fragment}, fragmentErr
	}
	return runtimecontract.ParticipantActionApplyResult{}, invalid()
}
func (r *executionReferenceRuntime) AdmitActionsConcurrently(ctx context.Context, requests []runtimecontract.ParticipantActionRequest, snapshot binding.RuntimeSnapshotV1, _ int) ([]runtimecontract.ParticipantActionApplyResult, error) {
	var results []runtimecontract.ParticipantActionApplyResult
	for _, request := range requests {
		result, err := r.AdmitAutonomousAction(ctx, request, snapshot)
		if err != nil {
			return nil, err
		}
		results = append(results, result)
	}
	return results, nil
}

type executionCapture struct {
	Manifest backend.Manifest            `json:"manifest"`
	Controls []executionControlReference `json:"controls"`
	Bindings []json.RawMessage           `json:"bindings"`
	Actions  []nativeActionReference     `json:"actions"`
	Cases    []struct {
		Name      string   `json:"name"`
		Passed    bool     `json:"passed"`
		Expected  []string `json:"expected"`
		Accounted []string `json:"accounted"`
	} `json:"cases"`
}

func executionLiveFixture(t *testing.T) (Target, TargetOptions, executionCapture) {
	t.Helper()
	raw, err := os.ReadFile("testdata/execution-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference executionCapture
	if err = json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	target, options := targetFixture(t, stub.DefaultOptions())
	participant, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	runtime := &executionReferenceRuntime{ParticipantRuntime: participant, controls: reference.Controls, bindings: reference.Bindings, actions: reference.Actions}
	target.Manifest, target.Components.Participant = reference.Manifest, runtime
	target.Components.Time = struct{ backend.TimeRuntime }{}
	options.Runtime.Store = store.NewMemory()
	return target, options, reference
}

func TestParticipantExecutionLiveCasesMatchIndependentPython(t *testing.T) {
	target, options, reference := executionLiveFixture(t)
	initial, err := participantExecutionSnapshot(target)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := openProbe(t.Context(), target, options.Runtime, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = seedProbeSnapshot(t.Context(), options.Runtime, initial); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := owner.plane.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	if err = owner.initialize(t.Context(), options.Identity, "participant.conformance", ""); err != nil {
		t.Fatal(err)
	}
	cases, err := driveParticipantExecution(t.Context(), target, owner.plane, options.Identity)
	if err != nil {
		t.Fatal(err)
	}
	compareExecutionCases(t, cases, reference)
	if !slices.ContainsFunc(cases, func(c portable.Case) bool {
		return c.Name == "participant-execution-bounded-native-actions" && c.Passed
	}) {
		t.Fatal("no bounded actions were measured")
	}
}

func TestTargetRunsDeclaredAutonomousExecution(t *testing.T) {
	target, options, _ := executionLiveFixture(t)
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	report, err := runner.CheckTarget(t.Context(), target, options)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(report.Cases, func(c portable.Case) bool {
		return c.Name == "participant-execution-bounded-native-actions" && c.Passed
	}) {
		for _, c := range report.Cases {
			if strings.HasPrefix(c.Name, "target-") || strings.HasPrefix(c.Name, "participant-") {
				t.Logf("%s passed:%v diagnostics:%+v", c.Name, c.Passed, c.Diagnostics)
			}
		}
		t.Fatal("declared autonomous probes were not executed")
	}
}

func TestTargetRunsOnlyDeclaredSparseExecutionControls(t *testing.T) {
	target, options, _ := executionLiveFixture(t)
	doc := manifestDocument(target)
	capability := mapValue(mapValue(doc, "capabilities"), "participant_runtime")
	capability["supported_execution_control_actions"] = []string{executionPause}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	target.Manifest = backend.Manifest{}
	if err = json.Unmarshal(raw, &target.Manifest); err != nil {
		t.Fatal(err)
	}
	runtime, ok := target.Components.Participant.(*executionReferenceRuntime)
	if !ok {
		t.Fatal("wrong native fixture")
	}
	runtime.controls = slices.DeleteFunc(runtime.controls, func(row executionControlReference) bool {
		action, _ := row.Request.Action.Value()
		return action != executionPause
	})
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	report, err := runner.CheckTarget(t.Context(), target, options)
	if err != nil {
		t.Fatal(err)
	}
	var controls []portable.Case
	for _, item := range report.Cases {
		if strings.HasPrefix(item.Name, "participant-execution-") && item.Name != "participant-execution-bounded-native-actions" {
			controls = append(controls, item)
		}
	}
	if len(controls) != 1 || controls[0].Name != "participant-execution-pause" || !controls[0].Passed || controls[0].Basis != portable.FixtureOnly || len(controls[0].ExplicitNonClaims) == 0 {
		t.Fatalf("sparse control fixture was not bounded: %+v", controls)
	}
}

func compareExecutionCases(t *testing.T, cases []portable.Case, reference executionCapture) {
	t.Helper()
	if len(cases) != len(reference.Cases) {
		t.Fatalf("cases:%d want:%d", len(cases), len(reference.Cases))
	}
	for i, want := range reference.Cases {
		// The raw source repeats the drain identity after reset. A report requires distinct identities.
		if i == 6 {
			want.Name = "participant-execution-drain-after-reset"
		}
		got := cases[i]
		if got.Name != want.Name || got.Passed != want.Passed || !slices.Equal(got.Expected, want.Expected) || !slices.Equal(got.Accounted, want.Accounted) {
			t.Errorf("case %s passed:%v diagnostics:%+v want:%+v", want.Name, got.Passed, got.Diagnostics, want)
		}
	}
}
