package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func TestReleaseCommandExitAndStreams(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		args []string
		want string
	}{
		{"missing-action", nil, "usage: releaseevidence"},
		{"unknown-action", []string{"publish"}, "usage: releaseevidence"},
		{"incomplete-verification", []string{"verify"}, "release operation requires source, tag, distribution and evidence paths"},
	} {
		t.Run(test.name, func(t *testing.T) {
			args := append([]string{"-test.run=^TestReleaseCommandProcess$", "--"}, test.args...)
			command := exec.CommandContext(t.Context(), os.Args[0], args...) // #nosec G204 G702 -- The current test executable with fixed command arguments.
			command.Env = append(os.Environ(), "RAES_RELEASE_TEST_MAIN=1")
			var stdout, stderr bytes.Buffer
			command.Stdout, command.Stderr = &stdout, &stderr
			var failure *exec.ExitError
			if err := command.Run(); !errors.As(err, &failure) || failure.ExitCode() != 2 {
				t.Fatalf("exit = %v; stderr = %q", err, stderr.String())
			}
			if stdout.Len() != 0 || !strings.Contains(stderr.String(), test.want) {
				t.Fatalf("stdout = %q, stderr = %q", stdout.String(), stderr.String())
			}
		})
	}
}

func TestReleaseCommandProcess(t *testing.T) {
	if os.Getenv("RAES_RELEASE_TEST_MAIN") != "1" {
		return
	}
	separator := slices.Index(os.Args, "--")
	if separator < 0 {
		t.Fatal("missing command argument separator")
	}
	os.Args = append([]string{"releaseevidence"}, os.Args[separator+1:]...)
	main()
}
