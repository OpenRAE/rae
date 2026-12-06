package control

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
)

type testTimeRuntime struct {
	backend.TimeRuntime

	changed bool
}

type mutatingTimeReadback struct {
	testTimeRuntime

	forgeTime bool
}

func (runtime mutatingTimeReadback) State(ctx context.Context, snapshot binding.RuntimeSnapshotV1) (binding.TimeRuntimeStateV1, error) {
	entries, _ := snapshot.Entries.Value()
	entries["provision.node.foreign"] = json.RawMessage(`{"forged":true}`)
	if runtime.forgeTime {
		applied, err := runtime.Pause(ctx, "time.clock.logical", snapshot)
		if err != nil {
			return binding.TimeRuntimeStateV1{}, err
		}
		snapshot = applied.Snapshot
	}
	return runtime.testTimeRuntime.State(ctx, snapshot)
}

func (runtime testTimeRuntime) State(_ context.Context, snapshot binding.RuntimeSnapshotV1) (binding.TimeRuntimeStateV1, error) {
	var state binding.TimeRuntimeStateV1
	body, _ := snapshot.TimeModelState.Value()
	err := json.Unmarshal(body, &state)
	return state, err
}

func (runtime testTimeRuntime) Pause(_ context.Context, clock string, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	body, _ := snapshot.TimeModelState.Value()
	state := struct {
		Version     string                     `json:"schema_version"`
		Declaration string                     `json:"declaration_digest"`
		Clocks      map[string]json.RawMessage `json:"clocks"`
	}{}
	if err := json.Unmarshal(body, &state); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	var clockRecord map[string]json.RawMessage
	if err := json.Unmarshal(state.Clocks[clock], &clockRecord); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	var history []json.RawMessage
	if err := json.Unmarshal(clockRecord["history"], &history); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	if runtime.changed {
		var old map[string]json.RawMessage
		if err := json.Unmarshal(history[0], &old); err != nil {
			return runtimecontract.ApplyResult{}, err
		}
		old["resulting_state"] = json.RawMessage(`"paused"`)
		changed, err := json.Marshal(old)
		if err != nil {
			return runtimecontract.ApplyResult{}, err
		}
		history[0] = changed
	}
	history = append(history, json.RawMessage(`{"sequence":1,"kind":"pause","previous":{"segment":0,"tick":0,"microstep":0},"resulting":{"segment":0,"tick":0,"microstep":0},"resulting_state":"paused"}`))
	historyBody, err := json.Marshal(history)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	clockRecord["history"] = historyBody
	clockRecord["state"] = json.RawMessage(`"paused"`)
	clockRecord["sequence"] = json.RawMessage(`1`)
	state.Clocks[clock], err = json.Marshal(clockRecord)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	if err := setField(&snapshot.TimeModelState, state); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, nil
}

func TestRuntimeTimeControlPublishesOneExactTransition(t *testing.T) {
	for _, changed := range []bool{false, true} {
		owner, store := emptyOwner(t)
		owner.target.components.Time = testTimeRuntime{changed: changed}
		installReferenceTimeState(t, &store.snapshot.Snapshot)
		identity := startupIdentity("operator")
		if _, readErr := owner.ReadTime(t.Context(), identity); readErr != nil {
			t.Fatal(readErr)
		}
		result, err := owner.ApplyTime(t.Context(), identity, TimeRequest{Action: PauseTime, Clock: "time.clock.logical"})
		if changed {
			if err == nil || store.snapshot.Revision != 12 {
				t.Fatalf("rewritten history committed at revision %d: %v", store.snapshot.Revision, err)
			}
		} else if err != nil || !result.Success || store.snapshot.Revision != 13 || len(store.events) != 1 {
			t.Fatalf("time pause = %v at revision %d: %v", result.Success, store.snapshot.Revision, err)
		}
	}
}

func TestRuntimeTimeReadbackCannotRewriteTheAcceptedCut(t *testing.T) {
	for _, forgeTime := range []bool{false, true} {
		owner, store := emptyOwner(t)
		owner.target.components.Time = mutatingTimeReadback{forgeTime: forgeTime}
		installReferenceTimeState(t, &store.snapshot.Snapshot)
		before, err := isolatedSnapshot(store.snapshot.Snapshot)
		if err != nil {
			t.Fatal(err)
		}
		read, err := owner.ReadTime(t.Context(), startupIdentity("operator"))
		if (err != nil) != forgeTime || !sameWire(before, store.snapshot.Snapshot) || store.snapshot.Revision != 12 {
			t.Fatalf("mutating readback forge=%t changed the cut or had the wrong result: %v", forgeTime, err)
		}
		if !forgeTime {
			expected, checkErr := owner.timeState(before)
			if checkErr != nil || !sameWire(read, expected) {
				t.Fatalf("honest clock data did not survive unrelated input mutation: %v", checkErr)
			}
		}
	}
}

type initializingTimeFixture struct {
	backend.TimeRuntime

	t             *testing.T
	declaration   binding.TimeModelV1
	foreignChange bool
	calls         int
}

func (runtime *initializingTimeFixture) Initialize(_ context.Context, model binding.TimeModelV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	runtime.calls++
	if !sameWire(model, runtime.declaration) {
		runtime.t.Fatal("backend received a different time declaration")
	}
	installReferenceTimeState(runtime.t, &snapshot)
	if err := bindReferenceTimeDigest(&snapshot, model); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	if runtime.foreignChange {
		entries, _ := snapshot.Entries.Value()
		entries["provision.node.foreign"] = json.RawMessage(`{"forged":true}`)
	}
	return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, nil
}

func bindReferenceTimeDigest(snapshot *binding.RuntimeSnapshotV1, model binding.TimeModelV1) error {
	body, err := json.Marshal(model)
	if err != nil {
		return err
	}
	canonical, err := canonjson.Sorted(body, true)
	if err != nil {
		return err
	}
	var state binding.TimeRuntimeStateV1
	stateBody, _ := snapshot.TimeModelState.Value()
	if err := json.Unmarshal(stateBody, &state); err != nil {
		return err
	}
	if err := setField(&state.DeclarationDigest, digest.SHA256(canonical)); err != nil {
		return err
	}
	return setField(&snapshot.TimeModelState, state)
}

func TestRuntimeSharedTimeInitializationKeepsTheAdmittedCut(t *testing.T) {
	const reference = "../../../../contracts/fixtures/time/time-model-v1/valid/reference.json"
	var declaration binding.TimeModelV1
	readMaterializationFixture(t, reference, &declaration)
	model := processor.CompiledTimeModel{Clocks: []processor.Clock{{Address: "time.clock.logical", TimeDomainAddress: "time.domain.logical",
		AuthorityKind: "runtime", AuthorityRef: "runtime.clock"}}}

	for _, test := range []struct {
		name          string
		foreignChange bool
		falseReadback bool
	}{
		{name: "exact readback"},
		{name: "unowned entry", foreignChange: true},
		{name: "rewritten clock", falseReadback: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := &initializingTimeFixture{TimeRuntime: mutatingTimeReadback{forgeTime: test.falseReadback},
				t: t, declaration: declaration, foreignChange: test.foreignChange}
			checkTimeInitialization(t, fixture, model, test.foreignChange || test.falseReadback)
		})
	}
}

func TestRuntimeClockInitializationRefusalMustPreserveTheEntireSnapshot(t *testing.T) {
	owner, store := emptyOwner(t)
	baseline := store.snapshot.Snapshot
	changed, err := isolatedSnapshot(baseline)
	if err != nil {
		t.Fatal(err)
	}
	if err := setField(&changed.Metadata, map[string]string{"source": "time-adapter"}); err != nil {
		t.Fatal(err)
	}
	var declaration binding.TimeModelV1
	model := processor.CompiledTimeModel{}
	for _, row := range []struct {
		name     string
		snapshot binding.RuntimeSnapshotV1
		known    bool
	}{
		{"unchanged failure", baseline, true},
		{"failure with an unowned effect", changed, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			result := runtimecontract.ApplyResult{Snapshot: row.snapshot}
			returned, verifyErr := owner.validateSharedTimeInitialization(t.Context(), baseline, result, declaration, model)
			if (verifyErr == nil) != row.known || returned.Success || row.known && !sameWire(returned.Snapshot, baseline) {
				t.Fatalf("clock failure evidence = %+v, %v", returned, verifyErr)
			}
		})
	}
}

func checkTimeInitialization(t *testing.T, fixture *initializingTimeFixture, model processor.CompiledTimeModel, invalid bool) {
	t.Helper()
	owner, store := emptyOwner(t)
	owner.target.components.Time = fixture
	apply := owner.initializeSharedTime(fixture.declaration, model)
	out, err := apply(t.Context(), store.snapshot.Snapshot)
	if fixture.calls != 1 || declared(store.snapshot.Snapshot.TimeModelState) {
		t.Fatal("initialization changed the predecessor or repeated the backend call")
	}
	if invalid {
		if err == nil {
			t.Fatal("invalid time initialization was admitted")
		}
		return
	}
	if err != nil || !out.Success {
		t.Fatalf("initialization was refused: %v", err)
	}
	reused, err := apply(t.Context(), out.Snapshot)
	if err != nil || !reused.Success || !sameWire(out.Snapshot, reused.Snapshot) || fixture.calls != 1 {
		t.Fatalf("initialized time state was not reused: %v", err)
	}
	checkSharedTimeRejectsForeignDeclaration(t, owner, fixture, apply, out.Snapshot)
}

func checkSharedTimeRejectsForeignDeclaration(t *testing.T, owner *runtimeOwner, fixture *initializingTimeFixture,
	apply applyEffect, snapshot binding.RuntimeSnapshotV1) {
	t.Helper()
	state, err := owner.timeState(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if updateErr := setField(&state.DeclarationDigest, digest.SHA256([]byte("different declared clock"))); updateErr != nil {
		t.Fatal(updateErr)
	}
	if updateErr := setField(&snapshot.TimeModelState, state); updateErr != nil {
		t.Fatal(updateErr)
	}
	result, err := apply(t.Context(), snapshot)
	if err == nil || result.Success || fixture.calls != 1 {
		t.Fatalf("the runtime reused or reinitialized a foreign clock declaration: %v", err)
	}
}

func TestRuntimeRunPublishesSharedTimeBeforeLaterPhases(t *testing.T) {
	const source = `name: timed
nodes:
  server: {type: compute}
time_domains:
  logical:
    kind: logical
    tick_period_seconds: {numerator: 1, denominator: 1}
    epoch: unanchored
    visibility: runtime_only
    description: logical ticks
clocks:
  logical:
    time_domain_ref: logical
    authority_kind: runtime
    authority_ref: runtime.clock
    monotonicity: non_decreasing
    description: logical clock
`
	component := &initializingTimeFixture{TimeRuntime: testTimeRuntime{}, t: t}
	owner, store, plan := plannerRuntimeConfigured(t, source, func(manifest *binding.BackendManifestV2, components *Components, _ *planning.Options) {
		updated, err := stub.Manifest(stub.Options{WithOrchestrator: true, WithEvaluator: true, WithTime: true, WithRealizationEnvelope: true})
		if err != nil {
			t.Fatal(err)
		}
		*manifest, components.Time = updated, component
	})
	declaration, err := compiledTimeDeclaration(plan.Model())
	if err != nil || declaration == nil {
		t.Fatalf("expected the compiled time declaration: %v", err)
	}
	component.declaration = *declaration
	actor := startupIdentity("operator")
	run, err := owner.Run(t.Context(), actor, owner.scope)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 3; i++ {
		progress, advanceErr := run.AdvancePlan(t.Context(), actor, plan, "time-initialization")
		if advanceErr != nil || progress.State != stateProgress || progress.Phase != i {
			t.Fatalf("phase %d failed: %+v, %v", i, progress, advanceErr)
		}
		if declared(store.snapshot.Snapshot.TimeModelState) != (i >= 2) {
			t.Fatalf("phase %d published the clock at the wrong cut", i)
		}
	}
	if component.calls != 1 || store.snapshot.Revision != 14 {
		t.Fatalf("shared time was not initialized exactly once: %d calls at revision %d", component.calls, store.snapshot.Revision)
	}
}

func installReferenceTimeState(t *testing.T, snapshot *binding.RuntimeSnapshotV1) {
	t.Helper()
	input, err := os.ReadFile("../../../../contracts/fixtures/time/time-runtime-state-v1/valid/reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var normalized json.RawMessage
	if decodeErr := json.Unmarshal(input, &normalized); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	if updateErr := setField(&snapshot.TimeModelState, normalized); updateErr != nil {
		t.Fatal(updateErr)
	}
}
