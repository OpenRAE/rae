package verification

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const goStub = "#!/bin/sh\n" +
	"make_executable() { printf '#!/bin/sh\\nexit 0\\n' > \"$1\"; chmod 700 \"$1\"; }\n" +
	"case \"$1:$2\" in\n" +
	"  build:-o) for tool in archcheck contractgen golangci-lint raesvet gremlins; do make_executable \"$3$tool\"; done ;;\n" +
	"  test:-c) make_executable \"$4\" ;;\n" +
	"  mod:edit) printf '{\"Replace\":[]}\\n' ;;\n" +
	"  tool:test2json) test \"$5\" = /usr/bin/docker || exit 99; case \"$4\" in validation) names='TestPublishedSchemaBoundary TestImmutableAdmission' ;; admission) names='TestCompleteRegistry' ;; *) exit 99 ;; esac; " +
	"for name in $names; do printf '{\"Action\":\"run\",\"Package\":\"%s\",\"Test\":\"%s\"}\\n' \"$4\" \"$name\"; " +
	"mode=pass; if [ -f \"${0%/*}/test2json-mode\" ]; then mode=$(cat \"${0%/*}/test2json-mode\"); fi; " +
	"case \"$mode\" in missing) break ;; skip) action=skip ;; *) action=pass ;; esac; " +
	"printf '{\"Action\":\"%s\",\"Package\":\"%s\",\"Test\":\"%s\"}\\n' \"$action\" \"$4\" \"$name\"; done ;;\n" +
	"  tool:cover) printf 'total:\\t(statements)\\t94.5%%\\n' ;;\n" +
	"  list:-json) printf '{\"Dir\":\"%s\",\"TestGoFiles\":[\"sample_test.go\"]}\\n' \"$PWD\" ;;\n" +
	"  test:-list) printf 'FuzzSample\\nok\\n' ;;\n" +
	"  test:-race|test:-p|test:-count=1) case \" $* \" in *' -count=1 '*) exit 0 ;; *) exit 99 ;; esac ;;\n" +
	"  build:./...|mod:tidy|mod:verify|mod:download|vet:-vettool=*|test:./...|test:-run) exit 0 ;;\n" +
	"  *) exit 99 ;;\n" +
	"esac\n"

func TestCIGraphUsesCompleteModuleLanes(t *testing.T) {
	root := ciFixture(t)
	got := invokeArgs(t, []string{laneVerify, "-repo-root", root, "-base-rev", "HEAD"})
	for _, name := range []string{"base", "build-tools", "product-dependencies", "architecture", "contracts", "pinned-consumer"} {
		expectStage(t, got, name, statusPassed)
	}
	for _, module := range []string{productDir, toolingDir} {
		for _, stage := range []string{"build", "tidy", "verify-dependencies", "lint", "raesvet"} {
			expectStage(t, got, stage+"/"+module, statusPassed)
		}
	}
	for _, stage := range got.Stages {
		if stage.Name == "checkout-free-contracts" || stage.Name == "race/"+productDir {
			t.Errorf("the static lane dispatched test stage %s", stage.Name)
		}
	}

	testArgs := []string{laneVerifyTests, "-repo-root", root}
	got = invokeArgs(t, testArgs)
	for _, name := range []string{"module-inventory", "product-dependencies", "product-test-inputs", "checkout-free-contracts", "pinned-consumer-tests"} {
		expectStage(t, got, name, statusPassed)
	}
	for _, module := range []string{productDir, toolingDir} {
		expectStage(t, got, "race/"+module, statusPassed)
		expectStage(t, got, "coverage/"+module, statusPassed)
	}
	for _, stage := range got.Stages {
		if stage.Name == "build-tools" || stage.Name == "lint/"+productDir {
			t.Errorf("the test lane dispatched static stage %s", stage.Name)
		}
	}
	t.Setenv("RAES_TEST_PG_HOST", "")
	got = invokeArgs(t, testArgs)
	expectStage(t, got, "product-test-inputs", statusError)
	expectStage(t, got, "race/"+productDir, statusError)
	expectStage(t, got, "coverage/"+productDir, statusError)
}

func TestCIFuzzAndMutationLanes(t *testing.T) {
	root := ciFixture(t)
	write(t, root, productDir+"/sample.go", "package sample\n")
	got := invokeArgs(t, []string{laneFuzz, "-repo-root", root})
	expectStage(t, got, laneFuzz+"/"+productDir, statusPassed)
	expectStage(t, got, laneFuzz+"/"+toolingDir, statusPassed)

	commit(t, root, "production change")
	got = invokeArgs(t, []string{laneMutation, "-repo-root", root, "-base-rev", "HEAD~1"})
	expectStage(t, got, "mutation-tool", statusPassed)
	expectStage(t, got, laneMutation+"/"+productDir, statusPassed)
	expectStage(t, got, laneMutation+"/"+toolingDir, statusSkipped)
}

func TestMutationBaselineDeadlinePreservesExplicitMutantTimeout(t *testing.T) {
	root, goTool := goDeadlineFixture(t)
	scratch := t.TempDir()
	quotedGo := "'" + strings.ReplaceAll(goTool, "'", "'\"'\"'") + "'"
	write(t, scratch, "gremlins", "#!/bin/sh\nset -eu\nexec > deadline.log 2>&1\n"+
		quotedGo+" mod download\n"+
		"WANT_TIMEOUT=30m "+quotedGo+" test -count=1 -run '^TestDeadline$' .\n"+
		"WANT_TIMEOUT=1m "+quotedGo+" test -count=1 -timeout=1m -run '^TestDeadline$' .\n")
	// #nosec G302 -- This private test helper must be owner-executable.
	if err := os.Chmod(filepath.Join(scratch, "gremlins"), 0700); err != nil {
		t.Fatal(err)
	}
	state := ciRun{dir: root, scratch: scratch, base: "HEAD~1", toolchain: true}
	if got := state.mutateModule(t.Context(), filepath.Join(root, productDir)); got.Status != statusPassed {
		handle, err := os.OpenRoot(root)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = handle.Close() }()
		output, err := handle.ReadFile(filepath.Join(productDir, "deadline.log"))
		t.Fatalf("baseline or explicit mutant deadline failed: %+v; output %s (%v)", got, output, err)
	}
}

func TestProductRaceDeadlineAllowsCompleteModule(t *testing.T) {
	root, goTool := goDeadlineFixture(t)
	t.Setenv("PATH", filepath.Dir(goTool)+string(os.PathListSeparator)+os.Getenv("PATH"))
	state := ciRun{dir: root, productInputs: true}
	if got := state.race(t.Context(), filepath.Join(root, productDir)); got.Status != statusPassed {
		t.Fatalf("product race deadline failed: %+v", got)
	}
}

func goDeadlineFixture(t *testing.T) (string, string) {
	t.Helper()
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	root := ciFixture(t)
	write(t, root, productDir+"/sample.go", "package sample\n")
	commit(t, root, "production change")
	write(t, root, productDir+"/deadline_test.go", `package sample
import (
 "os"
 "testing"
 "time"
)
func TestDeadline(t *testing.T) {
 timeout := os.Getenv("WANT_TIMEOUT")
 if timeout == "" { timeout = "55m" }
 want, err := time.ParseDuration(timeout)
 if err != nil { t.Fatal(err) }
 deadline, ok := t.Deadline()
 remaining := time.Until(deadline)
 if !ok || remaining < want-5*time.Second || remaining > want {
  t.Fatalf("deadline remaining %s, want %s", remaining, want)
 }
}
`)
	return root, goTool
}

func ciFixture(t *testing.T) string {
	t.Helper()
	for key, value := range map[string]string{
		"CI": "true", "GITHUB_ACTIONS": "true", "RUNNER_ENVIRONMENT": "github-hosted",
		"GITHUB_RUN_ID": "123", "GITHUB_RUN_ATTEMPT": "1", "RAES_TEST_PG_HOST": "fixture",
		"RAES_GO_TEST_SANDBOX_IMAGE": "docker.io/library/ubuntu@sha256:" + strings.Repeat("a", 64),
	} {
		t.Setenv(key, value)
	}
	root := fixture(t)
	if err := os.Remove(filepath.Join(root, "sample", "go.mod")); err != nil {
		t.Fatal(err)
	}
	for directory, module := range map[string]string{
		productDir: "example.com/product", toolingDir: "example.com/tooling", productDir + "/testdata/consumer": "example.com/fixture",
	} {
		write(t, root, directory+"/go.mod", "module "+module+"\n\ngo 1.27.3\n")
	}
	write(t, root, modelPath, "{\"schema\":\"raes-go-architecture/v2\",\"modules\":[{\"dir\":\"implementations/go\",\"path\":\"example.com/product\"},{\"dir\":\"implementations/tooling/go\",\"path\":\"example.com/tooling\"}]}")
	commit(t, root, "CI model")

	tools := t.TempDir()
	write(t, tools, "go", goStub)
	// #nosec G302 -- This private test helper must be owner-executable.
	if err := os.Chmod(filepath.Join(tools, "go"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))
	inputs := t.TempDir()
	write(t, inputs, "input", "sample CI input")
	for _, name := range []string{"RAES_TEST_Z3", "RAES_SEMANTIC_ORACLE", "RAES_FORMAT_BYTE_ORACLE"} {
		t.Setenv(name, filepath.Join(inputs, "input"))
	}
	return root
}

func TestCheckoutFreeContractEvidence(t *testing.T) {
	root := ciFixture(t)
	for _, mode := range []string{"missing", "skip"} {
		t.Run(mode, func(t *testing.T) {
			goTool, err := exec.LookPath("go")
			if err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Dir(goTool), "test2json-mode", mode)
			got := invokeArgs(t, []string{laneVerifyTests, "-repo-root", root})
			expectStage(t, got, "checkout-free-contracts", statusError)
		})
	}
}

func TestCheckoutFreeEvidenceAgainstProduct(t *testing.T) {
	root, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	handle, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = handle.Close() }()
	checkout := runner{root: handle, dir: root, scratch: t.TempDir()}
	state := ciRun{runner: checkout}
	result := state.isolatedContracts(t.Context())
	want := []string{"validation.TestPublishedSchemaBoundary", "validation.TestImmutableAdmission", "admission.TestCompleteRegistry"}
	if result.Status != statusPassed || !slices.Equal(result.Tests, want) {
		t.Fatalf("checkout-free evidence: %+v, want %v", result, want)
	}
}

func TestCIGraphFailsWhenModeledModuleIsAbsent(t *testing.T) {
	root := ciFixture(t)
	model := "{\"schema\":\"raes-go-architecture/v2\",\"modules\":[{\"dir\":\"implementations/go\",\"path\":\"example.com/product\"},{\"dir\":\"implementations/tooling/go\",\"path\":\"example.com/tooling\"},{\"dir\":\"implementations/missing\",\"path\":\"example.com/missing\"}]}"
	write(t, root, modelPath, model)
	commit(t, root, "declare a module with no checkout")
	got := invokeArgs(t, []string{laneVerify, "-repo-root", root, "-base-rev", "HEAD"})
	expectStage(t, got, "build/"+productDir, statusPassed)
	expectStage(t, got, "build/"+toolingDir, statusPassed)
	expectStage(t, got, "build/implementations/missing", statusError)
	if got.ExitCode != 1 {
		t.Errorf("missing modeled module gave exit %d", got.ExitCode)
	}
	got = invokeArgs(t, []string{laneVerifyTests, "-repo-root", root})
	expectStage(t, got, "module-inventory", statusFailed)
	expectStage(t, got, "coverage/"+productDir, statusSkipped)
}

func TestStandaloneCILanesRequireCompleteModuleInventory(t *testing.T) {
	for _, tc := range []struct{ file, module string }{
		{"implementations/unlisted/go.mod", "example.com/unlisted"},
		{productDir + "/go.mod", "example.com/changed"},
	} {
		root := ciFixture(t)
		write(t, root, tc.file, "module "+tc.module+"\n\ngo 1.27.3\n")
		for _, lane := range []string{laneFuzz, laneMutation} {
			got := invokeArgs(t, []string{lane, "-repo-root", root})
			expectStage(t, got, "module-inventory", statusFailed)
			expectStage(t, got, lane+"/"+productDir, statusSkipped)
		}
	}
}

func TestStandaloneCIRefusesModuleFileOutsideCheckout(t *testing.T) {
	root := ciFixture(t)
	external := t.TempDir()
	write(t, external, "external.mod", "module example.com/external\n\ngo 1.27.3\n")
	if err := os.Mkdir(filepath.Join(root, "unlisted"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(external, "external.mod"), filepath.Join(root, "unlisted", "go.mod")); err != nil {
		t.Fatal(err)
	}
	got := invokeArgs(t, []string{laneFuzz, "-repo-root", root})
	expectStage(t, got, "module-inventory", statusError)
	expectStage(t, got, laneFuzz+"/"+productDir, statusSkipped)
}
