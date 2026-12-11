package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestRunLatencyReadsInput(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if status := run([]string{"latency"}, strings.NewReader(`[{"run":{},"jobs":[]}]`), &stdout, &stderr); status != 0 {
		t.Fatalf("run returned %d: %s", status, &stderr)
	}
	var report struct {
		Runs int `json:"runs"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.Runs != 1 || stderr.Len() != 0 {
		t.Fatalf("reported %d runs with diagnostics %q", report.Runs, stderr.String())
	}
}

func TestRunReportsUnknownLane(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if status := run([]string{"unknown"}, strings.NewReader(""), &stdout, &stderr); status != 2 {
		t.Errorf("run returned %d, want 2", status)
	}
	if stdout.Len() != 0 || !strings.Contains(stderr.String(), "unknown verification lane") {
		t.Errorf("unexpected stdout %q and stderr %q", stdout.String(), stderr.String())
	}
}
