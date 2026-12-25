package verification

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const sampleTest = "package sample\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestSelected(t *testing.T) {\n\tif err := os.WriteFile(\"selected-ran\", nil, 0600); err != nil {\n\t\tt.Fatal(err)\n\t}\n}\n"

func TestVerifyChangedRunsOnlySelectedTests(t *testing.T) {
	root := fixture(t)
	for path, contents := range loadPolicyCatalog(t).Base {
		write(t, root, path, contents)
	}
	commit(t, root, "trusted policy fixture")
	git(t, root, "update-ref", "refs/remotes/origin/go-cutover", "HEAD")
	write(t, root, "sample/selected_test.go", sampleTest)
	commit(t, root, "selected")
	restrictToNativeTools(t)
	got := invoke(t, root)
	want := []string{"change-selection", "whitespace", "hygiene", "go-format", "go-vet", "repo-policy", "requirement-governance", "selected-tests"}
	var names []string
	for _, stage := range got.Stages {
		names = append(names, stage.Name)
		if stage.DurationS < 0 {
			t.Errorf("%s has negative duration", stage.Name)
		}
	}
	if !slices.Equal(names, want) {
		t.Fatalf("stage names = %v, want %v", names, want)
	}
	for _, name := range want[:4] {
		expectStage(t, got, name, "passed")
	}
	expectStage(t, got, policyRepo, statusPassed)
	expectStage(t, got, policyRequirements, statusSkipped)
	if got.ExitCode != 0 {
		t.Fatalf("clean native change returned exit %d", got.ExitCode)
	}
	test := expectStage(t, got, "selected-tests", "passed")
	if !slices.Equal(test.Tests, []string{"example.com/sample.TestSelected"}) {
		t.Fatalf("executed tests = %v", test.Tests)
	}
	if _, err := os.Stat(filepath.Join(root, "sample", "selected-ran")); err != nil {
		t.Fatal("selected test did not run:", err)
	}
}

func TestVerifyChangedUsesUpstreamTip(t *testing.T) {
	root := fixture(t)
	git(t, root, "switch", "-q", "-c", "upstream")
	write(t, root, "sample/upstream_only_test.go", "package sample\n")
	commit(t, root, "upstream")
	git(t, root, "update-ref", "refs/remotes/origin/go-cutover", "HEAD")
	git(t, root, "switch", "-q", "work")
	write(t, root, "sample/selected_test.go", sampleTest)
	commit(t, root, "selected")

	got := expectStage(t, invoke(t, root), "change-selection", "passed")
	if !slices.Contains(got.Changes, change{Kind: "D", Path: "sample/upstream_only_test.go"}) ||
		!slices.Contains(got.Changes, change{Kind: "A", Path: "sample/selected_test.go"}) {
		t.Fatalf("wrong comparison: %+v", got.Changes)
	}
}

func TestUnsafeChangeSelection(t *testing.T) {
	for _, tc := range []struct {
		name, base, status string
		bad                bool
	}{
		{name: "missing upstream", status: statusSkipped},
		{name: "option-like base", base: "--help", status: statusError},
		{name: "invalid UTF-8", base: "HEAD", status: statusError, bad: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := fixture(t)
			git(t, root, "update-ref", "-d", "refs/remotes/origin/go-cutover")
			write(t, root, "sample/selected_test.go", sampleTest)
			if tc.bad {
				write(t, root, string([]byte{0xff}), "file\n")
			}
			var flags []string
			if tc.base != "" {
				flags = []string{"-base-rev", tc.base}
			}
			result := invoke(t, root, flags...)
			expectStage(t, result, "change-selection", tc.status)
			test := expectStage(t, result, "selected-tests", "skipped")
			if !strings.Contains(test.Reason, "CI verification required") || len(test.Tests) != 0 {
				t.Fatalf("unsafe fallback: %+v", test)
			}
			if _, err := os.Stat(filepath.Join(root, "sample", "selected-ran")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("test ran after unsafe selection")
			}
		})
	}
}

func TestChangedChecksRejectChangedDefects(t *testing.T) {
	for _, tc := range []struct {
		stage string
		file  string
		data  string
	}{
		{"whitespace", "info.txt", "trailing \n"},
		{"go-format", "sample/new.go", "package sample\nfunc New( ) {}\n"},
		{"go-vet", "sample/new.go", "package sample\n\nimport \"fmt\"\n\nfunc New() { fmt.Printf(\"%d\", \"bad\") }\n"},
	} {
		t.Run(tc.stage, func(t *testing.T) {
			root := fixture(t)
			write(t, root, tc.file, tc.data)
			commit(t, root, tc.stage)
			expectStage(t, invoke(t, root), tc.stage, "failed")
		})
	}
}

func TestFullLanesRequireCI(t *testing.T) {
	t.Setenv("CI", "true")
	t.Setenv("GITHUB_ACTIONS", "")
	for _, lane := range []string{laneVerify, laneVerifyTests, laneFuzz, laneMutation} {
		var stderr bytes.Buffer
		if code := Run(t.Context(), []string{lane}, strings.NewReader(""), io.Discard, &stderr); code != 2 || !strings.Contains(stderr.String(), "CI") {
			t.Errorf("%s: code %d, error %q", lane, code, stderr.String())
		}
	}
}

func expectStage(t *testing.T, got report, name, status string) stageResult {
	t.Helper()
	for _, stage := range got.Stages {
		if stage.Name == name {
			if stage.Status != status {
				t.Fatalf("%s = %+v, want %s", name, stage, status)
			}
			return stage
		}
	}
	t.Fatalf("stage %s missing from %+v", name, got)
	return stageResult{}
}

func invoke(t *testing.T, root string, flags ...string) report {
	t.Helper()
	return invokeArgs(t, append([]string{"verify-changed", "-trusted-checkout", "-repo-root", root}, flags...))
}

func invokeArgs(t *testing.T, args []string) report {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Run(t.Context(), args, strings.NewReader(""), &stdout, &stderr)
	var got report
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("decode exit %d: %v, stderr: %s", code, err, &stderr)
	}
	if got.ExitCode != code {
		t.Errorf("CLI exit code %d differs from report %d", code, got.ExitCode)
	}
	return got
}

func fixture(t *testing.T) string {
	t.Helper()
	reviewed := t.TempDir()
	// The hook refuses a linked scanner, and a host can install its commands as links.
	scanner := filepath.Join(reviewed, "gitleaks")
	if err := os.WriteFile(scanner, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil { // #nosec G306 -- The test scanner in this private directory must be executable.
		t.Fatal(err)
	}
	installer := ensureDevelopmentTool
	t.Cleanup(func() { ensureDevelopmentTool = installer })
	ensureDevelopmentTool = func(ctx context.Context, root, name, local string) (string, error) {
		if name == "gitleaks" {
			return scanner, nil
		}
		return installer(ctx, root, name, local)
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	// Mutation coverage supplies diff.relative to its own Git calls, not the fixture.
	t.Setenv("GIT_CONFIG_COUNT", "")
	root := t.TempDir()
	git(t, root, "init", "-q", "-b", "work")
	git(t, root, "config", "user.email", "tests@example.invalid")
	git(t, root, "config", "user.name", "Tests")
	write(t, root, ".gitleaks.toml", "title = 'fixture'\n")
	write(t, reviewed, "gitleaks.toml", "title = 'reviewed fixture'\n")
	t.Setenv("RAES_HOOK_GITLEAKS_BINARY", scanner)
	t.Setenv("RAES_HOOK_GITLEAKS_CONFIG", filepath.Join(reviewed, "gitleaks.toml"))
	write(t, root, "implementations/architecture.json", "{\"schema\":\"raes-go-architecture/v2\",\"modules\":[{\"dir\":\"sample\",\"path\":\"example.com/sample\"}]}")
	write(t, root, "sample/go.mod", "module example.com/sample\n\ngo 1.27.3\n")
	write(t, root, "sample/other_test.go", "package sample\n\nimport \"testing\"\n\nfunc TestOther(t *testing.T) { t.Fatal(\"untouched test ran\") }\n")
	write(t, root, "sample/other/other.go", "package other\n\nimport \"fmt\"\n\nfunc Other() { fmt.Printf(\"%d\", \"bad\") }\n")
	commit(t, root, "base")
	git(t, root, "remote", "add", "origin", ".")
	git(t, root, "update-ref", "refs/remotes/origin/go-cutover", "HEAD")
	git(t, root, "branch", "--set-upstream-to=origin/go-cutover")
	return root
}

func write(t *testing.T, root, name, data string) {
	t.Helper()
	file := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(data), 0600); err != nil { // #nosec G703 -- The test supplies synthetic fixture paths inside its isolated temporary directory.
		t.Fatal(err)
	}
}

func commit(t *testing.T, root, message string) {
	t.Helper()
	git(t, root, "add", "--all")
	git(t, root, "commit", "-q", "-m", message)
}

func git(t *testing.T, root string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...) // #nosec G204 G702 -- Fixed executable in an isolated test repository; arguments never enter a shell.
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Git fixture %v: %v\n%s", args, err, output)
	}
}

func TestVerifyChangedSelectsTestsPerPackage(t *testing.T) {
	root := fixture(t)
	for _, name := range []struct{ dir, other string }{{"left", "Right"}, {"right", "Left"}} {
		write(t, root, "sample/"+name.dir+"/other_test.go",
			"package "+name.dir+"\n\nimport \"testing\"\n\nfunc Test"+name.other+"(t *testing.T) { t.Fatal(\"test belongs to the other package\") }\n")
	}
	commit(t, root, "additional package baseline")
	git(t, root, "update-ref", "refs/remotes/origin/go-cutover", "HEAD")
	write(t, root, "sample/left/selected_test.go", "package left\n\nimport \"testing\"\n\nfunc TestLeft(t *testing.T) {}\n")
	write(t, root, "sample/right/selected_test.go", "package right\n\nimport \"testing\"\n\nfunc TestRight(t *testing.T) {}\n")
	commit(t, root, "selected tests only")
	result := expectStage(t, invoke(t, root), "selected-tests", statusPassed)
	want := []string{"example.com/sample/left.TestLeft", "example.com/sample/right.TestRight"}
	if !slices.Equal(result.Tests, want) {
		t.Errorf("selected tests = %v, want %v", result.Tests, want)
	}
}

func TestVerifyChangedChecksUntrackedWhitespace(t *testing.T) {
	root := fixture(t)
	write(t, root, "clean.txt", "clean\n")
	expectStage(t, invoke(t, root), "whitespace", statusPassed)
	write(t, root, "bad.txt", "bad \n")
	expectStage(t, invoke(t, root), "whitespace", statusFailed)
}

func TestVerifyChangedChecksTrackedWhitespaceWithoutUpstream(t *testing.T) {
	root := fixture(t)
	git(t, root, "update-ref", "-d", "refs/remotes/origin/go-cutover")
	expectStage(t, invoke(t, root), "whitespace", statusPassed)
	write(t, root, "tracked.txt", "trailing \n")
	commit(t, root, "existing defect")
	result := invoke(t, root)
	expectStage(t, result, "change-selection", statusSkipped)
	expectStage(t, result, "whitespace", statusFailed)
	expectStage(t, result, "selected-tests", statusSkipped)
	if result.ExitCode != 1 {
		t.Errorf("tracked hygiene defect gave exit %d", result.ExitCode)
	}
}

func TestParseChangesBeyondCapturedOutputLimit(t *testing.T) {
	const entries = 134000
	record := "A\x00folder/" + strings.Repeat("x", 120) + "\x00"
	data := strings.Repeat(record, entries)
	changes, err := parseChanges(strings.NewReader(data))
	if err != nil || len(data) <= outputLimit || len(changes) != entries {
		t.Fatalf("complete large stream: paths=%d, bytes=%d, err=%v", len(changes), len(data), err)
	}
}

func restrictToNativeTools(t *testing.T) {
	t.Helper()
	bin := t.TempDir()
	for _, name := range []string{"git", "go", "gofmt"} {
		location, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(location, filepath.Join(bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	t.Setenv("CGO_ENABLED", "0")
	for _, name := range []string{"python", "python3", "nox", "uv", "pre-commit"} {
		if _, err := exec.LookPath(name); !errors.Is(err, exec.ErrNotFound) {
			t.Fatalf("unexpected tool available in the fixture PATH: %s", name)
		}
	}
}

func TestVerifyChangedRefusesUndeclaredNestedModule(t *testing.T) {
	root := fixture(t)
	write(t, root, "sample/nested/go.mod", "module example.com/other\n\ngo 1.27.3\n")
	write(t, root, "sample/nested/selected_test.go", strings.Replace(sampleTest, "package sample", "package nested", 1))
	result := invoke(t, root)
	expectStage(t, result, "go-vet", statusSkipped)
	expectStage(t, result, "selected-tests", statusSkipped)
	if _, err := os.Stat(filepath.Join(root, "sample", "nested", "selected-ran")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("test ran from an undeclared Go module")
	}
}

func TestVerifyChangedKeepsRecreatedUntrackedTest(t *testing.T) {
	root := fixture(t)
	name := "sample/selected_test.go"
	write(t, root, name, "package sample\n")
	commit(t, root, "tracked test")
	git(t, root, "update-ref", "refs/remotes/origin/go-cutover", "HEAD")
	git(t, root, "rm", "--cached", "--", name)
	write(t, root, name, sampleTest)
	result := invoke(t, root)
	expectStage(t, result, "whitespace", statusPassed)
	selection := expectStage(t, result, "change-selection", statusPassed)
	if !slices.Contains(selection.Changes, change{Kind: "A", Path: name, Untracked: true}) {
		t.Errorf("recreated file missing: %+v", selection.Changes)
	}
	expectStage(t, result, "selected-tests", statusPassed)
}

func TestVerifyChangedReportsSkippedSelectedTests(t *testing.T) {
	root := fixture(t)
	write(t, root, "sample/skip_test.go", "package sample\n\nimport \"testing\"\n\nfunc TestSkipped(t *testing.T) { t.Skip(\"fixture\") }\n")
	result := expectStage(t, invoke(t, root), "selected-tests", statusSkipped)
	if len(result.Tests) != 0 || !slices.Equal(result.SkippedTests, []string{"example.com/sample.TestSkipped"}) {
		t.Errorf("skipped test counted as pass: %+v", result)
	}
}

func TestOversizedChangedTestFailsSelection(t *testing.T) {
	root := fixture(t)
	source := sampleTest + "\n/* " + strings.Repeat("x", sourceLimit) + " */\n"
	write(t, root, "sample/selected_test.go", source)
	got := invoke(t, root)
	stage := expectStage(t, got, "selected-tests", statusError)
	if got.ExitCode != 1 || len(stage.Tests) != 0 || !strings.Contains(stage.Reason, "CI verification required") {
		t.Errorf("over-limit test selection = %+v, exit %d", stage, got.ExitCode)
	}
}

func TestVerifyChangedRefusesANameSharedByInternalAndExternalTests(t *testing.T) {
	root := fixture(t)
	write(t, root, "sample/product.go", "package sample\n")
	external := strings.Replace(sampleTest, "package sample", "package sample_test", 1)
	external = strings.Replace(external, "selected-ran", "external-ran", 1)
	write(t, root, "sample/external_test.go", external)
	commit(t, root, "external test")
	git(t, root, "update-ref", "refs/remotes/origin/go-cutover", "HEAD")
	write(t, root, "sample/selected_test.go", sampleTest)
	result := invoke(t, root)
	expectStage(t, result, "selected-tests", statusError)
	for _, marker := range []string{"selected-ran", "external-ran"} {
		if _, err := os.Stat(filepath.Join(root, "sample", marker)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("ambiguous test ran: %s (%v)", marker, err)
		}
	}
}

func TestVerifyChangedRequiresExplicitCheckoutTrust(t *testing.T) {
	root := fixture(t)
	write(t, root, "sample/selected_test.go", sampleTest)
	got := invokeArgs(t, []string{"verify-changed", "-repo-root", root})
	stage := expectStage(t, got, "selected-tests", statusSkipped)
	if !strings.Contains(stage.Reason, "-trusted-checkout") {
		t.Errorf("missing reason for withheld test execution: %+v", stage)
	}
	if _, err := os.Stat(filepath.Join(root, "sample", "selected-ran")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("candidate test ran without trust: %v", err)
	}
}

// TestSupplierNoticesKeepExactBytes covers checkout bytes and whitespace rules.
// A notice of a supplier is exempt. An authored notice is not.
func TestSupplierNoticesKeepExactBytes(t *testing.T) {
	attributes, err := os.ReadFile("../../../../../.gitattributes")
	if err != nil {
		t.Fatal(err)
	}
	const notices = "implementations/tooling/licenses/notices/"
	for name, want := range map[string]string{
		notices + "go/example.com/module/LICENSE": statusPassed,
		notices + "option-ext/NOTICE":             statusFailed,
		notices + "webpki-root-certs/NOTICE":      statusFailed,
	} {
		t.Run(name, func(t *testing.T) {
			root := fixture(t)
			write(t, root, ".gitattributes", string(attributes))
			write(t, root, name, "Terms\n\n")
			expectStage(t, invoke(t, root), "whitespace", want)
			git(t, root, "add", "--", name)
			command := exec.CommandContext(t.Context(), "git", "-c", "core.autocrlf=true", "cat-file", "--filters", "--path="+name, ":"+name) // #nosec G204 -- Fixed Git arguments and fixture paths never enter a shell.
			command.Dir = root
			data, err := command.Output()
			if err != nil || !bytes.Equal(data, []byte("Terms\n\n")) {
				t.Fatalf("checkout changed notice bytes: %q, %v", data, err)
			}
		})
	}
}

// TestAuthoredNoticesPermitIndentedTerms keeps the default whitespace rules for
// the authored notices, which contain indented license text.
func TestAuthoredNoticesPermitIndentedTerms(t *testing.T) {
	attributes, err := os.ReadFile("../../../../../.gitattributes")
	if err != nil {
		t.Fatal(err)
	}
	for _, supplier := range []string{"option-ext", "webpki-root-certs"} {
		t.Run(supplier, func(t *testing.T) {
			root := fixture(t)
			write(t, root, ".gitattributes", string(attributes))
			write(t, root, "implementations/tooling/licenses/notices/"+supplier+"/NOTICE", "Terms\n        indented terms\n")
			expectStage(t, invoke(t, root), "whitespace", statusPassed)
		})
	}
}
