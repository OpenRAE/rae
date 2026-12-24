package admission

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

const clockPlanContract = "provisioning-plan-v1"

func clockPlan(t *testing.T) (plan, operation, payload, request map[string]any) {
	t.Helper()
	raw, err := os.ReadFile("testdata/guest-wall-clock-plan.json")
	if err != nil {
		t.Fatal(err)
	}
	plan = object(decodeRuleObject(t, string(raw)))
	operation = object(array(plan["operations"])[0])
	payload = object(operation["payload"])
	return plan, operation, payload, object(payload[fieldGuestWallClock])
}

func clockAuthored(payload map[string]any) map[string]any {
	return object(at(payload, "spec", termNode))
}

func clockVerdict(t *testing.T, plan any) error {
	t.Helper()
	raw, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	_, err = boundTestOwner(t).Validate(clockPlanContract, raw, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}, nil)
	return err
}

func clockPeer(t *testing.T, plan map[string]any) (payload, request map[string]any) {
	t.Helper()
	_, operation, payload, request := clockPlan(t)
	operation["address"] = "provision.node.peer"
	plan["operations"] = append(array(plan["operations"]), operation)
	return payload, request
}

func TestClockForgery(t *testing.T) {
	t.Parallel()
	for name, damage := range map[string]func(t *testing.T, plan, operation, payload, request map[string]any){
		"null request":  func(_ *testing.T, _, _, payload, _ map[string]any) { payload[fieldGuestWallClock] = nil },
		"null authored": func(_ *testing.T, _, _, payload, _ map[string]any) { clockAuthored(payload)[fieldGuestWallClock] = nil },
		"resolved only": func(_ *testing.T, _, _, payload, _ map[string]any) {
			delete(clockAuthored(payload), fieldGuestWallClock)
		},
		"authored only":      func(_ *testing.T, _, _, payload, _ map[string]any) { delete(payload, fieldGuestWallClock) },
		"mapping only":       func(_ *testing.T, _, _, _, request map[string]any) { delete(request, fieldSourceDomain) },
		"source domain only": func(_ *testing.T, _, _, _, request map[string]any) { delete(request, "mapping") },
		"wrong endpoint": func(_ *testing.T, _, _, _, request map[string]any) {
			object(request["mapping"])["target_domain_address"] = "time.domain.real"
		},
		"wrong domain": func(_ *testing.T, _, _, _, request map[string]any) {
			object(request["clock"])["time_domain_address"] = "time.domain.real"
		},
		"monotonic source": func(_ *testing.T, _, _, _, request map[string]any) {
			object(request[fieldSourceDomain])["kind"], object(request[fieldSourceDomain])["epoch"] = "monotonic", "scenario_start"
		},
		"runtime authority": func(_ *testing.T, _, _, payload, request map[string]any) {
			object(request["clock"])["authority_kind"] = "runtime"
			delete(request, "mapping")
			delete(request, fieldSourceDomain)
			clockAuthored(payload)[fieldGuestWallClock] = map[string]any{"clock_ref": "guest"}
		},
		"mapped system authority": func(_ *testing.T, _, _, _, request map[string]any) {
			object(request["clock"])["authority_kind"] = "system"
		},
		"identity offset": func(_ *testing.T, _, _, _, request map[string]any) {
			object(request["mapping"])["mapping_kind"] = "identity"
		},
		"offset outside portable range": func(_ *testing.T, _, _, _, request map[string]any) {
			object(request["mapping"])["offset_ticks"] = json.Number("9007199254740992")
		},
		"token offset": func(_ *testing.T, _, _, _, request map[string]any) {
			object(request["mapping"])["offset_ticks"] = "${guest_offset}"
		},
		"other authored clock": func(_ *testing.T, _, _, payload, _ map[string]any) {
			object(clockAuthored(payload)[fieldGuestWallClock])["clock_ref"] = "other"
		},
		"other authored mapping": func(_ *testing.T, _, _, payload, _ map[string]any) {
			object(clockAuthored(payload)[fieldGuestWallClock])["mapping_ref"] = "other"
		},
		"missing authored mapping": func(_ *testing.T, _, _, payload, _ map[string]any) {
			delete(object(clockAuthored(payload)[fieldGuestWallClock]), "mapping_ref")
		},
		"network operation": func(_ *testing.T, _, operation, _, _ map[string]any) {
			operation["resource_type"], operation["address"] = "network", "provision.network.workstation"
		},
		"noncanonical clock address": func(_ *testing.T, _, _, _, request map[string]any) {
			object(request["clock"])["address"] = "time.domain.clock"
			object(request["progression_policy"])["clock_address"] = "time.domain.clock"
		},
		"noncanonical policy address": func(_ *testing.T, _, _, _, request map[string]any) {
			object(request["progression_policy"])["address"] = "time.clock.policy"
		},
		"foreign policy": func(_ *testing.T, _, _, _, request map[string]any) {
			object(request["progression_policy"])["clock_address"] = "time.clock.other"
		},
		"inconsistent request": func(t *testing.T, plan, _, _, _ map[string]any) {
			t.Helper()
			_, peer := clockPeer(t, plan)
			object(peer["mapping"])["offset_ticks"] = json.Number("45")
		},
		"inconsistent declaration": func(t *testing.T, plan, _, _, _ map[string]any) {
			t.Helper()
			payload, peer := clockPeer(t, plan)
			object(clockAuthored(payload)[fieldGuestWallClock])["clock_ref"] = "peer"
			object(peer["clock"])["address"] = "time.clock.peer"
			object(peer["progression_policy"])["address"] = "time.policy.peer"
			object(peer["progression_policy"])["clock_address"] = "time.clock.peer"
			object(peer["mapping"])["offset_ticks"] = json.Number("45")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			plan, operation, payload, request := clockPlan(t)
			plan["realization_authority"] = []any{}
			if err := clockVerdict(t, plan); err != nil {
				t.Fatalf("the undamaged plan is refused: %v", err)
			}
			damage(t, plan, operation, payload, request)
			if clockVerdict(t, plan) == nil {
				t.Fatal("a forged clock request is admitted")
			}
		})
	}
}

func TestClockOwnerRefusesWithoutTheSchema(t *testing.T) {
	t.Parallel()
	owner := boundTestOwner(t)
	for name, damage := range map[string]func(operation, payload, request map[string]any){
		"unchanged":     nil,
		"foreign clock": func(_, _, request map[string]any) { object(request["clock"])["address"] = "time.clock.other" },
		"foreign source": func(_, _, request map[string]any) {
			object(request["mapping"])["source_domain_address"] = "time.domain.x"
		},
		"null request":    func(_, payload, _ map[string]any) { payload[fieldGuestWallClock] = nil },
		"foreign carrier": func(operation, _, _ map[string]any) { operation["resource_type"] = "content-placement" },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			plan, operation, payload, request := clockPlan(t)
			if damage != nil {
				damage(operation, payload, request)
			}
			if err := owner.guestClockOperations(array(plan["operations"])); (err == nil) != (damage == nil) {
				t.Fatal("the clock owner gave the wrong verdict", err)
			}
		})
	}
}

func TestClockWire(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(t *testing.T, plan, operation, payload, request map[string]any){
		"mapped": func(*testing.T, map[string]any, map[string]any, map[string]any, map[string]any) {},
		"shared by two nodes": func(t *testing.T, plan, _, _, _ map[string]any) {
			t.Helper()
			_, peer := clockPeer(t, plan)
			// An omitted default is the same declaration.
			delete(object(peer["clock"]), "supports_pause")
		},
		"portable boundary": func(_ *testing.T, _, _, _, request map[string]any) {
			object(request["mapping"])["offset_ticks"] = json.Number("-9007199254740991")
		},
		"unmapped system authority": func(_ *testing.T, _, _, payload, request map[string]any) {
			object(request["clock"])["authority_kind"] = "system"
			delete(request, "mapping")
			delete(request, fieldSourceDomain)
			delete(object(clockAuthored(payload)[fieldGuestWallClock]), "mapping_ref")
		},
		"unbound": func(_ *testing.T, _, _, payload, _ map[string]any) {
			delete(payload, fieldGuestWallClock)
			delete(clockAuthored(payload), fieldGuestWallClock)
		},
		"historical deletion": func(_ *testing.T, plan, operation, payload, _ map[string]any) {
			operation["action"] = "delete"
			payload[fieldGuestWallClock] = nil
			plan["realization_authority"], plan["realization_constraints"] = []any{}, []any{}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			plan, operation, payload, request := clockPlan(t)
			change(t, plan, operation, payload, request)
			if err := clockVerdict(t, plan); err != nil {
				t.Fatalf("a valid clock request is refused: %v", err)
			}
		})
	}
}

func TestClockMaterialization(t *testing.T) {
	t.Parallel()
	_, operation, payload, _ := clockPlan(t)
	provisioner := map[string]any{"supported_node_types": []any{"compute"}, "supports_acls": true}
	if materializationNodeCapabilities(operation, provisioner) == nil {
		t.Fatal("an unsupported provisioner materialized a bound node")
	}
	provisioner[fieldSupportsGuestWallClock] = true
	if err := materializationNodeCapabilities(operation, provisioner); err != nil {
		t.Fatalf("a supported authored node is refused: %v", err)
	}
	node := map[string]any{"type": "compute"}
	if materializationNodeIdentity(operation, node) == nil {
		t.Fatal("a provider addition granted a clock")
	}
	delete(payload, fieldGuestWallClock)
	if materializationNodeIdentity(operation, node) == nil {
		t.Fatal("a provider addition granted an authored reference")
	}
	delete(clockAuthored(payload), fieldGuestWallClock)
	if err := materializationNodeIdentity(operation, node); err != nil {
		t.Fatalf("an unbound addition is refused: %v", err)
	}

	bound := map[string]any{"clock_ref": "guest"}
	for name, test := range map[string]struct {
		original, current map[string]any
		admitted          bool
	}{
		"unchanged":           {map[string]any{fieldGuestWallClock: bound}, map[string]any{fieldGuestWallClock: bound}, true},
		"reported descendant": {map[string]any{}, map[string]any{fieldGuestWallClock: bound}, false},
		"changed request":     {map[string]any{fieldGuestWallClock: bound}, map[string]any{fieldGuestWallClock: map[string]any{"clock_ref": "other"}}, false},
		"removed request":     {map[string]any{fieldGuestWallClock: bound}, map[string]any{}, false},
		"other descendant":    {map[string]any{}, map[string]any{"description": "observed"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			original := map[string]any{"nodes": map[string]any{"a": test.original}}
			current := map[string]any{"nodes": map[string]any{"a": test.current}}
			difference := materializationDiff{remaining: 1000}
			if err := difference.walk(materializationOperand{value: original, present: true}, materializationOperand{value: current, present: true}); err != nil {
				t.Fatal(err)
			}
			current["materialization_provenance"] = map[string]any{"origins": difference.origins}
			err := materializationOrigins(&materializationCompiled{full: original}, &materializationCompiled{full: current})
			if (err == nil) != test.admitted {
				t.Fatal("the reported clock change has the wrong verdict", err)
			}
		})
	}
}

func TestClockManifestOmitsAnAbsentGrant(t *testing.T) {
	t.Parallel()
	var cases []struct {
		Manifest map[string]any `json:"manifest"`
	}
	readFullReferenceJSON(t, "testdata/processor/backend-manifest-normalization.json", &cases)
	owner := boundTestOwner(t)
	project := func(support any) ([]byte, error) {
		provisioner := object(at(cases[0].Manifest, "capabilities", "provisioner"))
		delete(provisioner, fieldSupportsGuestWallClock)
		if support != nil {
			provisioner[fieldSupportsGuestWallClock] = support
		}
		var manifest binding.BackendManifestV2
		if err := json.Unmarshal(projectionTestJSON(t, cases[0].Manifest), &manifest); err != nil {
			return nil, err
		}
		normalized, err := NormalizeBackendManifest(owner, manifest)
		return projectionTestJSON(t, normalized), err
	}
	absent, err := project(nil)
	if err != nil {
		t.Fatal(err)
	}
	disabled, err := project(false)
	if err != nil || !slices.Equal(absent, disabled) {
		t.Fatal("a false grant changes the published manifest", err)
	}
	enabled, err := project(true)
	if err != nil || slices.Equal(absent, enabled) {
		t.Fatal("a true grant is not published", err)
	}
	if _, err := project("true"); err == nil {
		t.Fatal("a string grant is admitted")
	}
}

// TestGuestClockHasNoSmallerSizeLimit gives a plan above 1 MiB that the reference
// accepts. Each description repeats one valid text.
func TestGuestClockHasNoSmallerSizeLimit(t *testing.T) {
	plan, operation, _, _ := clockPlan(t)
	if len(operation) == 0 {
		t.Fatal("the plan has no operation")
	}
	if count := lengthenDescriptions(plan, strings.Repeat("d", 220_000)); count != 7 {
		t.Fatalf("changed %d descriptions", count)
	}
	if err := clockVerdict(t, plan); err != nil {
		t.Fatal(err)
	}
}

func lengthenDescriptions(value any, text string) int {
	count := 0
	switch current := value.(type) {
	case []any:
		for _, item := range current {
			count += lengthenDescriptions(item, text)
		}
	case map[string]any:
		for name, item := range current {
			if _, isText := item.(string); isText && name == "description" {
				current[name] = text
				count++
				continue
			}
			count += lengthenDescriptions(item, text)
		}
	}
	return count
}
