package control

import (
	"encoding/json"
	"math/big"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

const (
	gateAssertion   = "evaluation.assertion.boundary-checks-recorded"
	gateProposition = "evaluation.proposition.boundary-checks-recorded"
	gateParticipant = "participant.behavior.participant-agent"
)

// gatedSchedulingModel gates the reference participant on one starting assertion.
//
//nolint:ireturn // The compiled model is public only through its interface.
func gatedSchedulingModel(t *testing.T) processor.RuntimeModel {
	t.Helper()
	raw, err := os.ReadFile("testdata/scheduling-reference.sdl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	source := strings.Replace(string(raw), "    proposition: boundary-checks-recorded\n    role: postcondition\n", "    proposition: boundary-checks-recorded\n    role: precondition\n", 1)
	source = strings.Replace(source, "  participant-agent:\n", "  participant-agent:\n    starting_assertions:\n    - boundary-checks-recorded\n", 1)
	scenario, err := sdl.Parse([]byte(source), sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := processor.Compile(scenario, nil)
	if err != nil {
		t.Fatal(err)
	}
	return compiled.Model()
}

// withTrueGate adds the admitted entries and a true result for the gate.
func withTrueGate(t *testing.T, snapshot binding.RuntimeSnapshotV1) binding.RuntimeSnapshotV1 {
	t.Helper()
	return editSnapshot(t, snapshot, func(document map[string]any) {
		entries, _ := document["entries"].(map[string]any)
		if entries == nil {
			entries = map[string]any{}
		}
		entries[gateAssertion] = map[string]any{"address": gateAssertion, "domain": "evaluation", "resource_type": "assertion", "payload": map[string]any{"proposition_address": gateProposition, "polarity": "positive"}}
		entries[gateProposition] = map[string]any{"address": gateProposition, "domain": "evaluation", "resource_type": "proposition", "payload": map[string]any{"name": "boundary-checks-recorded", "evaluation_basis": "observed_state"}}
		document["entries"] = entries
		document["proposition_truth_results"] = map[string]any{gateAssertion: map[string]any{
			"schema_version": "proposition-truth-result/v1", "result_id": "truth-gate-true",
			"proposition_address": gateProposition, "assertion_address": gateAssertion, "assertion_polarity": "positive",
			"proposition_outcome": truthTrue, "assertion_outcome": truthTrue, "evaluation_basis": "observed_state",
			"indeterminacy_reason": nil,
			"probe_binding": map[string]any{
				"binding_id": "gate-binding", "implementation_id": "example/gate-probe", "implementation_version": "1.0.0",
				"artifact_digest": "sha256:" + strings.Repeat("a", 64), "backend_manifest_ref": "backend-manifest:stub",
				"proposition_address": gateProposition, "capability_refs": []any{"predicate.boolean.equals", "evidence.log"},
			},
			"evidence_refs": []any{"experiment-evidence:gate"}, "declared_artifact_digest": nil,
			"temporal_context": map[string]any{"boundary_ref": "agents.participant-agent:start", "time_domain": "scenario_time", "clock_authority": "runtime.time-coordinator"},
			"loss_disclosures": []any{}, "unsupported_capability_refs": []any{},
		}}
	})
}

// Setup starts only participants without starting assertions. A gated
// participant waits for a later pass, even when its gate is already true.
func TestSchedulingSetupStartsOnlyUngatedParticipants(t *testing.T) {
	owner, _ := emptyOwner(t)
	installScheduling(t, owner, gatedSchedulingModel(t))
	component, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	owner.target.components.Participant = component
	reference := schedulingInitializationReference(t)
	before := withTrueGate(t, reference)
	if owner.admittedAssertionOutcome(before, gateAssertion) != truthTrue {
		t.Fatal("fixture gate is not admitted as true")
	}
	policy := owner.scheduling.policies[0]
	setup, err := owner.initializeScheduling(t.Context(), before)
	if err != nil || !setup.Success || schedulingReleased(setup.Snapshot, policy, gateParticipant) || !hasDiagnostic(setup.Diagnostics, releaseWaitingCode) {
		t.Fatalf("setup released a gated participant: success=%v diagnostics=%v err=%v", setup.Success, setup.Diagnostics, err)
	}
	if episodes, _ := setup.Snapshot.ParticipantEpisodeResults.Value(); len(episodes) != 0 {
		t.Fatal("setup started a gated episode")
	}
	pending, err := owner.schedulingReleasePending(setup.Snapshot, policy)
	if err != nil || !pending {
		t.Fatalf("true gate left no release pending: %v", err)
	}
	released, err := owner.releaseSchedulingPolicy(t.Context(), policy, setup.Snapshot)
	if err != nil || !released.Success || !schedulingReleased(released.Snapshot, policy, gateParticipant) {
		t.Fatalf("pass did not release: success=%v diagnostics=%v err=%v", released.Success, released.Diagnostics, err)
	}
}

func schedulingInitializationReference(t *testing.T) binding.RuntimeSnapshotV1 {
	t.Helper()
	raw, err := os.ReadFile("testdata/scheduling-initialization.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference struct {
		Before binding.RuntimeSnapshotV1 `json:"before"`
	}
	if err = json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	return reference.Before
}

// A committed true result releases through the driver's next due pass, even
// when no participant cadence is pending.
func TestSchedulingDriverRunsAPassWhenATrueReportReleasesAParticipant(t *testing.T) {
	owner, _ := emptyOwner(t)
	installScheduling(t, owner, gatedSchedulingModel(t))
	component, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	owner.target.components.Participant = component
	setup, err := owner.initializeScheduling(t.Context(), schedulingInitializationReference(t))
	if err != nil || !setup.Success {
		t.Fatalf("setup=%v,%v", setup.Diagnostics, err)
	}
	driver := &clockDriver{owner: owner, pacer: newStepPacer(), rates: []clockRate{{clock: autonomousClock, perTick: big.NewRat(1, 1)}}, deadlines: map[deadlineKey]time.Time{}, idle: -1}
	if _, found, nextErr := driver.next(setup.Snapshot); nextErr != nil || found {
		t.Fatalf("waiting participant scheduled work: found=%v err=%v", found, nextErr)
	}
	step, found, err := driver.next(withTrueGate(t, setup.Snapshot))
	if err != nil || !found || step != (clockStep{clock: autonomousClock}) {
		t.Fatalf("release step=%+v found=%v err=%v", step, found, err)
	}
}
