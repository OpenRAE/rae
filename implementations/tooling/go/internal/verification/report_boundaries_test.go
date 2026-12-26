package verification

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNativeScannerRequiresFreshEvidence(t *testing.T) {
	root := fixture(t)
	write(t, root, "sample/go.sum", "")
	handle, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = handle.Close() }()
	for _, tc := range []struct{ mode, action, status string }{
		{"valid", `printf '%s' '{"results":[]}' > "$report"`, statusPassed},
		{"missing", ":", statusError},
		{"invalid", `printf '{' > "$report"`, statusError},
		{"linked", `ln -s "$0.report" "$report"`, statusError},
		{"scanner failure", "exit 19", statusFailed},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			scratch, output := t.TempDir(), t.TempDir()
			write(t, output, "report.json", `{"stale":true}`)
			write(t, scratch, "devartifact.report", `{"results":[]}`)
			write(t, scratch, "devartifact", "#!/bin/sh\nset -eu\n[ \"$1\" = --repo-root ]; shift 2\n[ \"$1\" = osv-scan ] && [ \"$2\" = --lockfile ]; shift 3\n[ \"$1\" = --report ]; report=\"$2\"\n"+tc.action+"\n")
			if err := os.Chmod(filepath.Join(scratch, "devartifact"), 0o700); err != nil { // #nosec G302 -- This private scanner fixture must be owner-executable.
				t.Fatal(err)
			}
			r := runner{root: handle, dir: root, scratch: scratch, outputDir: output}
			result := r.scanModule(t.Context(), &ciRun{runner: r, toolchain: true}, "sample")
			if result.Status != tc.status {
				t.Fatalf("scanner %s: %+v, want %s", tc.mode, result, tc.status)
			}
			if tc.status == statusPassed && (len(result.Artifacts) != 1 || result.Artifacts[0] == filepath.Join(output, "report.json")) {
				t.Fatal("scanner reused stale evidence")
			}
		})
	}
}

func TestNativeCaptureRetainsReportAndPropagatesFailure(t *testing.T) {
	for _, tc := range []struct{ action, status string }{
		{`printf '%s' '{"capture":"fixture"}'`, statusPassed},
		{":", statusError},
		{"exit 19", statusFailed},
	} {
		t.Run(tc.status, func(t *testing.T) {
			checkNativeCaptureReport(t, tc.action, tc.status)
		})
	}
}

func TestNativeCaptureRequiresToolAndEvidenceDirectory(t *testing.T) {
	for _, tc := range []struct {
		toolchain bool
		output    string
	}{{false, t.TempDir()}, {true, ""}} {
		r := runner{dir: t.TempDir(), outputDir: tc.output}
		result := r.commandEvidence(t.Context(), &ciRun{toolchain: tc.toolchain}, "researchcapture", nil)
		if result.Status != statusError || result.ExitCode == 0 || len(result.Artifacts) != 0 {
			t.Fatalf("capture accepted missing tool or evidence directory: %+v", result)
		}
	}
}

func checkNativeCaptureReport(t *testing.T, action, status string) {
	t.Helper()
	scratch := t.TempDir()
	write(t, scratch, "researchcapture", "#!/bin/sh\n"+action+"\n")
	if err := os.Chmod(filepath.Join(scratch, "researchcapture"), 0o700); err != nil { // #nosec G302 -- This private report fixture must be owner-executable.
		t.Fatal(err)
	}
	r := runner{dir: t.TempDir(), scratch: scratch, outputDir: filepath.Join(t.TempDir(), "new", "reports")}
	result := r.commandEvidence(t.Context(), &ciRun{toolchain: true}, "researchcapture", nil)
	if result.Status != status {
		t.Fatalf("capture: %+v, want %s", result, status)
	}
	if status != statusPassed {
		return
	}
	if len(result.Artifacts) != 1 {
		t.Fatal("capture report was discarded")
	}
	data, err := os.ReadFile(result.Artifacts[0]) // #nosec G304 G703 -- The path identifies this test's private synthetic report.
	if err != nil || string(data) != `{"capture":"fixture"}` {
		t.Fatal("capture report bytes changed", err)
	}
}

func TestNativeEvidenceRejectsUnsafeParents(t *testing.T) {
	root := t.TempDir()
	write(t, root, "file", "data")
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	for _, parent := range []string{"", filepath.Join(root, "file", "child"), filepath.Join(root, "link", "child")} {
		if _, err := newEvidenceFile(parent, "fixture"); err == nil {
			t.Fatal("unsafe evidence parent was accepted")
		}
	}
	if validEvidenceJSON(t.Context(), filepath.Join(root, "absent", "report.json")) {
		t.Fatal("missing report directory was accepted")
	}
	write(t, root, "array.json", "[]")
	if completeProofQualification(t.Context(), filepath.Join(root, "array.json")) {
		t.Fatal("non-object qualification report was accepted")
	}
}
