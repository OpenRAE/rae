package conformance

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

func file(content string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(content)} }

func dir() *fstest.MapFile { return &fstest.MapFile{Mode: os.ModeDir | 0o755} }

func hasCode(items []diagnostic.Diagnostic, code string) bool {
	return slices.ContainsFunc(items, func(item diagnostic.Diagnostic) bool { return item.Code == code })
}

const minimalProfile = `{"schema_version": "backend-profile/v1", "profile": "minimal", "required_contracts": ["backend-manifest-v2"]}`

// Source: test_issue_222_conformance_reporting.py::test_empty_valid_fixture_directory_is_incomplete.
func TestEmptyValidFixtureDirectoryIsIncomplete(t *testing.T) {
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	report, err := checker.CheckFixtures(Fixtures{
		Profile:  "minimal",
		Profiles: fstest.MapFS{"minimal.json": file(minimalProfile)},
		Fixtures: fstest.MapFS{"backend-manifest-v2/valid": dir()},
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Passed || !hasCode(report.Diagnostics, CodeFixtureMissing) {
		t.Errorf("report passed = %v, diagnostics = %v", report.Passed, report.Diagnostics)
	}
}

// Source: test_issue_222_conformance_reporting.py::test_missing_positive_fixtures_do_not_hide_invalid_fixture_results.
// The profile omits its schema version, which defaults.
func TestMissingPositiveFixturesKeepInvalidResults(t *testing.T) {
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	report, err := checker.CheckFixtures(Fixtures{
		Profile:  "minimal",
		Profiles: fstest.MapFS{"minimal.json": file(`{"profile": "minimal", "required_contracts": ["operation-receipt-v1"]}`)},
		Fixtures: fstest.MapFS{"operation-receipt-v1/invalid/malformed.json": file("{ SECRET-value")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Passed || len(report.Cases) != 1 || report.Cases[0].Name != "malformed" || !report.Cases[0].Passed {
		t.Fatalf("report passed = %v, cases = %+v", report.Passed, report.Cases)
	}
	encoded, err := checker.EncodeReport(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "SECRET") {
		t.Error("the report discloses fixture content")
	}
}

// Source: test_issue_222_conformance_reporting.py::test_backend_fixture_report_binds_profile_contracts_and_fixture_provenance.
func TestFixtureReportBindsProfileContractsAndProvenance(t *testing.T) {
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	report, err := checker.CheckFixtures(Fixtures{Profile: "provisioning-only"})
	if err != nil {
		t.Fatal(err)
	}
	if report.ProfileVersion != "backend-profile/v1" || !strings.HasPrefix(report.ProfileDigest, "sha256:") || report.ToolVersion == "" {
		t.Errorf("profile version %q, digest %q, tool %q", report.ProfileVersion, report.ProfileDigest, report.ToolVersion)
	}
	if !strings.HasPrefix(report.ContractDigests["backend-manifest-v2"], "sha256:") || report.Provenance["fixture_origin"] != "unknown" {
		t.Errorf("contract digests = %v, provenance = %v", report.ContractDigests, report.Provenance)
	}
	for _, item := range report.Cases {
		if item.EvidenceOrigin != "" || item.ProbeDigest == "" || len(item.EvidenceRefs) == 0 {
			t.Errorf("case %q origin %q, probe digest %q, refs %v", item.Name, item.EvidenceOrigin, item.ProbeDigest, item.EvidenceRefs)
		}
	}
}

// A profile that cannot be loaded gives a report diagnostic with a fixed
// reason and no file content.
func TestProfileLoadFailuresAreReportDiagnostics(t *testing.T) {
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	profiles := fstest.MapFS{
		"minimal.json":   file(minimalProfile),
		"malformed.json": file("{ SECRET"),
		"renamed.json":   file(minimalProfile),
		"open.json":      file(`{"profile": "open", "required_contracts": [], "SECRET": 1}`),
	}
	for _, id := range []string{"absent", "malformed", "renamed", "open", "../minimal", "Minimal", ""} {
		t.Run(id, func(t *testing.T) {
			report, err := checker.CheckFixtures(Fixtures{Profile: id, Profiles: profiles, Fixtures: fstest.MapFS{}})
			if err != nil {
				t.Fatal(err)
			}
			disclosed := slices.ContainsFunc(report.Diagnostics, func(item diagnostic.Diagnostic) bool { return strings.Contains(item.Message, "SECRET") })
			if report.Passed || !hasCode(report.Diagnostics, CodeProfileLoadFailed) || disclosed {
				t.Errorf("report passed = %v, diagnostics = %v", report.Passed, report.Diagnostics)
			}
		})
	}
}

// An unreadable fixture fails the whole run: a directory named as a fixture,
// and a symbolic link that escapes a root that the host adapter opened.
func TestUnreadableFixtureFailsTheRun(t *testing.T) {
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	profiles := fstest.MapFS{"minimal.json": file(minimalProfile)}
	directory := fstest.MapFS{"backend-manifest-v2/valid/named.json": dir()}
	if _, err = checker.CheckFixtures(Fixtures{Profile: "minimal", Profiles: profiles, Fixtures: directory}); err == nil {
		t.Error("a directory named as a fixture did not fail the run")
	}
	base := t.TempDir()
	outside := filepath.Join(base, "outside.json")
	if err = os.WriteFile(outside, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	valid := filepath.Join(base, "fixtures", "backend-manifest-v2", "valid")
	if err = os.MkdirAll(valid, 0o750); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(outside, filepath.Join(valid, "escape.json")); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(filepath.Join(base, "fixtures"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	if _, err = checker.CheckFixtures(Fixtures{Profile: "minimal", Profiles: profiles, Fixtures: root.FS()}); err == nil {
		t.Error("a symbolic link out of the fixture root did not fail the run")
	}
}
