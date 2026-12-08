package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const toolingCheckout = "../../../../.."

func toolingRun(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	status := run(append([]string{"--tool", toolingTool}, args...), &stdout, &stderr)
	return status, stdout.String(), stderr.String()
}

func TestToolingCheckIsSilentOnSuccess(t *testing.T) {
	status, stdout, stderr := toolingRun("--repo-root", toolingCheckout)
	if status != 0 || stdout != "" || stderr != "" {
		t.Errorf("clean check = %d %q %q", status, stdout, stderr)
	}
}

func TestToolingSelectionModes(t *testing.T) {
	status, stdout, _ := toolingRun("--repo-root", toolingCheckout, "--select-artifact", "conftest", "--version", "0.68.0", "--platform-id", "linux-amd64", "--profile-id", "public-linux-x86_64")
	var selection map[string]any
	if status != 0 || json.Unmarshal([]byte(stdout), &selection) != nil || selection["artifact_id"] != "conftest" || strings.Contains(stdout, ", ") {
		t.Errorf("artifact selection = %d %q", status, stdout)
	}
	status, stdout, _ = toolingRun("--repo-root", toolingCheckout, "--select-host-profile", "public-macos-arm64")
	if status != 0 || !strings.Contains(stdout, "\"policy_sha256\":\"") {
		t.Errorf("host selection = %d %q", status, stdout)
	}
	tests := map[string]struct {
		args   []string
		status int
		stderr string
	}{
		"partial":  {[]string{"--select-artifact", "conftest"}, 2, "artifact selection requires artifact, version, platform, and profile\n"},
		"combined": {[]string{"--select-host-profile", "x", "--version", "1"}, 2, "host and artifact selection modes cannot be combined\n"},
		"refused":  {[]string{"--select-artifact", "conftest", "--version", "0.0.1", "--platform-id", "linux-x86_64", "--profile-id", "public-linux-x86_64"}, 1, "requested artifact version, platform, and profile must resolve to exactly one reviewed lock entry\n"},
		"no host":  {[]string{"--select-host-profile", "absent"}, 1, "requested host profile must resolve to exactly one reviewed entry\n"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			status, _, stderr := toolingRun(append([]string{"--repo-root", toolingCheckout}, tc.args...)...)
			if status != tc.status || stderr != tc.stderr {
				t.Errorf("status = %d stderr = %q; want %d %q", status, stderr, tc.status, tc.stderr)
			}
		})
	}
	var stdout2, stderr2 bytes.Buffer
	if status := run([]string{"--tool", "repo-policy", "--select-host-profile", "x"}, &stdout2, &stderr2); status != 2 {
		t.Errorf("selection flags on another tool = %d %q", status, stderr2.String())
	}
}

func TestToolingFindingsOutput(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".github/workflows"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".github/workflows/x.yml"), []byte("on: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}} {
		command := exec.CommandContext(t.Context(), "git", args...) // #nosec G204 -- Fixed git executable with the test's fixed argument lists.
		command.Dir = root
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, output)
		}
	}
	status, stdout, stderr := toolingRun("--repo-root", root)
	if status != 1 || stdout != "" || !strings.Contains(stderr, "[tooling-action-scan] .github/workflows/x.yml: workflow policy input could not be parsed safely\n") {
		t.Errorf("text findings = %d %q %q", status, stdout, stderr)
	}
	status, stdout, _ = toolingRun("--repo-root", root, "--json")
	if status != 1 || !strings.HasPrefix(stdout, "[\n  {\n    \"message\": ") {
		t.Errorf("json findings = %d %q", status, stdout)
	}
}
