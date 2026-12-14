package runtime

import (
	"encoding/json"
	"os"
	"testing"
)

func publishedAdmission(t *testing.T) map[string]any {
	t.Helper()
	raw, err := os.ReadFile("../../runtime/provider/testdata/delivery-records.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Admission map[string]any `json:"admission"`
	}
	if err = json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	return fixture.Admission
}

func TestParticipantActionWireRefusesEachMemberOfTheWrongForm(t *testing.T) {
	for name, change := range map[string]func(map[string]any){
		"address not text":          func(value map[string]any) { value["participant_address"] = 7 },
		"null manifest":             func(value map[string]any) { value["implementation_manifest"] = nil },
		"manifest not an object":    func(value map[string]any) { value["implementation_manifest"] = "manifest" },
		"selection not an object":   func(value map[string]any) { value["implementation_selection"] = "selection" },
		"text list not a list":      func(value map[string]any) { value["visible_refs"] = "ref" },
		"text list item not text":   func(value map[string]any) { value["disclosed_refs"] = []any{7} },
		"fragment list not a list":  func(value map[string]any) { value["temporal_contexts"] = "context" },
		"fragment list bad item":    func(value map[string]any) { value["temporal_evidence"] = []any{"proof"} },
		"measurement bad item":      func(value map[string]any) { value["resource_measurement_requirements"] = []any{map[string]any{}} },
		"result not a result":       func(value map[string]any) { value["action_result"] = map[string]any{"status": "unknown"} },
		"selection not validated":   func(value map[string]any) { value["validated_selection"] = map[string]any{} },
		"transition kind not text":  func(value map[string]any) { value["state_transition_kind"] = true },
		"terminal flag not boolean": func(value map[string]any) { value["requires_terminal_outcome"] = "yes" },
		"digest not text":           func(value map[string]any) { value["post_state_digest"] = 7 },
		"scope not text":            func(value map[string]any) { value["execution_scope_ref"] = []any{} },
		"generation not a number":   func(value map[string]any) { value["execution_generation"] = "0" },
		"generation not an integer": func(value map[string]any) { value["execution_generation"] = 1.5 },
		"not an object":             nil,
	} {
		raw := []byte("[]")
		if change != nil {
			value := publishedAdmission(t)
			change(value)
			var err error
			if raw, err = json.Marshal(value); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := UnmarshalParticipantAction(raw); err == nil {
			t.Fatalf("%s was admitted", name)
		}
	}
}

func TestParticipantActionWireKeepsEachOptionalMember(t *testing.T) {
	raw, err := os.ReadFile("testdata/participant-action-wire.json")
	if err != nil {
		t.Fatal(err)
	}
	var samples map[string]json.RawMessage
	if err = json.Unmarshal(raw, &samples); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"contexted", "proven"} {
		var sample map[string]any
		if err = json.Unmarshal(samples[name], &sample); err != nil {
			t.Fatal(err)
		}
		sample["post_state_digest"] = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
		encoded, err := json.Marshal(sample)
		if err != nil {
			t.Fatal(err)
		}
		request, err := UnmarshalParticipantAction(encoded)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		again, err := MarshalParticipantAction(request)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var document map[string]any
		if err = json.Unmarshal(again, &document); err != nil || document["post_state_digest"] != sample["post_state_digest"] {
			t.Fatalf("%s: the post-state digest was not kept", name)
		}
	}
}
