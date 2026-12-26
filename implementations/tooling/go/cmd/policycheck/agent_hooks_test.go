package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const (
	policyHook  = "check_policy_after_edit.sh"
	protectHook = "protect_files.sh"
	stopHook    = "verify-extra.sh"
	toolModule  = "implementations/tooling/go"
	worktreeDir = ".claude/worktrees/bg"
	nestedDir   = "nested/checkout"
	targetFile  = "tools/target.go"
)

// goRecorder replaces the Go command. It reports its arguments on standard
// error and fails, as the policy command does for a finding.
const goRecorder = "#!/bin/sh\nfor value in \"$@\"; do printf '%s\\n' \"$value\"; done >&2\nexit 1\n"

type hookResult struct {
	code           int
	stdout, stderr string
}

func hookRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func needHookTools(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the agent hooks need a POSIX shell")
	}
	for _, name := range []string{"bash", "jq", "git"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip("the agent hooks need " + name)
		}
	}
}

func hookEnvironment(project, path string) []string {
	environment := []string{"CLAUDE_PROJECT_DIR=" + project, "PATH=" + path}
	for _, value := range os.Environ() {
		if !strings.HasPrefix(value, "GIT_") && !strings.HasPrefix(value, "PATH=") && !strings.HasPrefix(value, "CLAUDE_PROJECT_DIR=") {
			environment = append(environment, value)
		}
	}
	return environment
}

func runHook(t *testing.T, name, input, project, path string) hookResult {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "bash", filepath.Join(hookRoot(t), ".claude", "hooks", name)) // #nosec G204 -- the test runs a hook of this checkout
	cmd.Env, cmd.Stdin = hookEnvironment(project, path), strings.NewReader(input)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return hookResult{cmd.ProcessState.ExitCode(), stdout.String(), stderr.String()}
}

func editEvent(t *testing.T, path string) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{"hook_event_name": "PostToolUse", "tool_name": "Edit", "tool_input": map[string]string{"file_path": path}})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func recorderPath(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go"), []byte(goRecorder), 0o700); err != nil { // #nosec G306 -- the test executes this file
		t.Fatal(err)
	}
	return dir + string(os.PathListSeparator) + os.Getenv("PATH")
}

func hookGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir}, args...)...) // #nosec G204 -- fixed test arguments
	cmd.Env = append(hookEnvironment(dir, os.Getenv("PATH")), "GIT_CONFIG_GLOBAL="+os.DevNull)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, output)
	}
}

func hookLink(t *testing.T, target, name string) {
	t.Helper()
	if err := os.Symlink(target, name); err != nil {
		t.Fatal(err)
	}
}

func hookCheckout(t *testing.T, root string) {
	t.Helper()
	for _, name := range []string{toolModule + "/cmd/policycheck/main.go", targetFile} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	hookGit(t, root, "init", "-q")
	hookLink(t, targetFile, filepath.Join(root, "relative-link.go"))
	hookLink(t, filepath.Join(root, targetFile), filepath.Join(root, "absolute-link.go"))
	hookLink(t, "tools", filepath.Join(root, "directory-link"))
}

// hookProject has a checkout below .claude/worktrees, a nested checkout and a
// checkout of another repository without the policy command.
func hookProject(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{".", worktreeDir, nestedDir} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
		hookCheckout(t, filepath.Join(root, dir))
	}
	other := filepath.Join(root, "vendor", "other")
	if err := os.MkdirAll(other, 0o700); err != nil {
		t.Fatal(err)
	}
	hookGit(t, other, "init", "-q")
	hookLink(t, filepath.Join(root, worktreeDir, targetFile), filepath.Join(root, "worktree-file-link.go"))
	hookLink(t, filepath.Join(root, worktreeDir), filepath.Join(root, "worktree-root-link"))
	hookLink(t, root, filepath.Join(root, "main-root-link"))
	hookLink(t, root, filepath.Join(root, nestedDir, "main-root-link"))
	hookLink(t, t.TempDir(), filepath.Join(root, "outside-link"))
	hookLink(t, "missing.go", filepath.Join(root, "dangling-link.go"))
	return root
}

func policyCall(root, path string) string {
	return strings.Join([]string{"-C", filepath.Join(root, toolModule), "run", "./cmd/policycheck", "-tool", "repo-policy", "-check-set", "file-local", "-repo-root", root, "--", path}, "\n") + "\n"
}

func TestEditHookChecksThePathInItsCheckout(t *testing.T) {
	needHookTools(t)
	project, path := hookProject(t), recorderPath(t)
	alias := filepath.Join(t.TempDir(), "root")
	hookLink(t, project, alias)
	worktree, nested := filepath.Join(project, worktreeDir), filepath.Join(project, nestedDir)
	for name, test := range map[string]struct{ file, root, checked string }{
		"relative":                {targetFile, project, targetFile},
		"option-like name":        {"-h", project, "-h"},
		"new directory":           {project + "/new/dir/file.go", project, "new/dir/file.go"},
		"worktree":                {worktree + "/tools/new.go", worktree, "tools/new.go"},
		"nested checkout":         {nested + "/tools/new.go", nested, "tools/new.go"},
		"root alias":              {alias + "/tools/new.go", project, "tools/new.go"},
		"relative file link":      {project + "/relative-link.go", project, targetFile},
		"absolute file link":      {worktree + "/absolute-link.go", worktree, targetFile},
		"directory link":          {project + "/directory-link/target.go", project, targetFile},
		"link to the same root":   {project + "/main-root-link/" + targetFile, project, targetFile},
		"parent traversal":        {project + "/../outside.go", project, "../outside.go"},
		"contained traversal":     {project + "/tools/../README.md", project, "tools/../README.md"},
		"sibling directory":       {project + "-sibling/README.md", project, project + "-sibling/README.md"},
		"file link out":           {project + "/worktree-file-link.go", project, project + "/worktree-file-link.go"},
		"checkout link out":       {"worktree-root-link/" + targetFile, project, project + "/worktree-root-link/" + targetFile},
		"directory link out":      {project + "/outside-link/module.go", project, project + "/outside-link/module.go"},
		"nested link to the root": {nested + "/main-root-link/" + targetFile, project, nested + "/main-root-link/" + targetFile},
		"dangling link":           {project + "/dangling-link.go", project, project + "/dangling-link.go"},
	} {
		t.Run(name, func(t *testing.T) {
			got := runHook(t, policyHook, editEvent(t, test.file), project, path)
			if want := (hookResult{1, "", policyCall(test.root, test.checked)}); got != want {
				t.Fatalf("hook = %+v, want %+v", got, want)
			}
		})
	}
	for name, input := range map[string]string{
		"another repository": editEvent(t, project+"/vendor/other/module.go"),
		"no file path":       `{"tool_input":{}}`,
	} {
		t.Run(name, func(t *testing.T) {
			if got := runHook(t, policyHook, input, project, path); got != (hookResult{}) {
				t.Fatalf("hook = %+v, want no check", got)
			}
		})
	}
}

func TestEditHookReportsPolicyFindings(t *testing.T) {
	needHookTools(t)
	root := hookRoot(t)
	for file, finding := range map[string]string{
		"README.md":                               "",
		filepath.Join(root, "README.md"):          "",
		"schemas/legacy-contract.json":            "[legacy-top-level-root] schemas/legacy-contract.json: ",
		filepath.Join(root, "..", "outside.json"): "[policy-path-unsafe] ",
	} {
		got := runHook(t, policyHook, editEvent(t, file), root, os.Getenv("PATH"))
		if finding == "" && got != (hookResult{}) || finding != "" && (got.code != 1 || !strings.Contains(got.stderr, finding)) {
			t.Errorf("%s: hook = %+v, want finding %q", file, got, finding)
		}
	}
}

func TestStopHookReportsEachPolicyFailure(t *testing.T) {
	needHookTools(t)
	got := runHook(t, stopHook, "", hookRoot(t), recorderPath(t))
	if got.code != 0 || !strings.Contains(got.stdout, "repo-policy") {
		t.Fatalf("hook = %+v, want the failed policy command on standard output", got)
	}
	got = runHook(t, stopHook, "", hookRoot(t), os.Getenv("PATH"))
	if got != (hookResult{}) {
		t.Fatalf("hook = %+v, want no failure for this checkout", got)
	}
}

func TestProtectHookBlocksSecretFiles(t *testing.T) {
	needHookTools(t)
	root := hookRoot(t)
	for name, code := range map[string]int{
		".env": 2, ".env.local": 2, "app/local_settings.py": 2, "deploy/server.key": 2, "deploy/server.pem": 2, "credentials.json": 2,
		"contracts/schemas/sdl/sdl-authoring-input-v1.json": 0, "README.md": 0,
	} {
		for _, file := range []string{name, filepath.Join(root, name)} {
			got := runHook(t, protectHook, editEvent(t, file), root, os.Getenv("PATH"))
			if got.code != code || (code == 2) != strings.HasPrefix(got.stderr, "BLOCKED: Editing "+filepath.Base(name)+" is not allowed.") {
				t.Errorf("%s: hook = %+v, want exit code %d", file, got, code)
			}
		}
	}
	if got := runHook(t, protectHook, `{"tool_input":{}}`, root, os.Getenv("PATH")); got != (hookResult{}) {
		t.Errorf("hook = %+v, want no refusal", got)
	}
}
