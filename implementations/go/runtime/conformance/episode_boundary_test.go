package conformance

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

//nolint:ireturn // Only an authentic compilation supplies the governing model.
func boundaryEpisodeHistory(t *testing.T) (*Runner, processor.RuntimeModel, binding.RuntimeSnapshotV1, map[string][]map[string]any, string) {
	t.Helper()
	raw, err := os.ReadFile("../../../../contracts/fixtures/sdl/participant-episode-policy-v1/valid/standalone-episode-structure.yaml")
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
	governing, err := episodeGoverning(compiled.Model())
	if err != nil || len(governing) != 1 {
		t.Fatal("authored policy is absent")
	}
	participant := ""
	for key := range governing {
		participant = key
	}
	runtime, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	var initial binding.RuntimeSnapshotV1
	if err = json.Unmarshal([]byte(`{"entries":{}}`), &initial); err != nil {
		t.Fatal(err)
	}
	started, err := runtime.Initialize(t.Context(), runtimecontract.EpisodeInitializeRequest{ParticipantAddress: participant, EpisodeID: new("episode:authored")}, initial)
	if err != nil || !started.Success {
		t.Fatal("fixture did not initialize")
	}
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	return runner, compiled.Model(), started.Snapshot, governing, participant
}

func TestEpisodeBoundaryRecordedHistoryUsesOneAuthoredPolicy(t *testing.T) {
	runner, model, snapshot, governing, participant := boundaryEpisodeHistory(t)
	result, err := runner.episodeCase(policyTarget(t), model, &snapshot)
	if err != nil || !result.Passed {
		t.Fatalf("recorded authored history was rejected: %v %+v", err, result.Diagnostics)
	}
	history := mapValue(snapshotDocument(snapshot), "participant_episode_history")
	policies := governing[participant]
	diagnostics, err := runner.episodeHistoryDiagnostics(snapshot, map[string][]map[string]any{participant: {policies[0], policies[0]}}, history)
	if err != nil || len(diagnostics) != 1 || diagnostics[0].Code != "conformance.participant-episode-structure-invalid" {
		t.Fatal("multiple governing policies supplied unambiguous authority")
	}
	events := []any{map[string]any{"terminal_reason": "completed"}, map[string]any{"control_action": episodeRestart}, map[string]any{"terminal_reason": "timed_out"}, "untyped"}
	diagnostics = episodePolicyDiagnostics(policies[0], events, participant)
	if len(diagnostics) != 2 || diagnostics[0].Address != participant+"[0]" || diagnostics[1].Address != participant+"[1]" {
		t.Fatal("history did not retain the exact authored violations")
	}
}
