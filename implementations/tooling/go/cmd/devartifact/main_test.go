package main

import (
	"bytes"
	"context"
	"flag"
	"strings"
	"testing"
)

const checkout = "../../../../.."

func runCommand(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	status := run(context.Background(), append([]string{"-repo-root", checkout}, args...), &stdout, &stderr)
	return status, stdout.String(), stderr.String()
}

func TestBootstrapOutputsUsePythonJSON(t *testing.T) {
	status, stdout, stderr := runCommand("bootstrap", "proof-support", "linux-x86_64")
	if status != 0 || stdout != "{\"platform_id\": \"linux-x86_64\", \"proof_support\": \"required\"}\n" {
		t.Errorf("proof-support = %d %q %q", status, stdout, stderr)
	}
	status, stdout, _ = runCommand("bootstrap", "setup-plan", "public-macos-arm64")
	if status != 0 || !strings.HasPrefix(stdout, "{\"host_prerequisite_package_ids\": [") {
		t.Errorf("setup-plan = %d %q", status, stdout)
	}
	status, stdout, _ = runCommand("devcontainer-image", "--host-profile-id", "container-ubuntu-24.04-x86_64")
	if status != 0 || !strings.Contains(stdout, "\"oci_platform\": \"linux/amd64\"") {
		t.Errorf("devcontainer-image = %d %q", status, stdout)
	}
}

func TestCommandErrors(t *testing.T) {
	tests := map[string]struct {
		args   []string
		status int
		stderr string
	}{
		"no command":       {nil, 2, "usage:"},
		"unknown command":  {[]string{"publish"}, 2, "unknown command"},
		"no operation":     {[]string{"bootstrap"}, 2, "bootstrap-profile:"},
		"bad operation":    {[]string{"bootstrap", "install-java"}, 2, "unknown operation"},
		"missing argument": {[]string{"bootstrap", "setup-plan"}, 2, "invalid arguments"},
		"missing id":       {[]string{"bootstrap", "fetch-inputs", "host", "kit"}, 2, "invalid arguments"},
		"missing flag":     {[]string{"bootstrap", "install-go", "host", "kit"}, 2, "invalid arguments"},
		"unknown host":     {[]string{"bootstrap", "setup-plan", "absent-host"}, 1, "bootstrap-profile: development artifact policy failed before acquisition: selection rejected"},
		"image flag":       {[]string{"devcontainer-image"}, 2, "--host-profile-id is required"},
		"image host":       {[]string{"devcontainer-image", "--host-profile-id", "public-ubuntu-24.04-x86_64"}, 1, "devcontainer-image: host profile must name"},
		"setup arguments":  {[]string{"devcontainer-setup", "extra"}, 2, "takes no arguments"},
		"temporal":         {[]string{"runtime-execution-ci", "one"}, 2, "an archive and a destination are required"},
		"temporal missing": {[]string{"runtime-execution-ci", "/nonexistent/archive", "/tmp/x"}, 1, "runtime-execution-ci: Temporal CLI input could not be read"},
		"tool":             {[]string{"tool"}, 2, "invalid arguments"},
		"unknown tool":     {[]string{"tool", "absent"}, 1, "devartifact: development artifact policy failed before acquisition: selection rejected"},
		"osv flags":        {[]string{"osv-scan"}, 2, "--lockfile and --report are required"},
		"osv lockfile":     {[]string{"osv-scan", "--lockfile", "/nonexistent", "--report", "r.json"}, 1, "osv-scan: tracked lockfile not found: /nonexistent"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			args := tc.args
			if args != nil {
				args = append([]string{"-repo-root", checkout}, args...)
			}
			status := run(context.Background(), args, &stdout, &stderr)
			if status != tc.status || !strings.Contains(stderr.String(), tc.stderr) {
				t.Errorf("status = %d, stderr = %q; want %d and %q", status, stderr.String(), tc.status, tc.stderr)
			}
		})
	}
}

func TestParseAcceptsIntermixedOptions(t *testing.T) {
	var ids repeated
	values, err := parse("fetch-inputs", []string{"--artifact-id", "go", "host", "--artifact-id=uv", "kit"}, 2, func(f *flag.FlagSet) { f.Var(&ids, "artifact-id", "") })
	if err != nil || strings.Join(values, ",") != "host,kit" || strings.Join(ids, ",") != "go,uv" {
		t.Errorf("parse() = %v, %v, %v", values, ids, err)
	}
	if _, err := parse("x", []string{"--unknown", "v"}, 0, nil); err == nil {
		t.Error("an unknown option was accepted")
	}
}

func TestBootstrapOperationsReachTheirOwners(t *testing.T) {
	kit := t.TempDir()
	status, stdout, stderr := runCommand("bootstrap", "inspect-profile", "public-macos-arm64")
	if status != 0 && status != 1 || !strings.HasPrefix(stdout, "[") {
		t.Errorf("inspect-profile = %d %q %q", status, stdout, stderr)
	}
	tests := map[string]struct {
		args   []string
		stderr string
	}{
		"generic local root": {[]string{"bootstrap", "generic-tools", "--local-input-root", "/nonexistent"}, "bootstrap-profile: generic-tool local input root must be a regular directory"},
		"fetch unreviewed":   {[]string{"bootstrap", "fetch-inputs", "public-ubuntu-24.04-x86_64", kit, "--artifact-id", "mcrl2"}, "bootstrap-profile: bootstrap fetch must select reviewed payload ids"},
		"install go":         {[]string{"bootstrap", "install-go", "public-ubuntu-24.04-x86_64", kit, "--go-artifact-id", "go"}, "bootstrap-profile: bootstrap Go archive differs from the validated lock"},
		"install python":     {[]string{"bootstrap", "install-python", "public-ubuntu-24.04-x86_64", kit, "--python-artifact-id", "cpython-3.14"}, "bootstrap-profile: bootstrap Python archive differs from the validated lock"},
		"install uv":         {[]string{"bootstrap", "install-uv", "public-ubuntu-24.04-x86_64", kit, "--uv-artifact-id", "uv"}, "bootstrap-profile: bootstrap uv archive differs from the validated lock"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			status, _, stderr := runCommand(tc.args...)
			if status != 1 || strings.TrimSpace(stderr) != tc.stderr {
				t.Errorf("status = %d stderr = %q; want 1 and %q", status, stderr, tc.stderr)
			}
		})
	}
	if statusOf(true) != 0 || statusOf(false) != 1 {
		t.Error("statusOf maps outcomes wrongly")
	}
}
