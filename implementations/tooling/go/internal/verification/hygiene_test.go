package verification

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

func TestNativeHygieneRejectsReferenceDefects(t *testing.T) {
	for _, tc := range []struct {
		name, path, input, rule string
	}{
		{"whitespace", "sample.txt", "text \n", "trailing-whitespace"},
		{"tab", "sample.txt", "text\t\n", "trailing-whitespace"},
		{"CR only", "sample.txt", "text\r", "trailing-whitespace"},
		{"missing newline", "sample.txt", "text", "end-of-file"},
		{"extra newline", "sample.txt", "text\n\n", "end-of-file"},
		{"only newline", "sample.txt", "\n", "end-of-file"},
		{"yaml", "sample.YAML", "value: [\n", "yaml-syntax"},
		{"json", "sample.JSON", "{\n", "json-syntax"},
		{"JSON UTF-8", "sample.json", "\"\xff\"\n", "json-syntax"},
		{"JSON integer bound", "sample.json", "[" + strings.Repeat("1", 4301) + "]\n", "json-syntax"},
		{"JSON depth bound", "sample.json", strings.Repeat("[", 1001) + "0" + strings.Repeat("]", 1001) + "\n", "json-syntax"},
		{"conflict start", "sample.txt", "<<<<<<< branch\n", "merge-conflict"},
		{"conflict middle", "sample.txt", "=======\n", "merge-conflict"},
		{"conflict end", "sample.txt", ">>>>>>> branch\n", "merge-conflict"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := fixture(t)
			write(t, root, tc.path, tc.input)
			got := invokeArgs(t, []string{"hygiene", "-repo-root", root, tc.path})
			stage := expectStage(t, got, "hygiene", statusFailed)
			found := false
			for _, row := range stage.Findings {
				found = found || row.RuleID == tc.rule && row.Path != nil && *row.Path == tc.path
			}
			if !found || got.ExitCode != 1 {
				t.Fatalf("defect was not rejected: %+v", got)
			}
			data, err := os.ReadFile(filepath.Join(root, tc.path)) // #nosec G304 G703 -- Paths and bytes come from the fixed synthetic test table.
			if err != nil || string(data) != tc.input {
				t.Fatal("read-only hygiene changed selected bytes", err)
			}
		})
	}
}

func TestNativeHygieneUsesTheRequestedComparison(t *testing.T) {
	root := fixture(t)
	write(t, root, "committed.txt", "bad \n")
	commit(t, root, "defect")
	got := invokeArgs(t, []string{"hygiene", "-repo-root", root, "-base-rev", "HEAD~1"})
	expectStage(t, got, "hygiene", statusFailed)
}

func TestNativeHookUsesSizeStatusFromTheSnapshot(t *testing.T) {
	root := fixture(t)
	write(t, root, "large.bin", strings.Repeat("x", 500*1024+1))
	git(t, root, "add", "large.bin")
	tree := indexTree(t, root)
	git(t, root, "reset", "-q", "HEAD", "--", "large.bin")
	got := invokeArgs(t, []string{"hook-pre-commit", "-repo-root", root, "-index-tree", tree})
	stage := expectStage(t, got, "hygiene", statusFailed)
	if !slices.ContainsFunc(stage.Findings, func(f governance.Finding) bool { return f.RuleID == "added-large-file" }) {
		t.Fatal("snapshot's added-file status was replaced by the current index")
	}
}

func TestNativeHygieneReferenceValidSyntax(t *testing.T) {
	for _, tc := range []struct{ path, input string }{
		{"empty.txt", ""}, {"unix.txt", "text\n"}, {"windows.txt", "text\r\n"},
		{"binary.bin", "\x00binary"},
		{"duplicate.json", "{\"x\":1,\"x\":2}\n"},
		{"tags.yaml", "---\na: !custom value\n---\nx: &ref [1]\ny: *ref\n"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			root := fixture(t)
			write(t, root, tc.path, tc.input)
			expectStage(t, invokeArgs(t, []string{"hygiene", "-repo-root", root, tc.path}), "hygiene", statusPassed)
		})
	}
}

func TestNativeHygienePrivateKeysAndExactExceptions(t *testing.T) {
	for _, kind := range []string{"RSA", "DSA", "EC", "OPENSSH", "", "SSH2 ENCRYPTED", "PGP", "ENCRYPTED", "OpenVPN Static key V1"} {
		marker := "BEGIN " + kind + " PRIVATE KEY"
		if kind == "" {
			marker = "BEGIN " + "PRIVATE KEY"
		}
		if kind == "PGP" {
			marker += " BLOCK"
		}
		if strings.HasPrefix(kind, "OpenVPN") {
			marker = "BEGIN " + kind
		}
		if !privateKeyMarker([]byte(marker)) {
			t.Errorf("missed key kind %q", kind)
		}
	}
	if !privateKeyMarker([]byte("PuTTY-User-" + "Key-File-2")) {
		t.Error("missed PuTTY marker")
	}
	key := []byte("BEGIN " + "PRIVATE KEY\n")
	if len(hygieneFindings("implementations/python/tests/key.txt", key, false)) != 0 ||
		len(hygieneFindings("implementations/go/testdata/key.txt", key, false)) != 1 {
		t.Fatal("private-key exclusion was broadened")
	}
}

func TestNativeHygieneExactSizeExceptions(t *testing.T) {
	data := bytes.Repeat([]byte{0}, 500*1024+1)
	for _, name := range []string{
		"contracts/schemas/satisfiability/scenario-satisfiability-evidence-v2.json",
		"contracts/schemas/sdl/instantiated-scenario-snapshot-v2.json",
	} {
		if slices.ContainsFunc(hygieneFindings(name, data, true), func(f governance.Finding) bool { return f.RuleID == "added-large-file" }) ||
			!slices.ContainsFunc(hygieneFindings(name+".copy", data, true), func(f governance.Finding) bool { return f.RuleID == "added-large-file" }) {
			t.Fatal("size exception is not bound to the exact path")
		}
	}
}

func TestNativeHygieneBoundsLicenseEvidence(t *testing.T) {
	large := func(name string, size int) bool {
		return slices.ContainsFunc(hygieneFindings(name, make([]byte, size), true), func(f governance.Finding) bool { return f.RuleID == "added-large-file" })
	}
	for _, name := range []string{"implementations/tooling/license-inventory.json", "implementations/tooling/licenses/native-builds/example.json"} {
		if large(name, 2048*1024) || !large(name, 2048*1024+1) {
			t.Errorf("%s does not have the 2 MiB limit", name)
		}
	}
	for _, name := range []string{"implementations/tooling/licenses/example.txt", "implementations/tooling/license-policy.json"} {
		if !large(name, 500*1024+1) {
			t.Errorf("%s has the license evidence limit", name)
		}
	}
}

func TestNativeHygieneKeepsSupplierNoticeBytes(t *testing.T) {
	has := func(name, data, rule string) bool {
		return slices.ContainsFunc(hygieneFindings(name, []byte(data), true), func(f governance.Finding) bool { return f.RuleID == rule })
	}
	const supplier = "implementations/tooling/licenses/notices/docutils/METADATA"
	if got := hygieneFindings(supplier, []byte("Purpose \n=======\ntext"), true); len(got) != 0 {
		t.Errorf("supplier bytes were refused: %+v", got)
	}
	for _, tc := range []struct{ data, rule string }{
		{"<<<<<<< branch\n", "merge-conflict"},
		{">>>>>>> branch\n", "merge-conflict"},
		{"BEGIN " + "PRIVATE KEY\n", "private-key"},
		{strings.Repeat("x", 500*1024+1), "added-large-file"},
	} {
		if !has(supplier, tc.data, tc.rule) {
			t.Errorf("supplier notice lost the %s check", tc.rule)
		}
	}
	for _, name := range []string{
		"implementations/tooling/licenses/notices/option-ext/NOTICE",
		"implementations/tooling/licenses/notices/webpki-root-certs/NOTICE",
		"implementations/tooling/licenses/notices-copy/METADATA",
		"implementations/tooling/licenses/blueoak-v16.json",
	} {
		for data, rule := range map[string]string{"text \n": "trailing-whitespace", "text": "end-of-file", "=======\n": "merge-conflict"} {
			if !has(name, data, rule) {
				t.Errorf("%s lost the %s check", name, rule)
			}
		}
	}
}

func TestNativeHygieneMetadataSizeExemptionsFollowRetainedPolicy(t *testing.T) {
	for _, name := range []string{
		"implementations/architecture.json",
		"implementations/architecture-api/shared/decl.json",
		"implementations/architecture-api/planned/runtime.go",
		"implementations/go/runtime/httpapi/openapi.json",
	} {
		if slices.ContainsFunc(hygieneFindings(name, bytes.Repeat([]byte{0}, 500*1024+1), true), func(f governance.Finding) bool { return f.RuleID == "added-large-file" }) {
			t.Fatalf("metadata size exemption was lost for %s", name)
		}
		if !slices.ContainsFunc(hygieneFindings(name, []byte("text \n"), true), func(f governance.Finding) bool { return f.RuleID == "trailing-whitespace" }) ||
			!slices.ContainsFunc(hygieneFindings(name, []byte("BEGIN "+"PRIVATE KEY\n"), true), func(f governance.Finding) bool { return f.RuleID == "private-key" }) {
			t.Fatalf("metadata exemption weakened another hygiene check for %s", name)
		}
	}
	for _, name := range []string{"implementations/architecture-api-copy/decl.json", "implementations/architecture.json.copy", "implementations/go/runtime/httpapi/openapi.json.copy"} {
		if !slices.ContainsFunc(hygieneFindings(name, bytes.Repeat([]byte{0}, 500*1024+1), true), func(f governance.Finding) bool { return f.RuleID == "added-large-file" }) {
			t.Fatalf("metadata exemption escaped its declared paths: %s", name)
		}
	}
}

func TestNativeHygieneRefusesLinksAndMissingInputs(t *testing.T) {
	for _, name := range []string{"missing", "../outside", ".secrets/value", "linked"} {
		t.Run(name, func(t *testing.T) {
			root := fixture(t)
			if err := os.Symlink(filepath.Join(t.TempDir(), "outside"), filepath.Join(root, "linked")); err != nil {
				t.Fatal(err)
			}
			got := invokeArgs(t, []string{"hygiene", "-repo-root", root, name})
			if got.ExitCode != 1 {
				t.Fatalf("unsafe selection passed: %+v", got)
			}
		})
	}
}

func TestNativeHygieneScannerCannotHideFailuresOrInput(t *testing.T) {
	root := fixture(t)
	write(t, root, ".gitleaks.toml", "title = 'fixture'\n")
	write(t, root, "safe.txt", "safe\n")
	for _, script := range []string{"#!/bin/sh\necho synthetic-private-data\necho synthetic-private-data >&2\nexit 1\n", "#!/missing-interpreter\n"} {
		binary := filepath.Join(t.TempDir(), "scanner")
		if err := os.WriteFile(binary, []byte(script), 0o700); err != nil { // #nosec G306 -- This private scanner failure fixture must be owner-executable.
			t.Fatal(err)
		}
		original := ensureDevelopmentTool
		ensureDevelopmentTool = func(context.Context, string, string, string) (string, error) { return binary, nil }
		got := invokeArgs(t, []string{"hygiene", "-repo-root", root, "safe.txt"})
		ensureDevelopmentTool = original
		if got.ExitCode != 1 || strings.Contains(expectStageAny(t, got, "gitleaks").Reason, "synthetic-private-data") {
			t.Fatalf("scanner failure was lost or disclosed: %+v", got)
		}
	}
	original := ensureDevelopmentTool
	t.Cleanup(func() { ensureDevelopmentTool = original })
	ensureDevelopmentTool = func(context.Context, string, string, string) (string, error) {
		return "", errors.New("synthetic-private-data")
	}
	expectStage(t, invokeArgs(t, []string{"hygiene", "-repo-root", root, "safe.txt"}), "gitleaks", statusError)
}

func expectStageAny(t *testing.T, got report, name string) stageResult {
	t.Helper()
	for _, stage := range got.Stages {
		if stage.Name == name {
			return stage
		}
	}
	t.Fatalf("missing stage %q", name)
	return stageResult{}
}

func TestNativeHookScansIndexAndPreservesUnstagedBytes(t *testing.T) {
	root := fixture(t)
	write(t, root, ".gitleaks.toml", "title = 'fixture'\n")
	write(t, root, "partially staged.json", "{bad\n")
	git(t, root, "add", ".gitleaks.toml", "partially staged.json")
	write(t, root, "partially staged.json", "{}\n")
	tree := indexTree(t, root)
	got := invokeArgs(t, []string{"hook-pre-commit", "-repo-root", root, "-index-tree", tree})
	stage := expectStage(t, got, "hygiene", statusFailed)
	if len(stage.Findings) == 0 {
		t.Fatal("staged syntax defect was hidden by unstaged bytes")
	}
	data, err := os.ReadFile(filepath.Join(root, "partially staged.json")) // #nosec G304 G703 -- Read the known synthetic fixture to verify that unstaged bytes survive.
	if err != nil || !bytes.Equal(data, []byte("{}\n")) {
		t.Fatal("unstaged bytes were changed", err)
	}
	if indexTree(t, root) != tree {
		t.Fatal("native hook changed the index")
	}
}

func indexTree(t *testing.T, root string) string {
	t.Helper()
	data, result := captureCommand(command(t.Context(), root, "git", "write-tree"))
	if result.ExitCode != 0 {
		t.Fatal("could not snapshot index")
	}
	return strings.TrimSpace(string(data))
}
