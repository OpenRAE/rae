package runtime

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
)

// The wire form matches the Python TypeAdapter(ParticipantActionAdmissionRequest)
// dump of the same request, and the reader applies __post_init__ checks.
func TestParticipantActionWireMatchesThePublishedForm(t *testing.T) {
	raw, err := os.ReadFile("../../runtime/provider/testdata/delivery-records.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Admission json.RawMessage `json:"admission"`
	}
	if err = json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	request, err := UnmarshalParticipantAction(fixture.Admission)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := MarshalParticipantAction(request)
	if err != nil {
		t.Fatal(err)
	}
	want, wantErr := canonjson.JCS(fixture.Admission)
	got, gotErr := canonjson.JCS(encoded)
	if wantErr != nil || gotErr != nil || string(want) != string(got) {
		t.Fatalf("wire form differs:\n%s\n%s", want, got)
	}
	checkTemporalWire(t)
	checkWireDefaultsAndRefusals(t, fixture.Admission)
}

// checkWireDefaultsAndRefusals reads a minimal form with defaults and
// refuses each invalid mutation of the published form.
func checkWireDefaultsAndRefusals(t *testing.T, admission json.RawMessage) {
	t.Helper()
	var document map[string]any
	if err := json.Unmarshal(admission, &document); err != nil {
		t.Fatal(err)
	}
	minimal := map[string]any{}
	for _, key := range participantWireKeys()[:6] {
		minimal[key] = document[key]
	}
	compact, err := json.Marshal(minimal)
	if err != nil {
		t.Fatal(err)
	}
	if defaulted, defaultErr := UnmarshalParticipantAction(compact); defaultErr != nil || defaulted.Input().StateTransitionKind != defaultTransitionKind {
		t.Fatalf("defaults were not applied: %v", defaultErr)
	}
	selection, _ := document["implementation_selection"].(map[string]any)
	policy, _ := selection["exposure_policy"].(map[string]any)
	refs, _ := policy["withheld_refs"].([]any)
	if len(refs) == 0 {
		t.Fatal("fixture lost its withheld reference")
	}
	withheld := refs[0]
	for name, change := range map[string]func(map[string]any){
		"unknown member":    func(value map[string]any) { value["extra"] = true },
		"missing selection": func(value map[string]any) { delete(value, "implementation_selection") },
		"withheld evidence": func(value map[string]any) { value["evidence_refs"] = []any{withheld} },
		"foreign selection": func(value map[string]any) {
			value["participant_address"] = "participant.behavior.blue-agent"
		},
		"scope without generation": func(value map[string]any) { value["execution_generation"] = nil },
		"bad boundary":             func(value map[string]any) { value["observation_boundary_address"] = "boundary" },
	} {
		var value map[string]any
		if err := json.Unmarshal(admission, &value); err != nil {
			t.Fatal(err)
		}
		change(value)
		mutated, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = UnmarshalParticipantAction(mutated); err == nil {
			t.Fatalf("%s was admitted", name)
		}
	}
}

// checkTemporalWire compares requests with shared-time contexts and proofs
// with the Python dump that testdata/participant-action-wire.json holds.
func checkTemporalWire(t *testing.T) {
	t.Helper()
	raw, err := os.ReadFile("testdata/participant-action-wire.json")
	if err != nil {
		t.Fatal(err)
	}
	var samples map[string]json.RawMessage
	if err = json.Unmarshal(raw, &samples); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"contexted", "proven"} {
		request, err := UnmarshalParticipantAction(samples[name])
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		encoded, err := MarshalParticipantAction(request)
		if err != nil {
			t.Fatal(err)
		}
		want, wantErr := canonjson.JCS(samples[name])
		got, gotErr := canonjson.JCS(encoded)
		if wantErr != nil || gotErr != nil || string(want) != string(got) {
			t.Fatalf("%s wire form differs:\n%s\n%s", name, want, got)
		}
	}
}
