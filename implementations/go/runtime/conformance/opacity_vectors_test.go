package conformance

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"testing"
)

type opacityOperationReference struct {
	Records  []map[string]any `json:"records"`
	Calls    []string         `json:"backend_calls"`
	Accepted *bool            `json:"receipt_accepted"`
	ID       string           `json:"operation_id"`
	State    string           `json:"terminal_state"`
	Codes    []string         `json:"diagnostic_codes"`
	Result   string           `json:"result"`
}

func (r *opacityOperationReference) facts() *operationFacts {
	if r == nil {
		return nil
	}
	return &operationFacts{records: r.Records, calls: r.Calls, accepted: r.Accepted, id: r.ID, state: r.State, diagnosticCodes: r.Codes, result: r.Result}
}

type opacityProjectionReference struct {
	Measurement struct {
		Point   string                     `json:"point_ref"`
		Ingress *opacityOperationReference `json:"ingress"`
		Replay  *opacityOperationReference `json:"replay"`
		Egress  *opacityOperationReference `json:"egress"`
		Before  *string                    `json:"readback_before"`
		After   *string                    `json:"readback_after"`
	} `json:"measurement"`
	Expected map[string]any `json:"expected"`
}

func readOpacityReference(t *testing.T) (map[string]any, []opacityProjectionReference) {
	t.Helper()
	file, err := os.Open("testdata/opacity-vectors.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	compressed, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := compressed.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	var reference struct {
		Normal      map[string]any               `json:"normal"`
		Projections []opacityProjectionReference `json:"projections"`
	}
	decoder := json.NewDecoder(compressed)
	decoder.UseNumber()
	if err = decoder.Decode(&reference); err != nil {
		t.Fatal(err)
	}
	return reference.Normal, reference.Projections
}
func TestOpacityProjectionMatchesIndependentPython(t *testing.T) {
	normal, vectors := readOpacityReference(t)
	if !equalValue(opacityObservation(opacityNormal()), normal) || len(vectors) < 5 {
		t.Fatal("independent closed transcript is incomplete or differs")
	}
	for i, vector := range vectors {
		source := vector.Measurement
		measured := pointMeasurement{point: source.Point, ingress: source.Ingress.facts(), replay: source.Replay.facts(), egress: source.Egress.facts()}
		if source.Before != nil {
			measured.before = &OpacityReadback{SourceRef: "reference", StateDigest: *source.Before}
		}
		if source.After != nil {
			measured.after = &OpacityReadback{SourceRef: "reference", StateDigest: *source.After}
		}
		if got := projectOpacity(measured); !equalValue(got, vector.Expected) {
			t.Errorf("projection %d differs: got:%+v expected:%+v", i, got, vector.Expected)
		}
	}
}
func referenceOpacityObservation(t *testing.T) OpacityObservation {
	t.Helper()
	normal, _ := readOpacityReference(t)
	payload, _ := normal["payload_released"].(bool)
	return OpacityObservation{Decision: stringValue(normal, "decision"), Failure: stringValue(normal, "failure"), ActionAvailability: stringValue(normal, "action_availability"), Delivery: stringValue(normal, "delivery"), Omission: stringValue(normal, "omission"), Retry: stringValue(normal, "retry"), LogicalTiming: stringValue(normal, "logical_timing"), LogicalOrder: stringValue(normal, "logical_order"), PolicyReleaseEffect: stringValue(normal, "policy_release_effect"), ExternalEffect: stringValue(normal, "external_effect"), PayloadReleased: payload}
}
