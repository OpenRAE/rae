package processor_test

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/processor"
)

func TestParticipantActivityIntegerMatchesReferenceCoordinates(t *testing.T) {
	raw, err := os.ReadFile("testdata/participant-activity-draws.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference struct {
		Control     map[string]any `json:"control"`
		Policy      string         `json:"policy"`
		Participant string         `json:"participant"`
		Draws       []struct {
			Segment    int64  `json:"segment"`
			Occurrence int64  `json:"occurrence"`
			Coordinate int64  `json:"coordinate"`
			Minimum    string `json:"minimum"`
			Maximum    string `json:"maximum"`
			Expected   string `json:"expected"`
		} `json:"draws"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err = decoder.Decode(&reference); err != nil {
		t.Fatal(err)
	}
	owner, err := admission.New()
	if err != nil {
		t.Fatal(err)
	}
	limits := ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}
	control, err := admission.AdmitFragment(owner, admission.StochasticControl, reference.Control, limits)
	if err != nil {
		t.Fatal(err)
	}
	for i, draw := range slices.Backward(reference.Draws) {
		got, drawErr := processor.ParticipantActivityInteger(control, processor.ParticipantActivityDraw{PolicyAddress: reference.Policy, ParticipantAddress: reference.Participant, Segment: draw.Segment, Occurrence: draw.Occurrence, Coordinate: draw.Coordinate}, json.Number(draw.Minimum), json.Number(draw.Maximum))
		if drawErr != nil || string(got) != draw.Expected {
			t.Fatalf("draw %d=%s,%v, want %s", i, got, drawErr, draw.Expected)
		}
	}
	for _, row := range []struct {
		Segment, Occurrence, Coordinate int64
		Minimum, Maximum                json.Number
	}{{-1, 0, 0, "0", "1"}, {0, -1, 0, "0", "1"}, {0, 0, -1, "0", "1"}, {0, 0, 0, "2", "1"}, {0, 0, 0, "0", "1.5"}} {
		if _, err = processor.ParticipantActivityInteger(control, processor.ParticipantActivityDraw{PolicyAddress: reference.Policy, ParticipantAddress: reference.Participant, Segment: row.Segment, Occurrence: row.Occurrence, Coordinate: row.Coordinate}, row.Minimum, row.Maximum); err == nil {
			t.Fatal("invalid draw admitted")
		}
	}
}
