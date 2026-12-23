package analysis

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

const guestClockSource = `name: guest-clock
variables:
  copies: {type: integer, required: true, allowed_values: [1]}
nodes:
  workstation:
    type: compute
    guest_wall_clock: {clock_ref: guest, mapping_ref: real-to-guest}
infrastructure:
  workstation: {count: "${copies}"}
time_domains:
  real: {kind: wall_clock, tick_period_seconds: {numerator: 1, denominator: 1}, epoch: unix, visibility: runtime_only, description: Real time}
  guest: {kind: wall_clock, tick_period_seconds: {numerator: 1, denominator: 1}, epoch: unix, visibility: participant_visible, description: Guest time}
clocks:
  guest: {time_domain_ref: guest, authority_kind: backend, authority_ref: apparatus.guest-clock, monotonicity: non_decreasing, description: Guest clock}
time_domain_mappings:
  real-to-guest: {source_domain_ref: real, target_domain_ref: guest, mapping_kind: affine_rational, scale: {numerator: 1, denominator: 1}, offset_ticks: -120, description: Boot offset}
time_progression_policies:
  guest-policy: {clock_ref: guest, advancement_mode: real_time, synchronization_mode: authority, reset_behavior: unsupported, replay_behavior: unsupported, description: Real time}
`

func guestClockRequest(source string, solver *Solver) Request {
	return Request{Kind: "satisfiability", Solver: solver, Source: &SourceInput{Source: sdl.SourceContext{Root: "root.yaml", RootBytes: []byte(source)}, Options: sdl.DefaultParseOptions()}}
}

func requireStale(t *testing.T, request Request, raw []byte) {
	t.Helper()
	_, err := ReplayBytesContext(t.Context(), request, raw)
	if category, _ := fault.CategoryOf(err); category != fault.EvidenceIntegrity {
		t.Fatalf("changed clock source: %v", err)
	}
}

// TestClockReplayAndStale checks that the retained evidence keeps the clock
// binding and that a changed clock source refuses the replay.
func TestClockReplayAndStale(t *testing.T) {
	executable := os.Getenv("RAES_TEST_Z3")
	if executable == "" {
		t.Skip("explicit admitted executable required")
	}
	solver, err := OpenSolver(executable)
	if err != nil {
		t.Fatal(err)
	}
	request := guestClockRequest(guestClockSource, solver)
	result, err := Analyze(request)
	if err != nil {
		t.Fatal(err)
	}
	if result.Document["outcome"] != "satisfiable" {
		t.Fatalf("outcome = %v, diagnostics = %v", result.Document["outcome"], result.Document["diagnostics"])
	}
	scenario := object(object(object(result.Document["witness"])["snapshot"])["scenario"])
	bound := object(object(object(scenario["nodes"])["workstation"])["guest_wall_clock"])
	if bound["clock_ref"] != "guest" || bound["mapping_ref"] != "real-to-guest" {
		t.Fatalf("witness clock binding = %v", bound)
	}
	raw, err := json.Marshal(result.Document)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ReplayBytesContext(t.Context(), request, raw); err != nil {
		t.Fatal(err)
	}
	requireStale(t, guestClockRequest(strings.Replace(guestClockSource, ", mapping_ref: real-to-guest", "", 1), solver), raw)
	requireStale(t, guestClockRequest(strings.Replace(guestClockSource, "offset_ticks: -120", "offset_ticks: 45", 1), solver), raw)
}
