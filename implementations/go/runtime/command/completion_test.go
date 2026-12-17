package command

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/command/authoring"
)

func TestCompletionFlagsPreserveShowAndInstall(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/bin/bash")
	t.Setenv("_RAES_COMPLETE", "")
	var out, diagnostics bytes.Buffer
	streams := authoring.Streams{Out: &out, Err: &diagnostics}
	if status := Run(t.Context(), []string{"--show-completion"}, streams, "1.2.3"); status != 0 || !strings.Contains(out.String(), "complete -o default") {
		t.Fatalf("show: status=%d, output=%q, diagnostics=%q", status, out.String(), diagnostics.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".bashrc")); !os.IsNotExist(err) {
		t.Fatalf("show wrote shell configuration: %v", err)
	}
	for range 2 {
		out.Reset()
		if status := Run(t.Context(), []string{"--install-completion"}, streams, "1.2.3"); status != 0 {
			t.Fatalf("install: status=%d, diagnostics=%q", status, diagnostics.String())
		}
	}
	rc, err := os.ReadFile(filepath.Join(home, ".bashrc")) //nolint:gosec // This path is inside the test temporary home.
	if err != nil || strings.Count(string(rc), "source '") != 1 {
		t.Fatalf("install was not idempotent: %q, %v", rc, err)
	}
	script, err := os.ReadFile(filepath.Join(home, ".bash_completions", "raes.sh")) //nolint:gosec // This path is inside the test temporary home.
	if err != nil || !strings.Contains(string(script), "_RAES_COMPLETE") {
		t.Fatalf("installed script: %q, %v", script, err)
	}
}

func TestCompletionPathsRemainLiteralAndDoNotExecuteLeaf(t *testing.T) {
	dir := t.TempDir()
	name := "source ';$(touch sentinel)*.yaml"
	if err := os.WriteFile(filepath.Join(dir, name), []byte("not valid SDL"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "source\nunsafe.yaml"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("_RAES_COMPLETE", "complete_bash")
	var out, diagnostics bytes.Buffer
	status := Run(t.Context(), []string{"sdl", "format", filepath.Join(dir, "source")}, authoring.Streams{Out: &out, Err: &diagnostics}, "1.2.3")
	if status != 0 || out.String() != filepath.Join(dir, name)+"\n" || diagnostics.Len() != 0 {
		t.Fatalf("path completion: status=%d output=%q diagnostics=%q", status, out.String(), diagnostics.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "sentinel")); !os.IsNotExist(err) {
		t.Fatalf("candidate was evaluated: %v", err)
	}
}

func TestBashCompletionScriptPassesQuotedWordsWithoutEvaluation(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is unavailable")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "raes"), []byte("#!/bin/bash\nprintf '%s\\n' \"${@: -1}\"\n"), 0o700); err != nil { //nolint:gosec // The temporary shell fixture must be executable.
		t.Fatal(err)
	}
	script := completionScript("bash") + `
COMP_WORDS=(raes semantic parse 'some file;$(touch sentinel)*')
COMP_CWORD=3
_raes_completion
printf '%s\n' "${COMPREPLY[@]}"
`
	cmd := exec.CommandContext(t.Context(), "bash", "--noprofile", "--norc")
	cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	cmd.Dir, cmd.Stdin = dir, strings.NewReader(script)
	actual, err := cmd.CombinedOutput()
	if err != nil || string(actual) != "some file;$(touch sentinel)*\n" {
		t.Fatalf("script: %v, %q", err, actual)
	}
	if _, err := os.Stat(filepath.Join(dir, "sentinel")); !os.IsNotExist(err) {
		t.Fatalf("shell evaluated candidate: %v", err)
	}
}

func TestCommandRegistryRejectsCollisionsAndOwnsItsDescriptions(t *testing.T) {
	leaves := Commands()
	for _, bad := range [][]authoring.Command{
		{leaves[1], leaves[1]},
		{leaves[1], {Path: append(append([]string{}, leaves[1].Path...), "child"), Run: leaves[1].Run}},
		{{Path: []string{""}, Run: leaves[1].Run}},
		{{Path: []string{"missing"}}},
		{{Parameters: []authoring.Parameter{{Options: []string{"--help"}}}}},
	} {
		if err := validateCommands(bad); err == nil {
			t.Fatal("accepted colliding or invalid registry")
		}
	}
	leaves[0].Parameters[1].Choices[0] = "changed"
	if Commands()[0].Parameters[1].Choices[0] != "DEBUG" {
		t.Fatal("registry descriptions alias another caller")
	}
}

func TestCompletionUnsupportedShellAndOutputFailure(t *testing.T) {
	t.Setenv("_RAES_COMPLETE", "")
	t.Setenv("SHELL", "/bin/unsupported-shell")
	var out, diagnostics bytes.Buffer
	status := Run(t.Context(), []string{"--show-completion"}, authoring.Streams{Out: &out, Err: &diagnostics}, "1.2.3")
	if status != 1 || !strings.Contains(diagnostics.String(), "not supported") {
		t.Fatalf("unsupported shell: %d %q", status, diagnostics.String())
	}
	t.Setenv("SHELL", "/bin/bash")
	if status := Run(t.Context(), []string{"--show-completion"}, authoring.Streams{Out: brokenOutput{}, Err: &diagnostics}, "1.2.3"); status != 70 {
		t.Fatalf("output status=%d", status)
	}
}

func TestCompletionUsesCommandsOptionsAndChoices(t *testing.T) {
	t.Setenv("_RAES_COMPLETE", "complete_bash")
	for _, row := range []struct{ words, index, want string }{
		{"raes sem", "1", "semantic"},
		{"raes semantic tr", "2", "transform"},
		{"raes semantic transform --tr", "3", "--transform"},
		{"raes semantic transform --transform can", "4", "canonical"},
		{"raes --log-level DE", "2", "DEBUG"},
	} {
		t.Setenv("COMP_WORDS", row.words)
		t.Setenv("COMP_CWORD", row.index)
		var out, diagnostics bytes.Buffer
		status := Run(t.Context(), nil, authoring.Streams{Out: &out, Err: &diagnostics}, "1.2.3")
		if status != 0 || !strings.Contains(out.String(), row.want) {
			t.Errorf("%q: status=%d, output=%q, diagnostics=%q", row.words, status, out.String(), diagnostics.String())
		}
	}
}
