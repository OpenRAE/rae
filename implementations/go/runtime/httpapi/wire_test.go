package httpapi

import (
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

func TestWireResultsKeepThePublishedLowercaseFields(t *testing.T) {
	for _, value := range []any{
		control.ParticipantCancellationStatus{ControlOperationID: "operation", OccurrenceRef: "control:occurrence", ControlDisposition: "accepted"},
		&control.InjectCaptureResult{SchemaVersion: "inject-capture-result/v1", Status: "failed"},
	} {
		checkWireValue(t, value)
	}
}

func checkWireValue(t *testing.T, value any) {
	t.Helper()
	raw, err := json.Marshal(wireResponse(value))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err = json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if _, ok := doc["ControlOperationID"]; ok {
		t.Fatal("Go field names entered the HTTP contract")
	}
	if _, ok := doc["SchemaVersion"]; ok {
		t.Fatal("Go field names entered the HTTP contract")
	}
	if status, ok := value.(control.ParticipantCancellationStatus); ok {
		if doc["control_operation_id"] != status.ControlOperationID || doc["evidence_refs"] == nil {
			t.Fatalf("cancellation body=%s", raw)
		}
	} else if doc["schema_version"] != "inject-capture-result/v1" || doc["status"] != "failed" {
		t.Fatalf("capture body=%s", raw)
	}
}

func TestRefusalsKeepTheirRouteSpecificPublicLabels(t *testing.T) {
	for _, row := range []struct {
		path, family string
		status       int
		detail       string
	}{
		{"/operations/provisioning", "plan", 403, "forbidden"},
		{"/operations/example", "operation", 404, "operation not found"},
		{"/operations/example/resolution", "resolution", 404, "indeterminate operation not found"},
		{"/operations/example/resolution", "resolution", 409, "indeterminate resolution conflict"},
		{"/runtime/progress", "runtime", 503, "runtime execution unavailable"},
		{"/operations/example/inject-result", "inject", 404, "inject record not found"},
		{"/participant-executions/example", "inject", 404, "participant execution not found"},
		{"/participants/participant.example/status", "participant", 404, "participant not found"},
		{"/participants/participant.example/episodes/a/history", "participant", 404, "participant episode not found"},
		{"/participants/participant.example/episodes/terminate", "participant", 400, "invalid terminal_reason"},
		{"/runtime/progress", "runtime", 404, "runtime execution not found"},
		{"/runtime/progress", "runtime", 409, "runtime execution conflict"},
		{"/operations/example/controls", "supervision", 409, "operation supervision conflict"},
		{"/operations/example/controls", "supervision", 503, "operation supervision unavailable"},
		{"/injects/deliver", "inject", 403, "delivery forbidden"},
		{"/unclassified", "", 400, "invalid request"},
		{"/unclassified", "", 404, "not found"},
		{"/unclassified", "", 409, "operation conflict"},
		{"/unclassified", "", 413, "request too large"},
		{"/unclassified", "", 422, "request validation failed"},
	} {
		got := responseDetail(route{path: row.path, family: row.family}, row.status)
		if got != row.detail {
			t.Fatalf("%s status %d: detail=%q, want %q", row.path, row.status, got, row.detail)
		}
	}
}
