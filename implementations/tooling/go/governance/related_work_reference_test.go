package governance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const (
	relatedWorkTestTool     = "related-work-comparison"
	relatedWorkTestProtocol = "docs/research/related-work-comparison/protocol-v1.json"
	relatedWorkTestSnapshot = "docs/research/related-work-comparison/extraction-snapshot-2026-07-13.json"
	relatedWorkTestAnalysis = "docs/research/related-work-comparison/analysis-v1.json"
	relatedWorkTestProse    = "docs/explain/sdl/related-work-comparison.md"
)

func TestRelatedWorkBundleBoundaryReference(t *testing.T) {
	const quotedProtocol = "'" + relatedWorkTestProtocol + "'"
	const missingSnapshot = "missing or unsafe repository artifact '" + relatedWorkTestSnapshot + "'"
	const maxBytes = 2 * 1024 * 1024
	for _, tc := range []struct{ name, document, message string }{
		{"missing", "", "missing or unsafe repository artifact " + quotedProtocol},
		{"duplicate", `{"axes":[],"axes":[]}`, "duplicate JSON key 'axes'"},
		{"invalid-syntax", "{", quotedProtocol + " is not valid JSON (Expecting property name enclosed in double quotes at line 1 column 2)"},
		{"invalid-utf8", "\xff", quotedProtocol + " is not valid UTF-8"},
		{"non-object", "[]", quotedProtocol + " must contain a JSON object"},
		{"oversized", "{}" + strings.Repeat(" ", maxBytes-1), quotedProtocol + " exceeds the 2097152-byte limit"},
		{"size-limit-accepted", "{}" + strings.Repeat(" ", maxBytes-2), missingSnapshot},
		{"integer-limit-accepted", `{"score":` + strings.Repeat("1", 4300) + `}`, missingSnapshot},
		{"integer-beyond-limit", `{"score":` + strings.Repeat("1", 4301) + `}`, quotedProtocol + " contains an integer beyond the digit limit"},
		{"beyond-decoder-depth", `{"score":` + strings.Repeat("[", 100000) + strings.Repeat("]", 100000) + `}`, quotedProtocol + " exceeds the JSON decoder depth limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if tc.document != "" {
				testWrite(t, root, relatedWorkTestProtocol, []byte(tc.document))
			}
			// The loader stops before this malformed third artifact on every input here.
			testWrite(t, root, relatedWorkTestAnalysis, []byte(`{"later":0,"later":0}`))
			finding := relatedWorkTestFinding("", "bundle-invalid", tc.message)
			compareRelatedWorkTestPython(t, root, []Finding{finding})
			checkRelatedWorkTestReport(t, root, finding)
		})
	}
}

func TestRelatedWorkBundleFileAdmission(t *testing.T) {
	for _, kind := range []string{"directory", "fifo", "escaping-symlink", "inside-symlink"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, relatedWorkTestProtocol)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			var err error
			switch kind {
			case "directory":
				err = os.Mkdir(path, 0o700)
			case "fifo":
				err = syscall.Mkfifo(path, 0o600)
			case "escaping-symlink":
				outside := t.TempDir()
				testWrite(t, outside, "protocol.json", []byte("{}"))
				err = os.Symlink(filepath.Join(outside, "protocol.json"), path)
			case "inside-symlink":
				testWrite(t, root, "protocol.json", []byte(`{"inside":0,"inside":1}`))
				err = os.Symlink(filepath.Join(root, "protocol.json"), path)
			}
			if err != nil {
				t.Fatal(err)
			}
			message := "missing or unsafe repository artifact '" + relatedWorkTestProtocol + "'"
			if kind == "inside-symlink" {
				message = "duplicate JSON key 'inside'"
			}
			finding := relatedWorkTestFinding("", "bundle-invalid", message)
			compareRelatedWorkTestPython(t, root, []Finding{finding})
			checkRelatedWorkTestReport(t, root, finding)
		})
	}
}

func TestRelatedWorkCancellationReturnsError(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	got, err := CheckResearch(ctx, ResearchRequest{Tool: relatedWorkTestTool, Root: t.TempDir()})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled check returned %v", err)
	}
	if diff := cmp.Diff(Report{}, got); diff != "" {
		t.Errorf("canceled check returned a report (-want +got):\n%s", diff)
	}
}

func relatedWorkTestFinding(path, rule, message string) Finding {
	finding := Finding{RuleID: "related-work-" + rule, Message: message}
	if path != "" {
		finding.Path = &path
	}
	return finding
}

func checkRelatedWorkTestReport(t *testing.T, root string, findings ...Finding) {
	t.Helper()
	want := Report{Findings: findings}
	if len(findings) != 0 {
		want.ExitCode = 1
	}
	got, err := CheckResearch(t.Context(), ResearchRequest{Tool: relatedWorkTestTool, Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Findings) == 0 {
		got.Findings = nil
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("reference report mismatch (-want +got):\n%s", diff)
	}
}
