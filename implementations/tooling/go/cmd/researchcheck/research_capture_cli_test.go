package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestResearchCaptureCLIRetainedBundles(t *testing.T) {
	repo, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	observer, pin := buildCompletenessCLIObserver(t, repo)
	options := []string{"--observer-path", observer, "--observer-sha256", pin}
	t.Run(specificationCoverageTool, func(t *testing.T) { checkRetainedBundle(t, specificationCoverageTool, repo, "", options) })
	t.Run("formal-semantic-validation", func(t *testing.T) {
		solver := os.Getenv("RAES_TEST_Z3")
		if solver == "" {
			t.Skip("explicit admitted solver required")
		}
		solved := append(slices.Clone(options), "--solver-path", solver, "--solver-sha256", "e583c4186a45e72411fa2cb2048401eed03f0f8e5f24694676a8f6271a50b765")
		checkRetainedBundle(t, "formal-semantic-validation", repo, "Formal semantic-validation evidence bundle passed integrity and replay checks.\n", solved)
	})
}

func checkRetainedBundle(t *testing.T, family, repo, accepted string, options []string) {
	t.Helper()
	code, stdout, stderr := runCapture(family, repo, options)
	if code != 0 || stdout != accepted || stderr != "" {
		t.Errorf("retained bundle: exit %d, stdout %q, stderr %q; want exit 0 and stdout %q", code, stdout, stderr, accepted)
	}
	if code, stdout, _ := runCapture(family, t.TempDir(), options); code != 1 || stdout == "" {
		t.Errorf("missing bundle: exit %d and stdout %q, want exit 1 with a finding", code, stdout)
	}
}

func runCapture(family, root string, options []string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := run(append([]string{"--tool", family, "--repo-root", root}, options...), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}
