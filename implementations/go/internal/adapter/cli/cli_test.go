package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/spf13/pflag"
)

const (
	sentinel = "do-not-disclose-42"
	repo     = "../../../../../"
	minimal  = "name: example\nnodes:\n  server: {type: compute}\n"
)

type outcome struct {
	code           int
	stdout, stderr string
}

// run runs one leaf in dir with the arguments after the leaf path.
func run(t *testing.T, host Host, args []string, stdin string) outcome {
	t.Helper()
	for _, leaf := range Leaves(host) {
		if len(args) >= len(leaf.Path) && slices.Equal(args[:len(leaf.Path)], leaf.Path) {
			var out, errOut bytes.Buffer
			code := leaf.Run(t.Context(), args[len(leaf.Path):], Streams{In: strings.NewReader(stdin), Out: &out, Err: &errOut})
			return outcome{code: code, stdout: out.String(), stderr: errOut.String()}
		}
	}
	t.Fatalf("no leaf for %v", args)
	return outcome{}
}

// newWorkspace writes files into a new directory and returns its host.
func newWorkspace(t *testing.T, files map[string]string) Host {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		target := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return Host{Dir: dir, Release: "12.0.0", Cache: filepath.Join(t.TempDir(), "cache")}
}

func decode(t *testing.T, text string) map[string]any {
	t.Helper()
	var value map[string]any
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		t.Fatalf("stdout is not a JSON object: %v: %.200q", err, text)
	}
	return value
}

// TestLeavesAreTheRetainedCommands keeps the leaf paths that the runtime
// host composes.
func TestLeavesAreTheRetainedCommands(t *testing.T) {
	var paths []string
	for _, leaf := range Leaves(Host{}) {
		paths = append(paths, strings.Join(leaf.Path, " "))
		if leaf.Summary == "" {
			t.Errorf("%v has no summary", leaf.Path)
		}
	}
	want := []string{
		"sdl format", "sdl resolve", "sdl verify-imports", "sdl publish",
		"semantic parse", "semantic validate", "semantic normalize", "semantic resolve", "semantic compile", "semantic transform", "semantic inspect", "semantic conformance",
		"processor manifest", "processor plan", "processor reconcile", "processor satisfiability", "processor exploit-path", "conformance processor", "conformance backend",
	}
	if diff := cmp.Diff(want, paths); diff != "" {
		t.Fatal(diff)
	}
}

// TestArgumentParsingFollowsTheRetainedGrammar checks help, usage errors,
// operands between options and the -- terminator.
func TestArgumentParsingFollowsTheRetainedGrammar(t *testing.T) {
	host := newWorkspace(t, map[string]string{"-input.yaml": minimal, "input.yaml": minimal})
	for _, c := range []struct {
		args []string
		code int
	}{
		{[]string{"sdl", "format", "--help"}, 0},
		{[]string{"sdl", "format", "-h"}, 2},
		{[]string{"sdl", "format"}, 2},
		{[]string{"sdl", "format", "input.yaml", "extra.yaml"}, 2},
		{[]string{"sdl", "format", "--unknown", "input.yaml"}, 2},
		{[]string{"sdl", "format", "-check", "input.yaml"}, 2},
		{[]string{"sdl", "format", "input.yaml", "--check"}, 1},
		{[]string{"sdl", "format", "--", "-input.yaml"}, 0},
		{[]string{"sdl", "format", "absent.yaml"}, 2},
		{[]string{"processor", "manifest", "extra"}, 2},
	} {
		got := run(t, host, c.args, "")
		if got.code != c.code {
			t.Errorf("%v: status %d, want %d: %s", c.args, got.code, c.code, got.stderr)
		}
		if c.code == 2 && !strings.Contains(got.stderr, "Usage: raes ") {
			t.Errorf("%v: usage error without usage: %q", c.args, got.stderr)
		}
	}
	if got := run(t, host, []string{"sdl", "format", "--help"}, ""); !strings.HasPrefix(got.stdout, "Usage: raes sdl format [OPTIONS] PATH") {
		t.Errorf("help = %q", got.stdout)
	}
}

// TestUnexpectedFailureExitsSeventy covers the issue #1678 command boundary:
// a panic gives status 70 and one value-free record on the host logger.
func TestUnexpectedFailureExitsSeventy(t *testing.T) {
	var records bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&records, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	leaf := Host{}.leaf(spec{path: []string{"sdl", "format"}, summary: "probe", define: func(*pflag.FlagSet) func(context.Context, call) int {
		return func(context.Context, call) int { panic(sentinel) }
	}})
	var out, errOut bytes.Buffer
	if code := leaf.Run(context.Background(), nil, Streams{Out: &out, Err: &errOut}); code != UnexpectedStatus {
		t.Fatalf("status = %d", code)
	}
	if out.Len() != 0 || errOut.Len() != 0 || strings.Count(records.String(), "\n") != 1 || strings.Contains(records.String(), sentinel) {
		t.Fatalf("stdout %q, stderr %q, records %q", out.String(), errOut.String(), records.String())
	}
}

// TestFindSolverPrefersTheVariableThenPath checks the standard Go lookup.
func TestFindSolverPrefersTheVariableThenPath(t *testing.T) {
	t.Setenv(solverVariable, "/opt/z3/bin/z3")
	if got, err := FindSolver(); err != nil || got != "/opt/z3/bin/z3" {
		t.Fatalf("FindSolver() = %q, %v", got, err)
	}
	dir := t.TempDir()
	executable := filepath.Join(dir, "z3")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\n"), 0o500); err != nil { //nolint:gosec // The lookup needs an executable file.
		t.Fatal(err)
	}
	t.Setenv(solverVariable, "")
	t.Setenv("PATH", dir)
	if got, err := FindSolver(); err != nil || got != executable {
		t.Fatalf("FindSolver() = %q, %v", got, err)
	}
	t.Setenv("PATH", t.TempDir())
	if _, err := FindSolver(); err == nil {
		t.Fatal("FindSolver() found no executable without an error")
	}
}

// TestSatisfiabilityReportsAMissingSolver keeps a value-free refusal.
func TestSatisfiabilityReportsAMissingSolver(t *testing.T) {
	host := newWorkspace(t, map[string]string{"input.yaml": minimal})
	host.Solver = func() (string, error) { return "", errors.New(sentinel) }
	got := run(t, host, []string{"processor", "satisfiability", "input.yaml"}, "")
	if got.code != 1 || got.stdout != "" || !strings.Contains(got.stderr, "RAES_Z3") || strings.Contains(got.stderr, sentinel) {
		t.Fatalf("outcome = %+v", got)
	}
}

// TestUnadmittedSolverIsAnOperationalRefusal names the failure kind only.
func TestUnadmittedSolverIsAnOperationalRefusal(t *testing.T) {
	host := newWorkspace(t, map[string]string{"input.yaml": minimal})
	host.Solver = func() (string, error) { return "relative/" + sentinel, nil }
	got := run(t, host, []string{"processor", "satisfiability", "input.yaml"}, "")
	if got.code != 1 || got.stderr != "error: satisfiability analysis could not run (solver-identity)\n" {
		t.Fatalf("outcome = %+v", got)
	}
}
