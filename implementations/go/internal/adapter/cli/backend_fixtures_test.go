package cli

import (
	"strings"
	"testing"
)

func TestBackendFixtureLeafUsesTheProfileCorpusAndFormats(t *testing.T) {
	host := newWorkspace(t, map[string]string{"profiles/absent.json": "{}"})
	for _, format := range []string{"json", "text"} {
		got := run(t, host, []string{"conformance", "backend", "--profile", "absent", "--profiles-root", "profiles", "--format", format}, "")
		if got.code != 1 || !strings.Contains(got.stdout, "conformance.profile-load-failed") {
			t.Fatalf("%s report=%+v", format, got)
		}
	}
	got := run(t, host, []string{"conformance", "backend", "--format", "wrong"}, "")
	if got.code != 2 || got.stdout != "" {
		t.Fatalf("invalid format=%+v", got)
	}
}

func TestBackendFixtureLeafReportsMissingTreesThroughTheCorpusOwner(t *testing.T) {
	host := newWorkspace(t, map[string]string{"profiles/minimal.json": `{"schema_version":"backend-profile/v1","profile":"minimal","required_contracts":["backend-manifest-v2"]}`})
	for _, row := range []struct{ profiles, code string }{{"profiles", "conformance.fixture-missing"}, {"absent-profiles", "conformance.profile-load-failed"}} {
		got := run(t, host, []string{"conformance", "backend", "--profile", "minimal", "--profiles-root", row.profiles, "--fixtures-root", "absent-fixtures"}, "")
		if got.code != 1 || !strings.Contains(got.stdout, row.code) {
			t.Fatalf("missing tree produced %+v", got)
		}
	}
}
