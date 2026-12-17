package processing

import (
	"context"
	"strings"
	"testing"
	"testing/fstest"
)

func TestBackendFixturesKeepCorpusDiagnosticsAndCancellation(t *testing.T) {
	report, err := CheckBackendFixtures(t.Context(), BackendFixturesRequest{Release: "1.2.3", Profile: "absent", Profiles: fstest.MapFS{}, Fixtures: fstest.MapFS{}})
	if err != nil || report.Passed || !strings.Contains(string(report.JSON), "conformance.profile-load-failed") {
		t.Fatalf("report=%s, error=%v", report.JSON, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := CheckBackendFixtures(ctx, BackendFixturesRequest{Release: "1.2.3"}); err == nil {
		t.Fatal("cancelled fixture suite ran")
	}
}
