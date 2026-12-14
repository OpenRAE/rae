package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const (
	relatedWorkCLITool     = "related-work-comparison"
	relatedWorkCLIDir      = "docs/research/related-work-comparison/"
	relatedWorkCLIProtocol = relatedWorkCLIDir + "protocol-v1.json"
	relatedWorkCLISnapshot = relatedWorkCLIDir + "extraction-snapshot-2026-07-13.json"
	relatedWorkCLIAnalysis = relatedWorkCLIDir + "analysis-v1.json"
	relatedWorkCLIProse    = "docs/explain/sdl/related-work-comparison.md"
	relatedWorkCLIStart    = "<!-- related-work-comparison:start -->"
	relatedWorkCLIEnd      = "<!-- related-work-comparison:end -->"
	relatedWorkCLIDupText  = "[related-work-bundle-invalid] duplicate JSON key 'axes'\n"
	relatedWorkCLIDupJSON  = `[{"rule_id":"related-work-bundle-invalid","message":"duplicate JSON key 'axes'","path":null,"waivable":true}]`
)

type relatedWorkCLIOutput struct {
	code           int
	stdout, stderr string
}

func TestRelatedWorkCLIReference(t *testing.T) {
	repo := relatedWorkCLIRepository(t)
	broken := t.TempDir()
	semanticCLISeed(t, broken, relatedWorkCLIProtocol, `{"axes":[],"axes":[]}`)
	// This instrument does not load policy exceptions in either mode.
	semanticCLISeed(t, broken, "tools/policy/exceptions.yaml", "exceptions: [")
	t.Setenv("PATH", t.TempDir())
	for _, tc := range []struct {
		name, root string
		options    []string
		jsonOutput bool
		want       relatedWorkCLIOutput
	}{
		{"accepted-text", repo, nil, false, relatedWorkCLIOutput{}},
		{"accepted-json", repo, []string{"--json"}, true, relatedWorkCLIOutput{stdout: "[]\n"}},
		{"rejected-text", broken, nil, false, relatedWorkCLIOutput{code: 1, stdout: relatedWorkCLIDupText}},
		{"rejected-json", broken, []string{"--json"}, true, relatedWorkCLIOutput{code: 1, stdout: relatedWorkCLIDupJSON}},
		{"render-invalid-text", broken, []string{"--render-publication"}, false, relatedWorkCLIOutput{code: 1, stdout: relatedWorkCLIDupText}},
		{"render-invalid-json", broken, []string{"--render-publication", "--json"}, true, relatedWorkCLIOutput{code: 1, stdout: relatedWorkCLIDupJSON}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkRelatedWorkCLI(t, repo, tc.root, tc.options, tc.jsonOutput, tc.want)
		})
	}
}

func TestRelatedWorkCLIReadOnlyRender(t *testing.T) {
	repo := relatedWorkCLIRepository(t)
	source := os.DirFS(repo)
	publication, err := fs.ReadFile(source, relatedWorkCLIProse)
	if err != nil {
		t.Fatal(err)
	}
	_, after, start := strings.Cut(string(publication), relatedWorkCLIStart)
	block, _, end := strings.Cut(after, relatedWorkCLIEnd)
	if !start || !end {
		t.Fatal("frozen publication has no generated block")
	}
	root := t.TempDir()
	inputs := map[string]string{relatedWorkCLIProse: "# Stale publication\n"}
	for _, path := range []string{relatedWorkCLIProtocol, relatedWorkCLISnapshot, relatedWorkCLIAnalysis} {
		content, readErr := fs.ReadFile(source, path)
		if readErr != nil {
			t.Fatal(readErr)
		}
		inputs[path] = string(content)
	}
	// An extra field fails the protocol's closed shape in check mode. Render
	// reads the three JSON artifacts, then uses their publication fields.
	inputs[relatedWorkCLIProtocol] = strings.Replace(inputs[relatedWorkCLIProtocol], "{", "{\"extra\":true,", 1)
	for path, content := range inputs {
		semanticCLISeed(t, root, path, content)
	}
	t.Setenv("PATH", t.TempDir())
	want := relatedWorkCLIOutput{stdout: relatedWorkCLIStart + block + relatedWorkCLIEnd + "\n"}
	checkRelatedWorkCLI(t, repo, root, []string{"--render-publication"}, false, want)
	checkRelatedWorkCLI(t, repo, root, []string{"--render-publication", "--json"}, false, want)
	if got := relatedWorkCLIReadTree(t, root); !cmp.Equal(inputs, got) {
		t.Error("render changed the files in the repository")
	}
}

func relatedWorkCLIRepository(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func relatedWorkCLIReadTree(t *testing.T, root string) map[string]string {
	t.Helper()
	tree := os.DirFS(root)
	files := map[string]string{}
	err := fs.WalkDir(tree, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := fs.ReadFile(tree, path)
		if err == nil {
			files[path] = string(content)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func checkRelatedWorkCLI(t *testing.T, repo, root string, options []string, jsonOutput bool, want relatedWorkCLIOutput) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	args := append([]string{"--tool", relatedWorkCLITool, "--repo-root", root}, options...)
	code := run(args, &stdout, &stderr)
	compareRelatedWorkCLIOutput(t, "Go", relatedWorkCLIOutput{code: code, stdout: stdout.String(), stderr: stderr.String()}, want, jsonOutput)
	if interpreter := os.Getenv("GOVERNANCE_REFERENCE_PYTHON"); interpreter != "" {
		got := runRelatedWorkCLIPython(t, interpreter, repo, root, options)
		compareRelatedWorkCLIOutput(t, "Python", got, want, jsonOutput)
	}
}

func compareRelatedWorkCLIOutput(t *testing.T, checker string, got, want relatedWorkCLIOutput, jsonOutput bool) {
	t.Helper()
	if got.code != want.code || got.stderr != want.stderr {
		t.Errorf("%s exit %d and stderr %q, want exit %d and stderr %q", checker, got.code, got.stderr, want.code, want.stderr)
	}
	if !jsonOutput {
		if got.stdout != want.stdout {
			t.Errorf("%s stdout differs from reference", checker)
		}
		return
	}
	var gotFindings, wantFindings []map[string]any
	if err := json.Unmarshal([]byte(got.stdout), &gotFindings); err != nil {
		t.Errorf("%s stdout %q: %v", checker, got.stdout, err)
		return
	}
	if err := json.Unmarshal([]byte(want.stdout), &wantFindings); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(wantFindings, gotFindings); diff != "" {
		t.Errorf("%s JSON findings differ (-want +got):\n%s", checker, diff)
	}
}

const relatedWorkCLIPython = `import sys
from pathlib import Path
from tools import check_related_work_comparison as reference
reference.REPO_ROOT = Path(sys.argv.pop(1))
raise SystemExit(reference.main())
`

func runRelatedWorkCLIPython(t *testing.T, interpreter, repo, root string, options []string) relatedWorkCLIOutput {
	t.Helper()
	if !filepath.IsAbs(interpreter) {
		t.Fatal("reference interpreter must be an absolute frozen environment path")
	}
	args := append([]string{"-B", "-c", relatedWorkCLIPython, root}, options...)
	command := exec.CommandContext(t.Context(), interpreter, args...) // #nosec G204 G702 -- Explicit reference interpreter, fixed command and test fixture root.
	command.Dir = repo
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	var code int
	if err := command.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatal(err)
		}
		code = exit.ExitCode()
	}
	return relatedWorkCLIOutput{code: code, stdout: stdout.String(), stderr: stderr.String()}
}
