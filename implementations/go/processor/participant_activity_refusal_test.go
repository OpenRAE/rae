package processor_test

import (
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/processor"
)

func activityControl(edit func(control, binding, entropy map[string]any)) map[string]any {
	entropy := map[string]any{"kind": "public-seed", "encoding": "hex-fixed-width", "value": "4242424242424242424242424242424242424242424242424242424242424242"}
	binding := map[string]any{
		"profile_ref": map[string]any{"ref_kind": "profile", "ref_id": "blake3-xof-participant-v1", "ref_version": "1", "ref_digest": nil, "ref_path": nil},
		"namespace":   "green-activity", "root_entropy": entropy,
	}
	control := map[string]any{"control_id": "green-activity-policy", "role": "agent-policy", "value": nil, "description": nil, "executable_binding": binding}
	edit(control, binding, entropy)
	return control
}

// Each control that the stochastic schema admits but that has no participant
// stream is refused before a draw.
func TestParticipantActivityIntegerRefusesAControlWithoutAParticipantStream(t *testing.T) {
	owner, err := admission.New()
	if err != nil {
		t.Fatal(err)
	}
	limits := ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}
	const policy, participant = "participant.autonomous-execution.green", "participant.behavior.green-agent"
	admitted := 0
	for name, edit := range map[string]func(control, binding, entropy map[string]any){
		"another role":    func(control, _, _ map[string]any) { control["role"] = "inject" },
		"another profile": func(_, binding, _ map[string]any) { asMap(binding["profile_ref"])["ref_id"] = "blake3-xof-other-v1" },
		"a secret seed":   func(_, _, entropy map[string]any) { entropy["kind"] = "secret-ref" },
		"a short seed":    func(_, _, entropy map[string]any) { entropy["value"] = "42" },
	} {
		control, admitErr := admission.AdmitFragment(owner, admission.StochasticControl, activityControl(edit), limits)
		if admitErr != nil {
			continue
		}
		admitted++
		if _, err = processor.ParticipantActivityInteger(control, processor.ParticipantActivityDraw{PolicyAddress: policy, ParticipantAddress: participant, Coordinate: 1}, "0", "9"); err == nil {
			t.Fatalf("%s: a draw was made", name)
		}
	}
	if admitted == 0 {
		t.Fatal("no refused control passed the stochastic schema")
	}
	control, err := admission.AdmitFragment(owner, admission.StochasticControl, activityControl(func(_, _, _ map[string]any) {}), limits)
	if err != nil {
		t.Fatal(err)
	}
	for _, bounds := range [][2]json.Number{{"x", "9"}, {"0", "09"}} {
		if _, err = processor.ParticipantActivityInteger(control, processor.ParticipantActivityDraw{PolicyAddress: policy, ParticipantAddress: participant, Coordinate: 1}, bounds[0], bounds[1]); err == nil {
			t.Fatalf("bounds %v were admitted", bounds)
		}
	}
	if _, err = processor.ParticipantActivityInteger(control, processor.ParticipantActivityDraw{PolicyAddress: "policy.other", ParticipantAddress: participant, Coordinate: 1}, "0", "9"); err == nil {
		t.Fatal("a policy outside the autonomous execution section was admitted")
	}
}

func asMap(value any) map[string]any {
	mapping, _ := value.(map[string]any)
	return mapping
}
