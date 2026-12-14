package conformance

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/conformance/realization"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

const privateDiagnosticSentinel = "synthetic-private-diagnostic-value"

func privateDiagnostic() diagnostic.Diagnostic {
	return diagnostic.Diagnostic{Code: privateDiagnosticSentinel, Domain: privateDiagnosticSentinel, Address: "/" + privateDiagnosticSentinel, Message: privateDiagnosticSentinel, Severity: "warning", Source: privateDiagnosticSentinel, Stage: privateDiagnosticSentinel, Pointer: "/" + privateDiagnosticSentinel, OriginalPointer: "/" + privateDiagnosticSentinel, Range: &diagnostic.Range{StartLine: 71}}
}
func TestRealizationForeignDiagnosticsAreValueFreeInBothReportEncodings(t *testing.T) {
	evidence := realization.Evidence{PortableBefore: "portable", PortableAfter: "portable", NativeBefore: "native", NativeAfter: "native", CleanupVerified: true, Diagnostics: []diagnostic.Diagnostic{privateDiagnostic()}}
	result := realizationMeasuredCase("negative", realizationContext{}, realization.Request{ProbeKind: "negative", Negative: true}, evidence)
	checkDiagnosticReportPrivacy(t, result)
}
func checkDiagnosticReportPrivacy(t *testing.T, result portable.Case) {
	t.Helper()
	for _, finding := range result.Diagnostics {
		fields := []string{finding.Code, finding.Domain, finding.Address, finding.Message, finding.Stage, finding.Source, finding.Pointer, finding.OriginalPointer}
		if strings.Contains(strings.Join(fields, " "), privateDiagnosticSentinel) || finding.Range != nil {
			t.Fatal("private diagnostic reached the case")
		}
	}
	checker, err := portable.NewChecker("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	report := portable.Report{Profile: profileProvisioningOnly, Passed: result.Passed, Cases: []portable.Case{result}}
	report.Claim = portable.BoundedClaim(report.Profile, report.Cases, portable.ClaimScope{Left: "backend-target:stub"})
	encoded, err := checker.EncodeReport(report)
	if err != nil {
		t.Fatal(err)
	}
	text, err := checker.EncodeText(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), privateDiagnosticSentinel) || strings.Contains(text, privateDiagnosticSentinel) {
		t.Fatal("private diagnostic reached encoded report")
	}
}

type warningTemporalClock struct {
	temporalReferenceClock

	calls int
}

func (c *warningTemporalClock) Advance(_ context.Context, clock string, tick, step int64, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	c.calls++
	raw, _ := snapshot.TimeModelState.Value()
	state := document(raw)
	clocks := mapValue(state, "clocks")
	current := mapValue(clocks, clock)
	coordinate := mapValue(current, "coordinate")
	next := map[string]any{"segment": coordinate["segment"], "tick": stringNumber(coordinate["tick"]) + tick, "microstep": step}
	history := listValue(current, "history")
	event := map[string]any{"sequence": len(history), "kind": "advance", "previous": coordinate, "resulting": next, "resulting_state": "running"}
	current["history"], current["sequence"], current["coordinate"] = append(history, event), len(history), next
	encoded, err := json.Marshal(state)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	if err = snapshot.TimeModelState.UnmarshalJSON(encoded); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot, Diagnostics: []diagnostic.Diagnostic{privateDiagnostic()}}, nil
}
func TestTemporalSuccessfulWarningIsValueFreeInStatusAndReports(t *testing.T) {
	reference := temporalReferences(t)[0]
	target, request, _ := temporalLiveFixture(t, reference)
	clock := new(warningTemporalClock)
	clock.initial = reference.Initial
	target.Components.Time = clock
	request.Advances = []ClockAdvance{{Clock: "time.clock.scenario-clock", Ticks: 1}}
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	result, err := runner.CheckTemporal(t.Context(), target, request)
	if err != nil {
		t.Fatal(err)
	}
	if clock.calls != 1 || !result.Passed || len(result.Diagnostics) == 0 {
		t.Fatal("successful temporal warning was not exercised")
	}
	capture, ok := request.Runtime.Store.(*temporalStoreCapture)
	if !ok {
		t.Fatal("store capture missing")
	}
	found := false
	for _, record := range capture.records {
		raw := record.JSON()
		if strings.Contains(string(raw), privateDiagnosticSentinel) {
			t.Fatal("private diagnostic retained in durable operation")
		}
		if strings.Contains(string(raw), "extension.diagnostic") {
			found = true
		}
	}
	if !found {
		t.Fatal("safe temporal diagnostic was not retained")
	}
	checkDiagnosticReportPrivacy(t, result)
}
