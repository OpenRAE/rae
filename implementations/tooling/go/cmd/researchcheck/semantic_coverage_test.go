package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const (
	semanticCLINote = "docs/explain/reference/shared-semantic-integrity.md"
	semanticCLIADR  = "docs/decisions/adrs/adr-016-semantic-layer-scope-and-coverage-model.md"
	semanticCLIText = `# Reference note

## Coverage Model

| Construct family | Owning requirement(s) | Phases covered | Realizing artifacts | Status |
| --- | --- | --- | --- | --- |
| Future thing | ABC-001 | — | — | planned |
`
	semanticCLIMissing = "coverage note not found: " + semanticCLINote
	semanticCLIReport  = `Semantic coverage report (SEM-200, ADR-016)

## active (0)

## partial (0)

## planned (1)
  - Future thing [ABC-001]: 0 test(s), 0 phase(s), no importable modules

`
)

func semanticCLISeed(t *testing.T, root, rel, text string) {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil { // #nosec G703 -- This verification writes a fixed fixture inside the test directory.
		t.Fatal(err)
	}
}

func semanticCLI(t *testing.T, root string, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(append([]string{"--tool", "semantic-coverage", "--repo-root", root}, args...), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func semanticExpectCLI(t *testing.T, root string, wantCode int, wantStdout, wantStderr string, args ...string) {
	t.Helper()
	code, stdout, stderr := semanticCLI(t, root, args...)
	if code != wantCode || stdout != wantStdout || stderr != wantStderr {
		t.Errorf("code %d, stdout %q, stderr %q, want code %d, stdout %q, stderr %q", code, stdout, stderr, wantCode, wantStdout, wantStderr)
	}
}

func TestSemanticCoverageCLIStreams(t *testing.T) {
	t.Run("text-failure-to-stderr", func(t *testing.T) {
		want := "[coverage-note-missing] " + semanticCLINote + ": " + semanticCLIMissing + "\n"
		semanticExpectCLI(t, t.TempDir(), 1, "", want)
	})
	t.Run("json-failure-to-stdout", func(t *testing.T) {
		code, stdout, stderr := semanticCLI(t, t.TempDir(), "--json")
		if code != 1 || stderr != "" {
			t.Errorf("code %d, stderr %q, want code 1 and empty stderr", code, stderr)
		}
		var got []map[string]string
		if err := json.Unmarshal([]byte(stdout), &got); err != nil {
			t.Fatalf("stdout %q is not a findings array: %v", stdout, err)
		}
		want := []map[string]string{{"rule_id": "coverage-note-missing", "path": semanticCLINote, "message": semanticCLIMissing}}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("findings (-want +got):\n%s", diff)
		}
	})
	t.Run("clean-check-is-silent-with-json-selected", func(t *testing.T) {
		root := t.TempDir()
		semanticCLISeed(t, root, semanticCLINote, semanticCLIText)
		semanticCLISeed(t, root, semanticCLIADR, semanticCLINote+"\n")
		semanticExpectCLI(t, root, 0, "", "", "--json")
	})
	t.Run("invalid-exception-is-one-stderr-message", func(t *testing.T) {
		root := t.TempDir()
		semanticCLISeed(t, root, "tools/policy/exceptions.yaml", "exceptions:\n  - rule_id: coverage-note-missing\n    expires_at: not-a-date\n")
		want := "semantic-coverage: policy exception expires_at must be an ISO date\n"
		semanticExpectCLI(t, root, 1, "", want, "--json")
	})
	t.Run("matching-waiver-clears-finding", func(t *testing.T) {
		root := t.TempDir()
		semanticCLISeed(t, root, "tools/policy/exceptions.yaml", "exceptions:\n  - rule_id: coverage-note-missing\n    paths:\n      - "+semanticCLINote+"\n")
		semanticExpectCLI(t, root, 0, "", "", "--json")
	})
}

func TestSemanticCoverageCLIReadOnlyReport(t *testing.T) {
	root := t.TempDir()
	alternate := "docs/alternate.md"
	semanticCLISeed(t, root, alternate, semanticCLIText)
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"missing", []string{"--report"}, semanticCLIMissing + "\n"},
		{"alternate", []string{"--report", "--json", "--note-path", alternate}, semanticCLIReport},
	} {
		t.Run(tc.name, func(t *testing.T) {
			semanticExpectCLI(t, root, 0, tc.want, "", tc.args...)
		})
	}
	var files []string
	tree := os.DirFS(root)
	if err := fs.WalkDir(tree, ".", func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			files = append(files, path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(files, []string{alternate}) {
		t.Errorf("report changed the set of repository files: %v", files)
	}
	if contents, err := fs.ReadFile(tree, alternate); err != nil || string(contents) != semanticCLIText {
		t.Errorf("alternate note after report = %q, %v", contents, err)
	}
}
