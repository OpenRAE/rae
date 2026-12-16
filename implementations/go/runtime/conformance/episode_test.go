package conformance

import (
	"os"
	"testing"

	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

func TestEpisodeStructureRequiresRecordedHistory(t *testing.T) {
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
	r, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	result, err := r.episodeCase(policyTarget(t), compiled.Model(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Passed || result.Outcome != portable.OutcomeUnsupported || len(result.Diagnostics) != 1 {
		t.Fatalf("missing history = %+v", result)
	}
	result, err = r.episodeCase(policyTarget(t), compiled.Model(), &binding.RuntimeSnapshotV1{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Passed || result.Outcome != portable.OutcomeFailed {
		t.Fatalf("empty history = %+v", result)
	}
}
func TestEpisodePolicyAllowsOnlyAuthoredReasonsAndResetActions(t *testing.T) {
	policy := map[string]any{"conditions": []any{map[string]any{"terminal_reason": "completed"}}, "reset_control_actions": []any{executionReset}}
	for _, row := range []struct {
		reason, action string
		pass           bool
	}{{"completed", "", true}, {"interrupted", "", true}, {"timed_out", "", false}, {"", executionReset, true}, {"", episodeRestart, false}} {
		if got := episodePolicyAllows(policy, map[string]any{"terminal_reason": row.reason, "control_action": row.action}); got != row.pass {
			t.Errorf("reason %s, action %s: %t", row.reason, row.action, got)
		}
	}
}
