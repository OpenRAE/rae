package experiment

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestTrialRecordsDistinguishFailedPhasesFromUnobservedPhases(t *testing.T) {
	c := runtimeCoordinator(t, newRuntime(t, &testHost{}, &testJournal{}))
	source := recordSourceFixture(t, c, recordReferences(t).Cases[0])
	id := text(decisionMap(source.Attempts[0]), termExecutionAttemptID)
	source.Observations = nil
	source.PhaseStates = map[string]string{
		id + ":0":                       termFailed,
		id + ":destroy:one":             termCancelled,
		"different-attempt:destroy:two": termSucceeded,
	}
	attempt, err := assembleAttempt(source, decisionMap(source.Attempts[0]))
	if err != nil {
		t.Fatal(err)
	}
	for field, want := range map[string]string{
		"execution_status": termUnknown, "configuration_status": termFailed,
		termCaptureStatus: termUnobserved, "cleanup_status": termFailed,
	} {
		if got := text(attempt, field); got != want {
			t.Errorf("%s = %q, want %q", field, got, want)
		}
	}
	if attempt["cleanup_receipt"] != nil {
		t.Fatal("a failed cleanup without an observation acquired a receipt")
	}
}

func TestTrialRecordCompletesUnreportedMetricWithoutOverwritingReportedResult(t *testing.T) {
	var task binding.ExperimentTaskV1
	raw := []byte(`{"evaluation_protocol":{"metric_definitions":{"a":{"metric_id":"a"},"b":{"metric_id":"b"}}}}`)
	if err := json.Unmarshal(raw, &task); err != nil {
		t.Fatal(err)
	}
	report := json.RawMessage(`{"metric_id":"b","value_status":"reported","value":2}`)
	input := RunMetadata{ResultSummaries: map[string]json.RawMessage{"missing:a": report}}
	result, err := completeMetadata(input, task)
	if err != nil {
		t.Fatal(err)
	}
	var missing map[string]any
	if len(input.ResultSummaries) != 1 || len(result.ResultSummaries) != 2 ||
		!same(result.ResultSummaries["missing:a"], report) ||
		json.Unmarshal(result.ResultSummaries["missing:a:1"], &missing) != nil ||
		text(missing, "metric_id") != "a" || text(missing, "value_status") != "missing" {
		t.Fatal("missing metric replaced a measured result or changed the source", result.ResultSummaries)
	}
}

func TestTrialCancellationBeforeFirstAdvanceStartsNoAttempt(t *testing.T) {
	host := &testHost{}
	journal := &testJournal{}
	c := runtimeCoordinator(t, newRuntime(t, host, journal))
	priorEvents := len(host.events)
	if err := c.Cancel(t.Context(), c.options.Identity); err != nil {
		t.Fatal(err)
	}
	progress, err := c.Advance(t.Context(), c.options.Identity)
	if err != nil || progress.State != termCancelled || len(host.events) != priorEvents {
		t.Fatalf("cancelled experiment still reached its host: %+v, %v", progress, err)
	}
	for _, record := range journal.records {
		if record.SchemaVersion() == attemptSchema {
			t.Fatal("a cancelled experiment reserved an attempt")
		}
	}
}

func TestTrialAttemptReservationPreservesMicrosecondsAndRefusesTimestampOverflow(t *testing.T) {
	journal := &testJournal{}
	c := runtimeCoordinator(t, newRuntime(t, &testHost{}, journal))
	slot := c.slotSnapshot()[0]
	now := time.Date(2026, 11, 15, 10, 0, 0, 123456000, time.UTC)
	c.options.Clock = func() time.Time { return now }
	record, err := c.startAttempt(t.Context(), slot, 1)
	if err != nil {
		t.Fatal(err)
	}
	started := decisionMap(record)
	timeout := integer(at(slot.view, "entries", slot.entry.PlanEntryID, "execution_controls", "attempt_timeout_seconds"))
	layout := "2006-01-02T15:04:05.000000-07:00"
	if text(started, termStartedAt) != now.Format(layout) ||
		text(started, "deadline") != now.Add(time.Duration(timeout)*time.Second).Format(layout) {
		t.Fatal("attempt timestamp lost its deadline precision", started)
	}

	length := len(journal.records)
	now = time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
	if overflow, err := c.startAttempt(t.Context(), slot, 2); err == nil || overflow != nil || len(journal.records) != length {
		t.Fatal("unrepresentable deadline was reserved")
	}
}
