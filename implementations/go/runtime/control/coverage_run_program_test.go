package control

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const runWithClockFixture = `name: timed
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

type timeInitializationAuthority struct{}

func (timeInitializationAuthority) Authorize(_ context.Context, _ Identity, action, _ string) error {
	if action == "time.initialize" {
		return errors.New("shared clock authorization withheld")
	}
	return nil
}

type unresponsiveTimeInitializer struct {
	testTimeRuntime

	calls int
}

func (runtime *unresponsiveTimeInitializer) Initialize(context.Context, binding.TimeModelV1, binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	runtime.calls++
	return runtimecontract.ApplyResult{}, errors.New("shared clock initialization response lost")
}

func TestRuntimeRunTimeInitializationRequiresSeparateAuthorization(t *testing.T) {
	clock := &unresponsiveTimeInitializer{}
	owner, store, plan := plannerRuntimeConfigured(t, runWithClockFixture,
		func(manifest *binding.BackendManifestV2, components *Components, _ *planning.Options) {
			updated, err := stub.Manifest(stub.Options{WithOrchestrator: true, WithEvaluator: true, WithTime: true, WithRealizationEnvelope: true})
			if err != nil {
				t.Fatal(err)
			}
			*manifest, components.Time = updated, clock
		})
	const execution = "run-with-clock-admission"
	actor := startupIdentity("operator")
	owner.target.components.Time = nil
	if _, err := owner.advancePlan(t.Context(), actor, plan, execution); categoryOfRunError(err) != fault.Conflict ||
		len(store.records) != 0 || len(store.decisions) != 0 {
		t.Fatalf("run without a clock owner created work: %v", err)
	}
	owner.target.components.Time = clock
	progress, err := owner.advancePlan(t.Context(), actor, plan, execution)
	if err != nil || progress.State != stateProgress || progress.Phase != 1 {
		t.Fatalf("provisioning did not complete before time initialization: %+v %v", progress, err)
	}
	checkRunClockFailureCuts(t, owner, store, plan, actor, execution, clock)
}

func checkRunClockFailureCuts(t *testing.T, owner *runtimeOwner, store *startupStore, plan planning.ExecutionPlan,
	actor Identity, execution string, clock *unresponsiveTimeInitializer) {
	t.Helper()
	before := store.snapshot
	owner.authority = timeInitializationAuthority{}
	if _, err := owner.advancePlan(t.Context(), actor, plan, execution); categoryOfRunError(err) != fault.Authorization || clock.calls != 0 {
		t.Fatalf("run permission bypassed clock authorization: %v", err)
	}
	owner.authority = startupAuthority{}
	store.stopped = true
	if _, err := owner.advancePlan(t.Context(), actor, plan, execution); !errors.Is(err, provider.ErrAdmissionStopped) || clock.calls != 0 {
		t.Fatalf("stopped admission still called clock backend: %v", err)
	}
	store.stopped = false
	progress, err := owner.advancePlan(t.Context(), actor, plan, execution)
	if err != nil || progress.State != stateIndeterminate || progress.Phase != 1 || clock.calls != 1 || !sameWire(store.snapshot, before) {
		t.Fatalf("uncertain initialization advanced the run: %+v %v", progress, err)
	}
}

func TestRuntimeRunParticipantUnsupportedReadinessSettlesWithoutEpisode(t *testing.T) {
	prefix, _, _ := strings.Cut(workflowTestSource, "objectives:")
	scenario := strings.Replace(prefix, "role: postcondition", "role: precondition", 1) +
		"agents:\n  waiting: {role: green, starting_assertions: [result]}\n"
	owner, store, plan := plannerRuntimeConfigured(t, scenario, func(manifest *binding.BackendManifestV2, components *Components, _ *planning.Options) {
		installRunParticipantFixture(t, manifest, components)
	})
	actor := startupIdentity("operator")
	truth := runStartTruthFixture(startProposition, "unsupported", "declared_state")
	truth["unsupported_capability_refs"] = []string{"predicate.number.less_than_or_equal"}
	owner.target.components.Evaluator = readinessFixtureEvaluator{owner.target.components.Evaluator, truth}
	const execution = "run-with-unsupported-readiness"
	for phase := range runParticipantPhase {
		progress, err := owner.advancePlan(t.Context(), actor, plan, execution)
		if err != nil || progress.Phase != phase+1 || progress.State != stateProgress {
			t.Fatalf("phase %d failed before checking participant readiness: %+v %v", phase, progress, err)
		}
	}
	before := store.snapshot
	for range 2 {
		progress, err := owner.advancePlan(t.Context(), actor, plan, execution)
		if err != nil || progress.Phase != runParticipantPhase || progress.State != stateFailed || !sameWire(store.snapshot, before) {
			t.Fatalf("unsupported startup assertion did not fail before publishing an episode: %+v %v", progress, err)
		}
	}
}

func TestRuntimeSharedClockDoesNotReplaceInvalidRetainedState(t *testing.T) {
	owner, store := emptyOwner(t)
	var declaration binding.TimeModelV1
	readMaterializationFixture(t, "../../../../contracts/fixtures/time/time-model-v1/valid/reference.json", &declaration)
	clock := &unresponsiveTimeInitializer{}
	owner.target.components.Time = clock
	apply := owner.initializeSharedTime(declaration, processor.CompiledTimeModel{})
	invalid := json.RawMessage(`{"schema_version":"time-runtime-state/v1","clocks":{}}`)
	if err := setField(&store.snapshot.Snapshot.TimeModelState, invalid); err != nil {
		t.Fatal(err)
	}
	before := store.snapshot
	if result, err := apply(t.Context(), before.Snapshot); categoryOfRunError(err) != fault.EvidenceIntegrity ||
		result.Success || clock.calls != 0 || !sameWire(store.snapshot, before) {
		t.Fatalf("invalid retained clock evidence initiated a replacement: %v", err)
	}
}
