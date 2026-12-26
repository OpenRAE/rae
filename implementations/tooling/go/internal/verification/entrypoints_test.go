package verification

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestPreparedMakeCommandsInvokeNativeGraph(t *testing.T) {
	data, err := os.ReadFile("../../../../../Makefile")
	if err != nil {
		t.Fatal(err)
	}
	root := fixture(t)
	write(t, root, "Makefile", string(data))
	tool := filepath.Join(t.TempDir(), "go")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\n[ \"$GOTOOLCHAIN\" = local ] && [ \"$GOWORK\" = off ] && [ \"$GOENV\" = off ] && [ \"$GOFLAGS\" = -mod=readonly ] || exit 98\nprintf '%s\\n' \"$@\"\n"), 0o700); err != nil { // #nosec G306 -- The private fixture command must be owner-executable.
		t.Fatal(err)
	}
	for target, lane := range map[string]string{"go-hygiene": "hygiene", "go-policy": "policy", "go-lint": "lint", "go-contracts": "contracts", "go-verify-changed": laneChanged, "go-sdl-staging": laneSDLStaging} {
		cmd := exec.CommandContext(t.Context(), "make", "--no-print-directory", target, "GO="+tool) // #nosec G204 G702 -- Fixed native targets use a private argument-recording command.
		cmd.Dir = root
		data, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(data), "\n"+lane+"\n") || strings.Contains(string(data), "nox") || strings.Contains(string(data), "uv run") {
			t.Fatalf("native Make target %s failed: %v %s", target, err, data)
		}
	}
}

func TestRetiredSDLRuntimeLaneIsUnknown(t *testing.T) {
	t.Setenv("CI", "true")
	for _, lane := range []string{"sdl-runtime-integration", "integration", "verify-integration-lane"} {
		var stderr bytes.Buffer
		status := Run(t.Context(), []string{lane}, strings.NewReader(""), io.Discard, &stderr)
		if status != 2 || !strings.Contains(stderr.String(), "unknown verification lane") {
			t.Fatalf("the retired lane %s was recognized: %d %s", lane, status, &stderr)
		}
	}
}

func TestCanonicalGateRequiresEachJobSuccess(t *testing.T) {
	data, err := os.ReadFile("../../../../../.github/workflows/canonical-verification.yml")
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Jobs map[string]struct {
			Env   map[string]string `yaml:"env"`
			Steps []struct {
				Name string            `yaml:"name"`
				Run  string            `yaml:"run"`
				Env  map[string]string `yaml:"env"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &workflow); err != nil {
		t.Fatal(err)
	}
	if workflow.Jobs["native-graph"].Env["RAES_REQUIREMENT_BRANCH"] != "${{ inputs.requirement-branch }}" {
		t.Fatal("detached native verification lost the caller's requirement context")
	}
	gate := workflow.Jobs["gate"].Steps[0]
	if len(gate.Env) == 0 {
		t.Fatal("the gate reads no job result")
	}
	for job := range gate.Env {
		for _, outcome := range []string{"success", "failure", "cancelled", "skipped"} {
			t.Run(job+" "+outcome, func(t *testing.T) { checkCanonicalGate(t, gate.Run, gate.Env, job, outcome) })
		}
	}
}

func checkCanonicalGate(t *testing.T, script string, results map[string]string, job, outcome string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "bash", "-c", script) // #nosec G204 G702 -- Execute the repository-owned gate in an isolated directory with synthetic results and no credentials.
	cmd.Dir = t.TempDir()
	cmd.Env = append(commandEnvironment(), "GITHUB_OUTPUT="+filepath.Join(cmd.Dir, "output"))
	for key := range results {
		if key != job {
			cmd.Env = append(cmd.Env, key+"=success")
		}
	}
	cmd.Env = append(cmd.Env, job+"="+outcome)
	if output, err := cmd.CombinedOutput(); (err == nil) != (outcome == "success") {
		t.Fatalf("gate error %v, output %s", err, output)
	}
}

func TestOwnershipProfilesKeepCompleteNativeChecks(t *testing.T) {
	makefile, err := os.ReadFile("../../../../../Makefile")
	if err != nil {
		t.Fatal(err)
	}
	root := fixture(t)
	write(t, root, "Makefile", string(makefile))
	tool := filepath.Join(t.TempDir(), "go")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\n[ \"$GOTOOLCHAIN\" = local ] && [ \"$GOWORK\" = off ] && [ \"$GOENV\" = off ] && [ \"$GOFLAGS\" = -mod=readonly ] || exit 98\nprintf '%s\\n' \"$@\"\n"), 0o700); err != nil { // #nosec G306 -- The private fixture records native lane arguments.
		t.Fatal(err)
	}
	for _, profile := range []string{"sdl"} {
		cmd := exec.CommandContext(t.Context(), "make", "--no-print-directory", "go-verify-"+profile, "GO="+tool) // #nosec G204 G702 -- Fixed ownership targets use an isolated argument recorder.
		cmd.Dir = root
		data, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("ownership profile %s failed: %v %s", profile, err, data)
		}
		for _, lane := range []string{laneVerify, "tests", laneFuzz, laneOSV} {
			if !strings.Contains(string(data), "\n"+lane+"\n") {
				t.Fatalf("ownership profile %s omitted %s", profile, lane)
			}
		}
		if !strings.Contains(string(data), "\n"+laneDocs+"\n") {
			t.Fatalf("ownership profile %s omitted its owner-specific lane", profile)
		}
	}
}
