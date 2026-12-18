package verification

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeHookRejectsWorktreeSelectionModes(t *testing.T) {
	for _, option := range []string{"-all-files", "-base-rev=HEAD"} {
		var stderr bytes.Buffer
		if code := Run(t.Context(), []string{laneCommitHook, option}, strings.NewReader(""), io.Discard, &stderr); code != 2 {
			t.Fatalf("commit hook silently accepted worktree selection %s: %d", option, code)
		}
	}
}

func TestDeliveredHookPreservesAlternateIndexAndPartialStaging(t *testing.T) {
	root := fixture(t)
	hook, err := os.ReadFile("../../../hooks/pre-commit")
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "pre-commit")
	if writeErr := os.WriteFile(script, hook, 0o700); writeErr != nil { // #nosec G306 G703 -- This isolated test hook must be owner-executable and its path is private.
		t.Fatal(writeErr)
	}
	worker, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	write(t, bin, "goverify", "#!/bin/sh\nset -eu\nexec \"$RAES_HOOK_TEST_WORKER\" -test.run=^TestNativeHookWorker$ -- \"$@\"\n")
	if modeErr := os.Chmod(filepath.Join(bin, "goverify"), 0o700); modeErr != nil { // #nosec G302 -- This private test shim must be owner-executable.
		t.Fatal(modeErr)
	}
	write(t, bin, "go", "#!/bin/sh\nexit 97\n")
	if modeErr := os.Chmod(filepath.Join(bin, "go"), 0o700); modeErr != nil { // #nosec G302 -- The fixture refuses any compilation from unstaged checker source.
		t.Fatal(modeErr)
	}
	alternate := filepath.Join(root, ".git", "alternate-index")
	indexCommand := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...) // #nosec G204 G702 -- Fixed fixture Git operations, with no external input or shell.
		cmd.Dir = root
		cmd.Env = append(commandEnvironment(), "GIT_INDEX_FILE="+alternate)
		if output, runErr := cmd.CombinedOutput(); runErr != nil {
			t.Fatalf("index setup failed: %v %s", runErr, output)
		}
	}
	indexCommand("read-tree", "HEAD")
	write(t, root, "only in alternate.json", "{bad\n")
	indexCommand("add", "only in alternate.json")
	write(t, root, "only in alternate.json", "{}\n")
	cmd := exec.CommandContext(t.Context(), "bash", script) // #nosec G204 G702 -- The checked-in hook is copied to an isolated test directory.
	cmd.Dir = root
	cmd.Env = append(commandEnvironment(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"GIT_INDEX_FILE="+alternate, "RAES_HOOK_TEST_WORKER="+worker,
		"RAES_HOOK_GITLEAKS_BINARY="+os.Getenv("RAES_HOOK_GITLEAKS_BINARY"),
		"RAES_HOOK_GITLEAKS_CONFIG="+os.Getenv("RAES_HOOK_GITLEAKS_CONFIG"))
	output, runErr := cmd.CombinedOutput()
	if exit, ok := errors.AsType[*exec.ExitError](runErr); !ok || exit.ExitCode() != 1 || !strings.Contains(string(output), "json-syntax") {
		t.Fatalf("alternate staged defect was missed: %v %s", runErr, output)
	}
	data, err := os.ReadFile(filepath.Join(root, "only in alternate.json")) // #nosec G304 G703 -- Read the fixed fixture file to prove the hook preserved its bytes.
	if err != nil || string(data) != "{}\n" {
		t.Fatal("hook overwrote unstaged bytes", err)
	}
}

func TestNativeHookWorker(t *testing.T) {
	if os.Getenv("RAES_HOOK_TEST_WORKER") == "" {
		return
	}
	for i, arg := range os.Args {
		if arg == "--" {
			os.Exit(Run(t.Context(), os.Args[i+1:], os.Stdin, os.Stdout, os.Stderr))
		}
	}
	t.Fatal("missing worker arguments")
}

func TestNativeHookRequiresReviewedExternalScanner(t *testing.T) {
	for _, defect := range []string{"missing", "candidate binary", "candidate config", "symlink"} {
		t.Run(defect, func(t *testing.T) {
			root := fixture(t)
			write(t, root, "selected.txt", "public content\n")
			git(t, root, "add", "selected.txt")
			switch defect {
			case "missing":
				t.Setenv("RAES_HOOK_GITLEAKS_BINARY", "")
			case "candidate binary":
				t.Setenv("RAES_HOOK_GITLEAKS_BINARY", filepath.Join(root, "selected.txt"))
			case "candidate config":
				t.Setenv("RAES_HOOK_GITLEAKS_CONFIG", filepath.Join(root, ".gitleaks.toml"))
			case "symlink":
				link := filepath.Join(t.TempDir(), "config")
				if err := os.Symlink(os.Getenv("RAES_HOOK_GITLEAKS_CONFIG"), link); err != nil {
					t.Fatal(err)
				}
				t.Setenv("RAES_HOOK_GITLEAKS_CONFIG", link)
			}
			got := invokeArgs(t, []string{laneCommitHook, "-repo-root", root})
			expectStage(t, got, "gitleaks", statusError)
		})
	}
}

func TestNativeHookUsesLocalProvisioningWithoutIncludes(t *testing.T) {
	root := fixture(t)
	binary, config := os.Getenv("RAES_HOOK_GITLEAKS_BINARY"), os.Getenv("RAES_HOOK_GITLEAKS_CONFIG")
	git(t, root, "config", "--local", "raes.hookGitleaksBinary", binary)
	git(t, root, "config", "--local", "raes.hookGitleaksConfig", config)
	t.Setenv("RAES_HOOK_GITLEAKS_BINARY", "")
	t.Setenv("RAES_HOOK_GITLEAKS_CONFIG", "")
	gotBinary, gotConfig, err := reviewedHookScanner(t.Context(), root)
	if err != nil || gotBinary != binary || gotConfig != config {
		t.Fatal("local provisioning was not retained", err)
	}
	write(t, root, "candidate.inc", "[raes]\n hookGitleaksBinary = /candidate\n")
	git(t, root, "config", "--local", "include.path", filepath.Join(root, "candidate.inc"))
	gotBinary, _, err = reviewedHookScanner(t.Context(), root)
	if err != nil || gotBinary != binary {
		t.Fatal("candidate include changed scanner identity", err)
	}
}
