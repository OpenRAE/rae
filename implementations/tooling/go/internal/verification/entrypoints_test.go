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
	var stderr bytes.Buffer
	status := Run(t.Context(), []string{"sdl-runtime-integration"}, strings.NewReader(""), io.Discard, &stderr)
	if status != 2 || !strings.Contains(stderr.String(), "unknown verification lane") {
		t.Fatalf("the retired runtime lane was recognized: %d %s", status, &stderr)
	}
}

func TestCanonicalGateRequiresNativeGraphSuccess(t *testing.T) {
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
	for _, outcome := range []string{"success", "failure", "cancelled", "skipped"} {
		cmd := exec.CommandContext(t.Context(), "bash", "-c", gate.Run) // #nosec G204 G702 -- Execute the repository-owned gate in an isolated directory with synthetic results and no credentials.
		cmd.Dir = t.TempDir()
		cmd.Env = append(commandEnvironment(), "GITHUB_OUTPUT="+filepath.Join(cmd.Dir, "output"))
		for key := range gate.Env {
			if key != "NATIVE_GRAPH_RESULT" {
				cmd.Env = append(cmd.Env, key+"=success")
			}
		}
		cmd.Env = append(cmd.Env, "NATIVE_GRAPH_RESULT="+outcome)
		output, err := cmd.CombinedOutput()
		if (err == nil) != (outcome == "success") {
			t.Fatalf("native graph %s: gate error %v, output %s", outcome, err, output)
		}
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
	for _, profile := range []string{"sdl", "runtime"} {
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
		ownerLane := laneDocs
		if profile == "runtime" {
			ownerLane = laneIntegration
		}
		if !strings.Contains(string(data), "\n"+ownerLane+"\n") {
			t.Fatalf("ownership profile %s omitted its owner-specific lane", profile)
		}
	}
}
