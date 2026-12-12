package control

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	runtimestore "github.com/OpenRAE/rae/implementations/go/runtime/store"
)

// autonomousStub adds the autonomous action methods to the stub episode
// runtime. The composition checks need the methods, not their results.
type autonomousStub struct {
	backend.ParticipantRuntime
}

func (autonomousStub) AdmitAutonomousAction(context.Context, runtimecontract.ParticipantActionRequest, binding.RuntimeSnapshotV1) (runtimecontract.ParticipantActionApplyResult, error) {
	return runtimecontract.ParticipantActionApplyResult{}, schedulingUnavailable()
}

//nolint:ireturn // The port interface fixes this result type.
func (autonomousStub) BindAutonomousAction(context.Context, backend.AutonomousActionBinding, binding.RuntimeSnapshotV1) (runtimecontract.ParticipantActionRequest, error) {
	return nil, schedulingUnavailable()
}

//nolint:ireturn // NewTarget gives the sealed Target interface.
func schedulingTarget(t *testing.T, participant backend.ParticipantRuntime) Target {
	t.Helper()
	manifest, err := stub.Manifest(stub.Options{WithOrchestrator: true, WithEvaluator: true, WithParticipantRuntime: true, WithTime: true})
	if err != nil {
		t.Fatal(err)
	}
	provisioner, err := stub.NewProvisioner()
	if err != nil {
		t.Fatal(err)
	}
	orchestrator, err := stub.NewOrchestrator()
	if err != nil {
		t.Fatal(err)
	}
	evaluator, err := stub.NewEvaluator()
	if err != nil {
		t.Fatal(err)
	}
	// The processor reference declares autonomous execution for the
	// scheduling reference scenario.
	var reference []struct {
		Manifest binding.BackendManifestV2 `json:"manifest"`
	}
	raw, err := os.ReadFile("../../processor/testdata/autonomous-support.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	declared, _ := reference[0].Manifest.Capabilities.Value()
	capabilities, _ := manifest.Capabilities.Value()
	capabilities.ParticipantRuntime = declared.ParticipantRuntime
	rawClock, _ := capabilities.Time.Value()
	var clock map[string]any
	if err = json.Unmarshal(rawClock, &clock); err != nil {
		t.Fatal(err)
	}
	clock["supports_coordinated_participant_reset"] = true
	if err = setField(&capabilities.Time, clock); err != nil {
		t.Fatal(err)
	}
	if err = setField(&manifest.Capabilities, capabilities); err != nil {
		t.Fatal(err)
	}
	target, err := NewTarget(manifest, Components{Provisioner: provisioner, Orchestrator: orchestrator, Evaluator: evaluator, Participant: participant, Time: &testTimeRuntime{}})
	if err != nil {
		t.Fatal(err)
	}
	return target
}

func TestSchedulingCompositionNeedsAnAutonomousRuntimeAndOneModel(t *testing.T) {
	episodes, err := stub.NewParticipantRuntimeWithConfiguration(stub.Configuration{Clock: testStartupClock})
	if err != nil {
		t.Fatal(err)
	}
	model := schedulingModel(t)
	installed, err := NewSchedulingBinding(model)
	if err != nil {
		t.Fatal(err)
	}
	compose := func(participant backend.ParticipantRuntime, configure func(*Options)) error {
		_, composeErr := episodeOwner(t, schedulingTarget(t, participant), runtimestore.NewMemory(), func(options *Options) {
			options.Scheduling = installed
			if configure != nil {
				configure(options)
			}
		})
		return composeErr
	}
	if err = compose(episodes, nil); err == nil {
		t.Fatalf("a runtime without autonomous actions was composed: %v", err)
	}
	if err = compose(autonomousStub{episodes}, func(options *Options) { options.Participants.OutcomeModel = episodeModel(t, nil) }); err == nil {
		t.Fatal("a scheduling binding with a different participant model was composed")
	}
	if err = compose(autonomousStub{episodes}, func(options *Options) { options.Scheduling = &schedulingInstallation{} }); err == nil {
		t.Fatal("an empty scheduling installation was composed")
	}
	if err = compose(autonomousStub{episodes}, nil); err != nil {
		t.Fatalf("a valid scheduling binding was refused: %v", err)
	}
}

func TestSchedulingCapacityAboveOneNeedsAControlledRuntime(t *testing.T) {
	installed := requireType[*schedulingInstallation](t, schedulingOwnerForSource(t, "scheduling-concurrent.sdl.yaml").scheduling)
	episodes, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	limited := false
	for _, policy := range installed.policies {
		if capacity, _ := policy.Capacity.Int64(); capacity > 1 {
			limited = true
		}
	}
	if !limited {
		t.Fatal("the concurrent reference has no policy with capacity above one")
	}
	if installed.supportsCapacity(autonomousStub{episodes}) {
		t.Fatal("a runtime without execution control accepted capacity above one")
	}
	if !installed.supportsCapacity(&concurrentNative{}) {
		t.Fatal("a controlled runtime refused capacity above one")
	}
	single := requireType[*schedulingInstallation](t, schedulingOwnerForSource(t, "scheduling-reference.sdl.yaml").scheduling)
	if !single.supportsCapacity(autonomousStub{episodes}) {
		t.Fatal("a runtime without execution control refused capacity one")
	}
}
