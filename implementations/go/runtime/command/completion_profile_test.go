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

func TestCompletionInstallsZshAndFishIdempotently(t *testing.T) {
	for _, row := range []struct{ shell, script, rc, registration string }{
		{"zsh", ".zfunc/_raes", ".zshrc", "autoload -Uz compinit"},
		{"fish", ".config/fish/completions/raes.fish", "", ""},
	} {
		t.Run(row.shell, func(t *testing.T) {
			assertPosixCompletionInstall(t, row.shell, row.script, row.rc, row.registration)
		})
	}
}

func TestPowerShellCompletionUsesTheShellReportedProfile(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("the shell fixture requires sh")
	}
	for _, shell := range []string{powershellShell, pwshShell, ""} {
		t.Run(shell, func(t *testing.T) {
			assertPowerShellCompletionInstall(t, shell)
		})
	}
}

func TestCompletionInstallationReportsFilesystemAndOutputFailures(t *testing.T) {
	for _, obstruction := range []string{"home", "script", "configuration"} {
		t.Run(obstruction, func(t *testing.T) {
			assertCompletionInstallFailure(t, obstruction)
		})
	}
	t.Setenv("HOME", "")
	t.Setenv("SHELL", "bash")
	var diagnostics bytes.Buffer
	if status := Run(t.Context(), []string{installCompletionOption}, authoring.Streams{Err: &diagnostics}, "1.2.3"); status != 1 {
		t.Fatalf("missing home: status=%d", status)
	}
	t.Setenv("HOME", t.TempDir())
	if status := Run(t.Context(), []string{installCompletionOption}, authoring.Streams{Out: brokenOutput{}}, "1.2.3"); status != 70 {
		t.Fatalf("successful installation output failure: status=%d", status)
	}
	t.Setenv("SHELL", "unsupported")
	if status := Run(t.Context(), []string{showCompletionOption}, authoring.Streams{Err: brokenOutput{}}, "1.2.3"); status != 70 {
		t.Fatalf("unsupported shell output failure: status=%d", status)
	}
}

func assertPosixCompletionInstall(t *testing.T, shell, scriptPath, rcPath, registration string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/bin/"+shell)
	t.Setenv("_RAES_COMPLETE", "")
	for range 2 {
		var out, diagnostics bytes.Buffer
		if status := Run(t.Context(), []string{installCompletionOption}, authoring.Streams{Out: &out, Err: &diagnostics}, "1.2.3"); status != 0 || diagnostics.Len() != 0 {
			t.Fatalf("install: status=%d output=%q diagnostics=%q", status, out.String(), diagnostics.String())
		}
	}
	script, err := os.ReadFile(filepath.Join(home, filepath.FromSlash(scriptPath))) //nolint:gosec // The path is in the test-owned home.
	if err != nil || !strings.Contains(string(script), "_RAES_COMPLETE") {
		t.Fatalf("completion script: %q, %v", script, err)
	}
	if rcPath != "" {
		rc, err := os.ReadFile(filepath.Join(home, rcPath)) //nolint:gosec // The path is in the test-owned home.
		if err != nil || strings.Count(string(rc), registration) != 1 {
			t.Fatalf("registration: %q, %v", rc, err)
		}
	}
}

func assertPowerShellCompletionInstall(t *testing.T, shell string) {
	t.Helper()
	directory := t.TempDir()
	profile := filepath.Join(directory, "profile.ps1")
	for _, name := range []string{powershellShell, pwshShell} {
		script := "#!/bin/sh\nprintf '%s' \"$RAES_TEST_COMPLETION_PROFILE\"\n"
		if err := os.WriteFile(filepath.Join(directory, name), []byte(script), 0o700); err != nil { //nolint:gosec // The synthetic shell fixture must be executable.
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", directory+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HOME", directory)
	t.Setenv("SHELL", shell)
	t.Setenv("PSModulePath", "test-shell")
	t.Setenv("_RAES_COMPLETE", "")
	t.Setenv("RAES_TEST_COMPLETION_PROFILE", profile)
	for range 2 {
		var out, diagnostics bytes.Buffer
		if status := Run(t.Context(), []string{installCompletionOption}, authoring.Streams{Out: &out, Err: &diagnostics}, "1.2.3"); status != 0 || diagnostics.Len() != 0 {
			t.Fatalf("install: status=%d output=%q diagnostics=%q", status, out.String(), diagnostics.String())
		}
	}
	got, err := os.ReadFile(profile) //nolint:gosec // The shell reports the test-owned profile path above.
	if err != nil || strings.Count(string(got), "Register-ArgumentCompleter") != 1 {
		t.Fatalf("profile: %q, %v", got, err)
	}
	t.Setenv("RAES_TEST_COMPLETION_PROFILE", "relative.ps1")
	var diagnostics bytes.Buffer
	if status := Run(t.Context(), []string{installCompletionOption}, authoring.Streams{Err: &diagnostics}, "1.2.3"); status != 1 {
		t.Fatalf("relative profile accepted: status=%d", status)
	}
}

func assertCompletionInstallFailure(t *testing.T, obstruction string) {
	t.Helper()
	home := t.TempDir()
	switch obstruction {
	case "home":
		home = filepath.Join(home, "file")
		if err := os.WriteFile(home, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	case "script":
		if err := os.MkdirAll(filepath.Join(home, ".bash_completions", "raes.sh"), 0o700); err != nil {
			t.Fatal(err)
		}
	case "configuration":
		if err := os.Mkdir(filepath.Join(home, ".bashrc"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "bash")
	t.Setenv("_RAES_COMPLETE", "")
	var diagnostics bytes.Buffer
	if status := Run(t.Context(), []string{installCompletionOption}, authoring.Streams{Err: &diagnostics}, "1.2.3"); status != 1 || diagnostics.String() != "Could not install shell completion.\n" {
		t.Fatalf("installation failure: status=%d diagnostics=%q", status, diagnostics.String())
	}
	if status := Run(t.Context(), []string{installCompletionOption}, authoring.Streams{Err: brokenOutput{}}, "1.2.3"); status != 70 {
		t.Fatalf("diagnostic output failure: status=%d", status)
	}
}

func TestPowerShellProfileQueryFailureKeepsForeignOutputPrivate(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("the shell fixture requires sh")
	}
	directory := t.TempDir()
	script := "#!/bin/sh\nprintf '%s' 'private shell diagnostic' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(directory, pwshShell), []byte(script), 0o700); err != nil { //nolint:gosec // The synthetic shell fixture must be executable.
		t.Fatal(err)
	}
	t.Setenv("PATH", directory+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HOME", directory)
	t.Setenv("SHELL", pwshShell)
	t.Setenv("_RAES_COMPLETE", "")
	var out, diagnostics bytes.Buffer
	if status := Run(t.Context(), []string{installCompletionOption}, authoring.Streams{Out: &out, Err: &diagnostics}, "1.2.3"); status != 1 || out.Len() != 0 || diagnostics.String() != "Could not install shell completion.\n" {
		t.Fatalf("profile query failure: status=%d output=%q diagnostics=%q", status, out.String(), diagnostics.String())
	}
}

func TestPowerShellProfileRejectsMissingAndUnsupportedExecutables(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, shell := range []string{powershellShell, pwshShell, "unsupported"} {
		output, err := powershellProfile(t.Context(), shell)
		if err == nil || len(output) != 0 {
			t.Fatalf("shell %q: output=%q error=%v", shell, output, err)
		}
	}
}
