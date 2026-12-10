package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestProofToolCommandVerdicts(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	for _, test := range []struct {
		name string
		args []string
		want int
	}{
		{name: "missing-family", want: 2},
		{name: "unknown-family", args: []string{"unknown"}, want: 2},
		{name: "unknown-proof-operation", args: []string{"proof", "unknown"}, want: 2},
		{name: "unknown-isabelle-operation", args: []string{"isabelle", "unknown"}, want: 2},
		{name: "unknown-mcrl2-operation", args: []string{"mcrl2", "unknown"}, want: 2},
		{name: "proof-inputs-requires-toolchain", args: []string{"proof", "inputs"}, want: 2},
		{name: "proof-rejects-trailing-input", args: []string{"proof", "check", "--manifest-only", "extra"}, want: 2},
		{name: "proof-record-requires-digest", args: []string{"proof", "check", "--build-record", "build.json", "--output", "result.json"}, want: 2},
		{name: "describe-requires-input", args: []string{"isabelle", "describe-tree"}, want: 2},
		{name: "acquire-rejects-unrecognized-flag", args: []string{"isabelle", "acquire", "--unknown"}, want: 2},
		{name: "preflight-rejects-input", args: []string{"isabelle", "preflight", "extra"}, want: 2},
		{name: "closure-rejects-input", args: []string{"isabelle", "qualification-closure", "extra"}, want: 2},
		{name: "isabelle-install-check-rejects-input", args: []string{"isabelle", "check-installation", "extra"}, want: 2},
		{name: "mcrl2-install-check-rejects-input", args: []string{"mcrl2", "check-installation", "extra"}, want: 2},
		{name: "mcrl2-compare-requires-models", args: []string{"mcrl2", "compare", "--mode=bisim"}, want: 2},
		{name: "mcrl2-compare-rejects-option", args: []string{"mcrl2", "compare", "--unknown"}, want: 2},
		{name: "mcrl2-compare-rejects-mode", args: []string{"mcrl2", "compare", "--left=a", "--right=b", "--mode=unknown"}, want: 1},
		{name: "missing-mcrl2-installation", args: []string{"mcrl2", "check-installation"}, want: 1},
		{name: "missing-proof-manifest", args: []string{"proof", "check"}, want: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			status, stdout, stderr := testProofCommand(t, root, test.args...)
			if status != test.want {
				t.Fatalf("exit = %d, stdout %q, stderr %q; want %d", status, stdout, stderr, test.want)
			}
		})
	}
}

func TestIsabellePreflightReportsMissingInstallation(t *testing.T) {
	t.Parallel()

	status, stdout, stderr := testProofCommand(t, t.TempDir(), "isabelle", "preflight")
	if status != 1 {
		t.Fatalf("preflight exit = %d, stdout %q, stderr %q; want failed preflight", status, stdout, stderr)
	}
	var result struct {
		Platform string   `json:"platform_boundary"`
		Outcome  string   `json:"outcome"`
		Missing  []string `json:"missing"`
	}
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatalf("preflight output is not JSON: %v: %s", err, stdout)
	}
	if result.Outcome != "failed" || result.Platform != "linux-x86_64" || !slices.Contains(result.Missing, "isabelle-installation") {
		t.Fatalf("preflight finding omitted the missing installation: %+v", result)
	}
}

func TestProofCheckRejectsUnsafeManifestInput(t *testing.T) {
	t.Parallel()

	const manifest = "specs/formal/participant-semantics/participant-opacity-proof-evidence.json"
	for _, test := range []struct{ name, content string }{
		{"duplicate-members", `{"schema_version":"proof","schema_version":"proof"}`},
		{"wrong-shape", "[]"},
		{"invalid-utf8", "{\"evidence_id\":\"\xff\"}"},
		{"oversized", string(bytes.Repeat([]byte(" "), (2<<20)+1))},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			file := filepath.Join(root, filepath.FromSlash(manifest))
			if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(test.content), 0o600); err != nil {
				t.Fatal(err)
			}
			status, stdout, stderr := testProofCommand(t, root, "proof", "check")
			if status != 1 || !strings.Contains(stderr, "participant-opacity proof manifest is invalid") {
				t.Fatalf("proof check exit = %d, stdout %q, stderr %q; want manifest ingress refusal", status, stdout, stderr)
			}
		})
	}
}

func testProofCommand(t *testing.T, root string, args ...string) (int, string, string) {
	t.Helper()

	var stdout, stderr bytes.Buffer
	status := run(t.Context(), append([]string{"--repo-root", root}, args...), &stdout, &stderr)
	return status, stdout.String(), stderr.String()
}
