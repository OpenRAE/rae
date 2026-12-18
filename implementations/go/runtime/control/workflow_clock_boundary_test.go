package control

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestWorkflowDeadlineRejectsMalformedContracts(t *testing.T) {
	for _, entry := range []map[string]any{
		{}, {keyPayload: "invalid"}, {keyPayload: map[string]any{"execution_contract": "invalid"}},
		{keyPayload: map[string]any{"execution_contract": map[string]any{"timeout_seconds": "1"}}},
		{keyPayload: map[string]any{"execution_contract": map[string]any{"timeout_seconds": json.Number("0")}}},
		{keyPayload: map[string]any{"execution_contract": map[string]any{"timeout_seconds": json.Number("1.5")}}},
	} {
		if _, err := workflowTimeout(entry); err == nil {
			t.Fatalf("malformed workflow contract supplied a deadline: %+v", entry)
		}
	}
	for _, entry := range []map[string]any{
		{keyPayload: map[string]any{}},
		{keyPayload: map[string]any{"execution_contract": map[string]any{}}},
	} {
		if timeout, err := workflowTimeout(entry); err != nil || timeout != nil {
			t.Fatalf("absent deadline: %v, %v", timeout, err)
		}
	}
}

func TestWorkflowElapsedTimeChecksClockOrderAndFractions(t *testing.T) {
	started := "2026-01-01T00:00:00.500000Z"
	for _, row := range []struct {
		start, update, now string
		want               int64
		invalid            bool
	}{
		{started, started, "2026-01-01T00:00:01.400000Z", 0, false},
		{started, started, "2026-01-01T00:00:01.500000Z", 1, false},
		{"invalid", started, "2026-01-01T00:00:02Z", 0, true},
		{started, "invalid", "2026-01-01T00:00:02Z", 0, true},
		{started, "2026-01-01T00:00:00Z", "2026-01-01T00:00:02Z", 0, true},
		{started, "2026-01-01T00:00:02Z", "2026-01-01T00:00:01Z", 0, true},
	} {
		current, err := time.Parse(time.RFC3339Nano, row.now)
		if err != nil {
			t.Fatal(err)
		}
		got, err := workflowElapsedSeconds(map[string]any{"started_at": row.start, "updated_at": row.update}, current)
		if (err != nil) != row.invalid || !row.invalid && got != row.want {
			t.Fatalf("clock %q/%q/%q: elapsed=%d error=%v", row.start, row.update, row.now, got, err)
		}
	}
}

func TestWorkflowTimeoutSkipsUnrelatedAndUnstartedEntries(t *testing.T) {
	current := time.Date(2026, 1, 1, 0, 0, 1, 0, time.UTC)
	for _, entry := range []any{
		map[string]any{"domain": provisioningDomain, "resource_type": "compute"},
		map[string]any{"domain": orchestrationDomain, "resource_type": workflowKind, keyPayload: map[string]any{"execution_contract": map[string]any{"timeout_seconds": 1}}},
	} {
		state, _, err := expiredWorkflow(binding.RuntimeSnapshotV1{}, "workflows.flow", entry, current)
		if err != nil || state != nil {
			t.Fatalf("unstarted or unrelated workflow was timed out: %v, %v", state, err)
		}
	}
	if _, _, err := expiredWorkflow(binding.RuntimeSnapshotV1{}, "workflows.flow", make(chan int), current); err == nil {
		t.Fatal("an unencodable retained entry acquired a deadline")
	}
}
