package planning_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

const guestClockScenario = `name: guest-clock
variables:
  guest_offset: {type: integer, default: -120}
nodes:
  workstation:
    type: compute
    guest_wall_clock: {clock_ref: guest, mapping_ref: real-to-guest}
infrastructure:
  workstation: {count: 1}
time_domains:
  real: {kind: wall_clock, tick_period_seconds: {numerator: 1, denominator: 1}, epoch: unix, visibility: runtime_only, description: Real time}
  guest: {kind: wall_clock, tick_period_seconds: {numerator: 1, denominator: 1}, epoch: unix, visibility: participant_visible, description: Guest time}
clocks:
  guest: {time_domain_ref: guest, authority_kind: backend, authority_ref: apparatus.guest-clock, monotonicity: non_decreasing, description: Guest clock}
time_domain_mappings:
  real-to-guest: {source_domain_ref: real, target_domain_ref: guest, mapping_kind: affine_rational, scale: {numerator: 1, denominator: 1}, offset_ticks: "${guest_offset}", description: Boot offset}
time_progression_policies:
  guest-policy: {clock_ref: guest, advancement_mode: real_time, synchronization_mode: authority, reset_behavior: unsupported, replay_behavior: unsupported, description: Real time}
`

const (
	guestClockCode    = "provisioner.guest-wall-clock-unsupported"
	guestClockAddress = "provision.node.workstation"
)

func guestClockManifest(t *testing.T, support any) binding.BackendManifestV2 {
	t.Helper()
	return changeManifest(t, func(record map[string]any) {
		provisioner := requireType[map[string]any](t, requireType[map[string]any](t, record["capabilities"])["provisioner"])
		if support != nil {
			provisioner["supports_guest_wall_clock"] = support
		}
	})
}

func compileGuestClock(t *testing.T, raw string, offset int) processor.Compilation { //nolint:ireturn // The compiler returns this opaque handle.
	t.Helper()
	scenario, err := sdl.Parse([]byte(raw), sdl.DefaultParseOptions())
	requireNoError(t, err)
	compiled, err := processor.Compile(scenario, map[string]any{"guest_offset": offset})
	requireNoError(t, err)
	return compiled
}

func guestClockCodes(t *testing.T, raw string, support any) []string {
	t.Helper()
	result, err := planning.PlanWithManifest(compileGuestClock(t, raw, -120), guestClockManifest(t, support), planning.Options{})
	requireNoError(t, err)
	codes := []string{}
	for _, finding := range result.Diagnostics {
		if finding.Code == guestClockCode && (finding.Address != guestClockAddress || finding.Domain != "provisioning" || !strings.Contains(finding.Message, "supports_guest_wall_clock")) {
			t.Fatalf("finding = %+v", finding)
		}
		if finding.Domain == "provisioning" {
			codes = append(codes, finding.Code)
		}
	}
	return codes
}

func TestClockUnsupportedNeedsAnExplicitGrant(t *testing.T) {
	unbound := strings.Replace(guestClockScenario, "    guest_wall_clock: {clock_ref: guest, mapping_ref: real-to-guest}\n", "", 1)
	for name, test := range map[string]struct {
		source  string
		support any
		refused bool
	}{
		"omitted": {guestClockScenario, nil, true}, "disabled": {guestClockScenario, false, true},
		"granted": {guestClockScenario, true, false}, "unbound": {unbound, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			if codes := guestClockCodes(t, test.source, test.support); slices.Contains(codes, guestClockCode) != test.refused {
				t.Fatalf("codes = %v", codes)
			}
		})
	}
}

func TestClockPlanCarriesTheResolvedRequest(t *testing.T) {
	for _, offset := range []int{-120, 45} {
		payload := guestClockPayload(t, guestClockScenario, offset)
		authored := requireType[map[string]any](t, requireType[map[string]any](t, requireType[map[string]any](t, payload["spec"])["node"])["guest_wall_clock"])
		if authored["clock_ref"] != "guest" || authored["mapping_ref"] != "real-to-guest" {
			t.Fatalf("authored = %v", authored)
		}
		request := requireType[map[string]any](t, payload["guest_wall_clock"])
		for member, address := range map[string]string{"clock": "time.clock.guest", "domain": "time.domain.guest", "progression_policy": "time.policy.guest-policy", "mapping": "time.mapping.real-to-guest", "source_domain": "time.domain.real"} {
			if got := requireType[map[string]any](t, request[member])["address"]; got != address {
				t.Fatalf("%s = %v, want %s", member, got, address)
			}
		}
		if got := requireType[map[string]any](t, request["mapping"])["offset_ticks"]; got != float64(offset) {
			t.Fatalf("offset = %v, want %d", got, offset)
		}
		if _, present := requireType[map[string]any](t, request["progression_policy"])["step_ticks"]; present {
			t.Fatal("the request has an empty optional field")
		}
	}
	unmapped := strings.Replace(guestClockScenario, ", mapping_ref: real-to-guest", "", 1)
	request := requireType[map[string]any](t, guestClockPayload(t, unmapped, 0)["guest_wall_clock"])
	if len(request) != 3 {
		t.Fatalf("unmapped request = %v", request)
	}
}

func guestClockPayload(t *testing.T, raw string, offset int) map[string]any {
	t.Helper()
	model := compileGuestClock(t, raw, offset).Model().View()
	for _, resource := range model.Resources {
		if resource.Address != guestClockAddress {
			continue
		}
		var payload map[string]any
		requireNoError(t, json.Unmarshal(resource.Payload.JSON(), &payload))
		return payload
	}
	t.Fatal("the node resource is absent")
	return nil
}

// TestClockPreparedNodeCannotGrantABinding adds each form of the binding to a
// node that the collection authority admits without it.
func TestClockPreparedNodeCannotGrantABinding(t *testing.T) {
	const source = "name: example\nrealization: {default: closed, scopes: [{field_pointer: /nodes, posture: open}, {field_pointer: /nodes/host, posture: closed}]}\nnodes: {host: {type: compute}}\n"
	original := preparedSelectionFixture(t, source)
	authored := map[string]any{"clock_ref": "guest", "mapping_ref": "real-to-guest"}
	resolved := guestClockPayload(t, guestClockScenario, -120)["guest_wall_clock"]
	for name, test := range map[string]struct {
		location string
		value    any
		admitted bool
	}{
		"unbound":       {"", nil, true},
		"authored":      {"node", authored, false},
		"authored-null": {"node", nil, false},
		"resolved":      {"payload", resolved, false},
		"resolved-null": {"payload", nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			selected := additionalPreparedNode(t, original.Provisioning(), func(operation map[string]any) {
				payload := requireType[map[string]any](t, operation["payload"])
				switch test.location {
				case "payload":
					payload["guest_wall_clock"] = test.value
				case "node":
					requireType[map[string]any](t, requireType[map[string]any](t, payload["spec"])["node"])["guest_wall_clock"] = test.value
				}
			})
			admitted, violation, err := planning.CheckPreparedSelection(original, selected)
			if (admitted != nil && violation == "" && err == nil) != test.admitted {
				t.Fatalf("admitted = %v, violation = %q, error = %v", admitted != nil, violation, err)
			}
		})
	}
}
