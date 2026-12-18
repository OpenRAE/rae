package command

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/command/authoring"
)

func TestBackendCommandReportsMissingProfilesWithoutPublishingCases(t *testing.T) {
	t.Setenv("_RAES_COMPLETE", "")
	directory := t.TempDir()
	for _, root := range []string{directory, filepath.Join(directory, "absent")} {
		for _, format := range []string{"json", "text"} {
			var out, diagnostics bytes.Buffer
			args := []string{"conformance", "backend", "--profiles-root", root, "--fixtures-root", directory, "--format", format}
			status := Run(t.Context(), args, authoring.Streams{Out: &out, Err: &diagnostics}, "12.0.0")
			if status != 1 || diagnostics.Len() != 0 || strings.Contains(out.String(), directory) {
				t.Fatalf("missing profile: status=%d output=%q diagnostics=%q", status, out.String(), diagnostics.String())
			}
			if format == "json" {
				assertMissingProfileReport(t, out.Bytes())
			} else if !strings.Contains(out.String(), "failed") {
				t.Fatalf("text report did not disclose failure: %q", out.String())
			}
		}
	}
}

func assertMissingProfileReport(t *testing.T, raw []byte) {
	t.Helper()
	var report struct {
		Passed      bool              `json:"passed"`
		Cases       []json.RawMessage `json:"cases"`
		Diagnostics []struct {
			Code string `json:"code"`
		} `json:"diagnostics"`
	}
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	if report.Passed || len(report.Cases) != 0 || len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "conformance.profile-load-failed" {
		t.Fatalf("missing profile yielded a passing or ungrounded report: %s", raw)
	}
}

func TestBackendCommandRefusesUnusableFixtureFilesWithoutAReport(t *testing.T) {
	t.Setenv("_RAES_COMPLETE", "")
	directory := t.TempDir()
	profiles := filepath.Join(directory, "profiles")
	fixtures := filepath.Join(directory, "fixtures")
	if err := os.MkdirAll(filepath.Join(fixtures, "backend-manifest-v2", "valid", "unreadable.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(profiles, 0o700); err != nil {
		t.Fatal(err)
	}
	profile := "{\"schema_version\":\"backend-profile/v1\",\"profile\":\"provisioning-only\",\"required_contracts\":[\"backend-manifest-v2\"]}"
	if err := os.WriteFile(filepath.Join(profiles, "provisioning-only.json"), []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	args := []string{"conformance", "backend", "--profile", "provisioning-only", "--profiles-root", profiles, "--fixtures-root", fixtures}
	status := Run(t.Context(), args, authoring.Streams{Out: &out, Err: &diagnostics}, "12.0.0")
	if status != 1 || out.Len() != 0 || diagnostics.String() != "error: the conformance fixture corpus could not be read\n" {
		t.Fatalf("unreadable fixture: status=%d output=%q diagnostics=%q", status, out.String(), diagnostics.String())
	}
}

func TestBackendCommandKeepsOutputAndCancellationFailuresValueFree(t *testing.T) {
	t.Setenv("_RAES_COMPLETE", "")
	args := []string{"conformance", "backend", "--profiles-root", t.TempDir()}
	var diagnostics bytes.Buffer
	if status := Run(t.Context(), args, authoring.Streams{Out: brokenOutput{}, Err: &diagnostics}, "12.0.0"); status != 70 || strings.Contains(diagnostics.String(), "private failure detail") {
		t.Fatalf("output failure: status=%d diagnostics=%q", status, diagnostics.String())
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var out bytes.Buffer
	if status := Run(ctx, args, authoring.Streams{Out: &out}, "12.0.0"); status != 70 || out.Len() != 0 {
		t.Fatalf("cancelled conformance command published a report: status=%d output=%q", status, out.String())
	}
}
