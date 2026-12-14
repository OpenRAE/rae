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

func TestCaptureCommandExitAndStreams(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		args []string
		want string
	}{
		{"missing-action", nil, "usage: researchcapture"},
		{"unknown-family", []string{"verify", "unknown-family"}, "unknown research evidence family"},
	} {
		t.Run(test.name, func(t *testing.T) {
			args := append([]string{"-test.run=^TestCaptureCommandProcess$", "--"}, test.args...)
			command := exec.CommandContext(t.Context(), os.Args[0], args...) // #nosec G204 G702 -- The current test executable with fixed command arguments.
			command.Env = append(os.Environ(), "RAES_CAPTURE_TEST_MAIN=1")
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

func TestCaptureCommandProcess(t *testing.T) {
	if os.Getenv("RAES_CAPTURE_TEST_MAIN") != "1" {
		return
	}
	separator := slices.Index(os.Args, "--")
	if separator < 0 {
		t.Fatal("missing command argument separator")
	}
	os.Args = append([]string{"researchcapture"}, os.Args[separator+1:]...)
	main()
}
