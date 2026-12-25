package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestResearchCaptureCLIRetainedBundles(t *testing.T) {
	repo, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	observer, pin := buildCompletenessCLIObserver(t, repo)
	for _, tc := range []struct{ family, accepted string }{
		{specificationCoverageTool, ""},
		{"formal-semantic-validation", "Formal semantic-validation evidence bundle passed integrity and replay checks.\n"},
	} {
		t.Run(tc.family, func(t *testing.T) {
			options := []string{"--observer-path", observer, "--observer-sha256", pin}
			if tc.family == "formal-semantic-validation" {
				solver := os.Getenv("RAES_TEST_Z3")
				if solver == "" {
					t.Skip("explicit admitted solver required")
				}
				options = append(options, "--solver-path", solver, "--solver-sha256", "e583c4186a45e72411fa2cb2048401eed03f0f8e5f24694676a8f6271a50b765")
			}
			code, stdout, stderr := runCapture(tc.family, repo, options)
			if code != 0 || stdout != tc.accepted || stderr != "" {
				t.Errorf("retained bundle: exit %d, stdout %q, stderr %q; want exit 0 and stdout %q", code, stdout, stderr, tc.accepted)
			}
			if code, stdout, _ := runCapture(tc.family, t.TempDir(), options); code != 1 || stdout == "" {
				t.Errorf("missing bundle: exit %d and stdout %q, want exit 1 with a finding", code, stdout)
			}
		})
	}
}

func runCapture(family, root string, options []string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := run(append([]string{"--tool", family, "--repo-root", root}, options...), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}
