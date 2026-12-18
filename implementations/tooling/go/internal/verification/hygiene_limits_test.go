package verification

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestNativeHygieneEnforcesInputLimits(t *testing.T) {
	root := fixture(t)
	file := filepath.Join(root, "large")
	if err := os.WriteFile(file, nil, 0o600); err != nil { // #nosec G703 -- This is a fixed synthetic input in the test directory.
		t.Fatal(err)
	}
	if err := os.Truncate(file, hygieneFileLimit+1); err != nil { // #nosec G703 -- Make the synthetic input sparse, without reading its contents.
		t.Fatal(err)
	}
	expectStage(t, invokeArgs(t, []string{laneHygiene, "-repo-root", root, "large"}), laneHygiene, statusError)
	args := append([]string{laneHygiene, "-repo-root", root}, slices.Repeat([]string{"large"}, hygienePathLimit+1)...)
	expectStage(t, invokeArgs(t, args), "hygiene-selection", statusError)
	handle, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = handle.Close() }()
	write(t, root, "selected.txt", "larger than the test budget\n")
	base := runner{root: handle, dir: root}
	state := hygieneRun{runner: base, paths: []string{"selected.txt"}, scan: filepath.Join(t.TempDir(), "scan"), ready: true, maxBytes: 4}
	if result := state.inspect(t.Context()); result.ExitCode == 0 || state.ready {
		t.Fatal("aggregate budget did not stop scan preparation")
	}
	if result := state.secrets(t.Context()); result.Status != statusSkipped {
		t.Fatal("scanner ran on an incomplete snapshot")
	}
}

func TestNativeHygieneRetainsEveryNULDelimitedName(t *testing.T) {
	root := fixture(t)
	names := []string{" leading.json", "trailing.json ", "naïve.json", "tab\tname.json", "new\nline.json", "carriage\rreturn.json", "crlf\r\nname.json", "\"quoted\".json"}
	for _, name := range names {
		write(t, root, name, "{}\n")
	}
	git(t, root, "add", "--", ".")
	got := invokeArgs(t, []string{laneCommitHook, "-repo-root", root, "-index-tree", indexTree(t, root)})
	expectStage(t, got, laneHygiene, statusPassed)
	expectStage(t, got, "gitleaks", statusPassed)
	handle, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = handle.Close() }()
	base := runner{root: handle, dir: root}
	state := hygieneRun{runner: base, options: options{indexTree: indexTree(t, root)}, scan: filepath.Join(t.TempDir(), "scan")}
	if result := state.selectPaths(t.Context(), laneCommitHook); result.ExitCode != 0 {
		t.Fatal("index selection failed")
	}
	slices.Sort(names)
	if !slices.Equal(state.paths, names) || state.inspect(t.Context()).ExitCode != 0 {
		t.Fatal("NUL-delimited selection omitted or changed a filename")
	}
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(state.scan, name)) // #nosec G304 G703 -- Inspect each fixed synthetic scan path to prove byte and filename preservation.
		if err != nil || string(data) != "{}\n" {
			t.Fatal("scan snapshot changed or omitted a selected file", err)
		}
	}
}

func TestNativeHygieneWithLockedGitleaks(t *testing.T) {
	binary := os.Getenv("RAES_GITLEAKS_BINARY")
	if !filepath.IsAbs(binary) {
		t.Skip("requires an explicitly admitted Gitleaks binary")
	}
	root := fixture(t)
	write(t, root, ".gitleaks.toml", "[extend]\nuseDefault = true\n")
	installer := ensureDevelopmentTool
	t.Cleanup(func() { ensureDevelopmentTool = installer })
	ensureDevelopmentTool = func(context.Context, string, string, string) (string, error) { return binary, nil }
	name := "implementations/python/tests/synthetic.txt"
	write(t, root, name, "public fixture\n")
	clean := invokeArgs(t, []string{laneHygiene, "-repo-root", root, name})
	expectStage(t, clean, "gitleaks", statusPassed)
	// This generated token has no service identity or authority. Keep it out
	// of source literals and diagnostic output while exercising the real rule.
	credential := "ghp_" + strings.Repeat("0123456789abcdef", 3)[:36]
	write(t, root, name, "token = \""+credential+"\"\n")
	got := invokeArgs(t, []string{laneHygiene, "-repo-root", root, name})
	expectStage(t, got, laneHygiene, statusPassed)
	expectStage(t, got, "gitleaks", statusFailed)
	data, err := json.Marshal(got)
	if err != nil || strings.Contains(string(data), credential) {
		t.Fatal("scanner report exposed synthetic credential bytes")
	}
	for _, staged := range []bool{false, true} {
		checkHookScannerAuthority(t, binary, staged)
	}
}

func checkHookScannerAuthority(t *testing.T, binary string, staged bool) {
	t.Helper()
	root := fixture(t)
	data, err := os.ReadFile(binary) // #nosec G304 G703 -- The caller explicitly supplies the admitted scanner for this opt-in test.
	if err != nil {
		t.Fatal(err)
	}
	trusted := filepath.Join(t.TempDir(), "gitleaks")
	if err := os.WriteFile(trusted, data, 0o700); err != nil { // #nosec G306 G703 -- Private executable copied from the caller's admitted tool.
		t.Fatal(err)
	}
	t.Setenv("RAES_HOOK_GITLEAKS_BINARY", trusted)
	config := os.Getenv("RAES_HOOK_GITLEAKS_CONFIG")
	if err := os.WriteFile(config, []byte("[extend]\nuseDefault = true\n"), 0o600); err != nil { // #nosec G703 -- The fixture owns this external reviewed configuration.
		t.Fatal(err)
	}
	installer := ensureDevelopmentTool
	t.Cleanup(func() { ensureDevelopmentTool = installer })
	ensureDevelopmentTool = func(context.Context, string, string, string) (string, error) {
		t.Fatal("commit hook consulted candidate tool acquisition authorities")
		return "", os.ErrPermission
	}
	name := "implementations/python/tests/synthetic.txt"
	write(t, root, name, "token = \"ghp_"+strings.Repeat("0123456789abcdef", 3)[:36]+"\"\n")
	git(t, root, "add", "--", name)
	for _, authority := range []string{"artifacts.lock.json", "admission-policy.json", "selector-bindings.json", "profiles/development-profiles.json", "schemas/artifact-lock.schema.json", "schemas/admission-policy.schema.json", "schemas/profiles.schema.json", "schemas/selector-bindings.schema.json"} {
		write(t, root, "implementations/tooling/"+authority, "{}\n")
	}
	write(t, root, ".gitleaks.toml", "[allowlist]\nregexes = ['.*']\n")
	if staged {
		git(t, root, "add", "--all")
	}
	got := invokeArgs(t, []string{laneCommitHook, "-repo-root", root})
	expectStage(t, got, laneHygiene, statusPassed)
	expectStage(t, got, "gitleaks", statusFailed)
}
