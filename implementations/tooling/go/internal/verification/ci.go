package verification

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OpenRAE/rae/implementations/tooling/go/arch"
)

const (
	fullPackages     = "./..."
	disableTestCache = "-count=1"
)

type ciRun struct {
	runner

	base          string
	toolchain     bool
	productInputs bool
}

func (r runner) ciSteps(lane string) []step {
	state := &ciRun{runner: r}
	switch lane {
	case laneFuzz:
		return r.withModuleInventory(r.moduleSteps(laneFuzz, r.fuzzModule))
	case laneMutation:
		return r.withModuleInventory(append([]step{{"base", state.selectBase}, {"mutation-tool", state.buildMutationTool}},
			r.moduleSteps(laneMutation, state.mutateModule)...))
	case laneVerifyTests:
		steps := []step{
			{"product-dependencies", state.productDependencies},
			{"product-test-inputs", state.checkProductTestInputs},
			{"checkout-free-contracts", state.isolatedContracts},
			{"pinned-consumer-tests", state.consumerTests},
		}
		steps = append(steps, r.moduleSteps("race", state.race)...)
		steps = append(steps, r.moduleSteps("coverage", state.coverage)...)
		return r.withModuleInventory(steps)
	default:
		steps := []step{
			{"base", state.selectBase},
			{"build-tools", state.buildTools},
			{"product-dependencies", state.productDependencies},
			{"architecture", state.repositoryTool("archcheck")},
			{laneContracts, state.repositoryTool("contractgen", "-check")},
			{"pinned-consumer", state.consumer},
		}
		steps = append(steps, r.moduleSteps("build", moduleGo("build", fullPackages))...)
		steps = append(steps, r.moduleSteps("tidy", moduleGo("mod", "tidy", "-diff"))...)
		steps = append(steps, r.moduleSteps("verify-dependencies", moduleGo("mod", "verify"))...)
		steps = append(steps, r.moduleSteps(laneLint, state.lint)...)
		steps = append(steps, r.moduleSteps("raesvet", state.vet)...)
		return append(steps, r.policySteps(func() (string, bool) { return state.base, state.base != "" })...)
	}
}

func (r runner) withModuleInventory(stages []step) []step {
	admitted := false
	checked := []step{{"module-inventory", func(ctx context.Context) stageResult {
		result := r.checkModuleInventory(ctx)
		admitted = result.ExitCode == 0
		return result
	}}}
	for _, stage := range stages {
		checked = append(checked, step{stage.name, func(ctx context.Context) stageResult {
			if !admitted {
				return skip("module inventory could not be verified")
			}
			return stage.run(ctx)
		}})
	}
	return checked
}

func (r runner) checkModuleInventory(ctx context.Context) stageResult {
	code, err := arch.LoadCode(ctx, r.dir, r.model)
	if err != nil {
		return refusal(statusError, "could not load Go module inventory", 1)
	}
	isModuleFinding := func(f arch.Finding) bool { return f.Rule == "ARCH-001" }
	if slices.ContainsFunc(r.model.CheckDesign(), isModuleFinding) || slices.ContainsFunc(r.model.CheckCode(code), isModuleFinding) {
		return refusal(statusFailed, "Go module inventory does not match the architecture model", 1)
	}
	return pass()
}

func (r runner) moduleSteps(name string, run func(context.Context, string) stageResult) []step {
	steps := make([]step, 0, len(r.model.Modules))
	for _, module := range r.model.Modules {
		steps = append(steps, step{name + "/" + module.Dir, func(ctx context.Context) stageResult {
			dir, ok := r.moduleDir(module.Dir)
			if !ok {
				return refusal(statusError, "invalid or absent modeled module directory", 1)
			}
			return run(ctx, dir)
		}})
	}
	return steps
}

func (r runner) moduleDir(relative string) (string, bool) {
	if !allowedPath(relative) {
		return "", false
	}
	dir := filepath.Join(r.dir, filepath.FromSlash(relative))
	canonical, err := filepath.EvalSymlinks(dir)
	if err != nil || canonical != dir {
		return "", false
	}
	info, err := r.root.Lstat(relative + "/go.mod")
	return dir, err == nil && info.Mode().IsRegular()
}

func moduleGo(args ...string) func(context.Context, string) stageResult {
	return func(ctx context.Context, dir string) stageResult {
		return runCommand(command(ctx, dir, "go", args...))
	}
}

func (c *ciRun) selectBase(ctx context.Context) stageResult {
	base, ok := c.resolveBase(ctx)
	if !ok {
		return refusal(statusError, "CI comparison revision is unavailable", 1)
	}
	output, result := captureCommand(command(ctx, c.dir, "git", "merge-base", gitHead, base))
	c.base = strings.TrimSpace(string(output))
	if result.ExitCode != 0 || !objectID(c.base) {
		c.base = ""
		return refusal(statusError, "CI merge base is unavailable", 1)
	}
	return pass()
}

func (c *ciRun) productDependencies(ctx context.Context) stageResult {
	dir, ok := c.moduleDir(productDir)
	if !ok {
		return refusal(statusError, "product module is unavailable", 1)
	}
	return runCommand(command(ctx, dir, "go", "mod", "download"))
}

func (c *ciRun) checkProductTestInputs(context.Context) stageResult {
	for _, name := range []string{"RAES_TEST_Z3", "RAES_SEMANTIC_ORACLE", "RAES_FORMAT_BYTE_ORACLE"} {
		value := os.Getenv(name)
		if !filepath.IsAbs(value) {
			return refusal(statusError, "missing CI input "+name, 1)
		}
	}
	if os.Getenv("RAES_TEST_PG_HOST") == "" {
		return refusal(statusError, "missing CI PostgreSQL fixture", 1)
	}
	c.productInputs = true
	return pass()
}

func (c *ciRun) productTestsReady(dir string) bool {
	return dir != filepath.Join(c.dir, productDir) || c.productInputs
}

func (c *ciRun) race(ctx context.Context, dir string) stageResult {
	if !c.productTestsReady(dir) {
		return refusal(statusError, "product test prerequisites are unavailable", 1)
	}
	timeout := "20m"
	if dir == filepath.Join(c.dir, productDir) {
		timeout = "55m"
	}
	return runCommand(command(ctx, dir, "go", goTest, "-race", disableTestCache, "-p", "1", "-timeout", timeout, fullPackages))
}

func (c *ciRun) buildTools(ctx context.Context) stageResult {
	return c.build(ctx, "github.com/golangci/golangci-lint/v2/cmd/golangci-lint",
		"./cmd/raesvet", "./cmd/archcheck", "./cmd/contractgen")
}

func (c *ciRun) buildMutationTool(ctx context.Context) stageResult {
	return c.build(ctx, "github.com/go-gremlins/gremlins/cmd/gremlins")
}

func (c *ciRun) build(ctx context.Context, targets ...string) stageResult {
	dir, ok := c.moduleDir(toolingDir)
	if !ok {
		return refusal(statusError, "tooling module is unavailable", 1)
	}
	args := append([]string{"build", "-o", c.scratch + string(os.PathSeparator)}, targets...)
	result := runCommand(command(ctx, dir, "go", args...))
	c.toolchain = result.ExitCode == 0
	return result
}

func (c *ciRun) nativeTool(ctx context.Context, dir, name string, args ...string) stageResult {
	if !c.toolchain {
		return refusal(statusError, "required Go tool was not built", 1)
	}
	return runCommand(command(ctx, dir, filepath.Join(c.scratch, name), args...))
}

func (c *ciRun) repositoryTool(name string, args ...string) func(context.Context) stageResult {
	return func(ctx context.Context) stageResult { return c.nativeTool(ctx, c.dir, name, args...) }
}

func (c *ciRun) lint(ctx context.Context, dir string) stageResult {
	return c.nativeTool(ctx, dir, "golangci-lint", "run", "--config",
		filepath.Join(c.dir, "implementations", ".golangci.yml"), fullPackages)
}

func (c *ciRun) vet(ctx context.Context, dir string) stageResult {
	if !c.toolchain {
		return refusal(statusError, "required Go vet tool was not built", 1)
	}
	return runCommand(command(ctx, dir, "go", "vet", "-vettool="+filepath.Join(c.scratch, "raesvet"), fullPackages))
}

func (c *ciRun) coverage(ctx context.Context, dir string) stageResult {
	if !c.productTestsReady(dir) {
		return refusal(statusError, "product test prerequisites are unavailable", 1)
	}
	output, err := os.MkdirTemp(c.scratch, "coverage-")
	if err != nil {
		return refusal(statusError, "coverage directory could not be created", 1)
	}
	profile := filepath.Join(output, "profile.out")
	args := []string{goTest, "-p", "1", "-timeout", "20m", disableTestCache, "-covermode=atomic", "-coverpkg=" + fullPackages, "-coverprofile=" + profile, fullPackages}
	if result := runCommand(command(ctx, dir, "go", args...)); result.ExitCode != 0 {
		return result
	}
	data, result := captureCommand(command(ctx, dir, "go", "tool", "cover", "-func="+profile))
	if result.ExitCode != 0 {
		return result
	}
	return coverageFloor(data)
}

func coverageFloor(data []byte) stageResult {
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 3 || fields[0] != "total:" || fields[1] != "(statements)" {
			continue
		}
		percentage, ok := strings.CutSuffix(fields[2], "%")
		value, err := strconv.ParseFloat(percentage, 64)
		switch {
		case !ok || err != nil || !(value >= 0 && value <= 100):
			return refusal(statusError, "invalid Go statement coverage", 1)
		case value < 90:
			return refusal(statusFailed, "Go statement coverage is below 90 percent", 1)
		default:
			return pass()
		}
	}
	return refusal(statusError, "Go statement coverage total is missing", 1)
}

func (c *ciRun) isolatedContracts(ctx context.Context) stageResult {
	dir, ok := c.moduleDir(productDir)
	if !ok {
		return refusal(statusError, "product module is unavailable", 1)
	}
	empty, err := os.MkdirTemp(c.scratch, "empty-")
	if err != nil {
		return refusal(statusError, "isolated contract directory could not be created", 1)
	}
	proof := pass()
	for _, spec := range []struct {
		pkg   string
		tests []string
	}{
		{"validation", []string{"TestPublishedSchemaBoundary", "TestImmutableAdmission"}},
		{"admission", []string{"TestCompleteRegistry"}},
	} {
		binary := filepath.Join(c.scratch, spec.pkg+".test")
		args := []string{goTest, "-c", "-o", binary, "./contract/" + spec.pkg}
		if result := runCommand(command(ctx, dir, "go", args...)); result.ExitCode != 0 {
			return result
		}
		result := checkIsolatedTests(ctx, empty, binary, spec.pkg, spec.tests)
		if result.ExitCode != 0 {
			return result
		}
		proof.Tests = append(proof.Tests, result.Tests...)
	}
	return proof
}

func checkIsolatedTests(ctx context.Context, dir, binary, pkg string, names []string) stageResult {
	const candidatePath = "/contract.test"
	args := []string{"tool", "test2json", "-p", pkg}
	image := os.Getenv("RAES_GO_TEST_SANDBOX_IMAGE")
	var container string
	switch {
	case image != "":
		digest, ok := strings.CutPrefix(image, "docker.io/library/ubuntu@sha256:")
		if !ok || len(digest) != 64 || !objectID(digest) {
			return refusal(statusError, "invalid contract test sandbox image", 1)
		}
		container = "goverify-" + filepath.Base(dir)
		args = append(args, "/usr/bin/docker", "run", "--name", container, "--rm", "--init", "--pull=never",
			"--network", "none", "--read-only",
			"--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--pids-limit", "512",
			"--user", strconv.Itoa(os.Getuid())+":"+strconv.Itoa(os.Getgid()),
			"--tmpfs", "/tmp:rw,exec,nosuid,nodev,mode=1777", "--env", "HOME=/tmp", "--env", "TMPDIR=/tmp",
			"--volume", binary+":"+candidatePath+":ro", "--workdir", "/tmp", image,
			"/usr/bin/timeout", "--kill-after=5s", "5m")
	case inCI():
		return refusal(statusError, "CI contract tests require a pinned sandbox image", 1)
	default:
		args = append(args, contractBubblewrap(binary, candidatePath)...)
	}
	args = append(args, candidatePath, "-test.v=test2json", "-test.count=1", "-test.run", exactPattern(names))
	data, result := captureCommand(command(ctx, dir, "go", args...))
	if container != "" && ctx.Err() != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = runCommand(command(cleanup, dir, "/usr/bin/docker", "rm", "--force", container))
	}
	completed, skipped, err := observedTests(data, names)
	if result.ExitCode == 0 && (err != nil || len(skipped) != 0) {
		return refusal(statusError, "a required checkout-free contract test did not pass", 1)
	}
	result.Tests, result.SkippedTests = completed, skipped
	return result
}

func contractBubblewrap(binary, candidatePath string) []string {
	const readOnlyBind = "--ro-bind"
	const sandboxTemp = "/tmp"
	return []string{
		"/usr/bin/bwrap",
		"--unshare-all", "--unshare-user", "--disable-userns", "--die-with-parent", "--new-session", "--clearenv",
		readOnlyBind, "/usr", "/usr", "--symlink", "usr/lib", "/lib", "--symlink", "usr/lib64", "/lib64",
		readOnlyBind, "/etc/ld.so.cache", "/etc/ld.so.cache", "--dev", "/dev", "--proc", "/proc",
		"--tmpfs", sandboxTemp, "--chdir", sandboxTemp, "--setenv", "HOME", sandboxTemp, "--setenv", "TMPDIR", sandboxTemp,
		readOnlyBind, binary, candidatePath,
	}
}

func (c *ciRun) consumer(ctx context.Context) stageResult {
	dir, result := c.consumerModule(ctx)
	if result.ExitCode != 0 {
		return result
	}
	for _, check := range []func(context.Context, string) stageResult{
		moduleGo("mod", "download"), moduleGo("mod", "verify"), c.lint, c.vet,
	} {
		if result := check(ctx, dir); result.ExitCode != 0 {
			return result
		}
	}
	return consumerClean(ctx, dir)
}

func (c *ciRun) consumerTests(ctx context.Context) stageResult {
	dir, result := c.consumerModule(ctx)
	if result.ExitCode != 0 {
		return result
	}
	if result := runCommand(command(ctx, dir, "go", goTest, disableTestCache, fullPackages)); result.ExitCode != 0 {
		return result
	}
	return consumerClean(ctx, dir)
}

func (c *ciRun) consumerModule(ctx context.Context) (string, stageResult) {
	dir, ok := c.moduleDir(productDir + "/testdata/consumer")
	if !ok {
		return "", refusal(statusError, "pinned consumer module is unavailable", 1)
	}
	data, result := captureCommand(command(ctx, dir, "go", "mod", "edit", "-json"))
	var module struct {
		Replace []json.RawMessage `json:"Replace"`
	}
	if result.ExitCode != 0 || json.Unmarshal(data, &module) != nil || len(module.Replace) != 0 {
		return "", refusal(statusFailed, "pinned consumer must resolve without a local module replacement", 1)
	}
	return dir, pass()
}

func consumerClean(ctx context.Context, dir string) stageResult {
	data, result := captureCommand(command(ctx, dir, "git", "status", "--porcelain", "--untracked-files=all", "--", "."))
	if result.ExitCode == 0 && len(data) != 0 {
		return refusal(statusFailed, "pinned consumer verification left changes", 1)
	}
	return result
}

func (r runner) fuzzModule(ctx context.Context, dir string) stageResult {
	data, result := captureCommand(command(ctx, dir, "go", "list", "-json", fullPackages))
	if result.ExitCode != 0 {
		return result
	}
	packages, err := fuzzPackages(data, dir)
	if err != nil {
		return refusal(statusError, "Go fuzz package inventory is invalid", 1)
	}
	for _, pkg := range packages {
		if result := fuzzPackage(ctx, pkg); result.ExitCode != 0 {
			return result
		}
	}
	return pass()
}

func fuzzPackages(data []byte, dir string) ([]string, error) {
	decode := json.NewDecoder(bytes.NewReader(data))
	var paths []string
	for {
		var pkg struct {
			packageTestFiles

			Dir string `json:"Dir"`
		}
		err := decode.Decode(&pkg)
		if errors.Is(err, io.EOF) {
			return paths, nil
		}
		if err != nil || (pkg.Dir != dir && !strings.HasPrefix(pkg.Dir, dir+string(os.PathSeparator))) {
			return nil, errors.New("invalid Go package directory")
		}
		if len(pkg.TestGoFiles)+len(pkg.XTestGoFiles) > 0 {
			paths = append(paths, pkg.Dir)
		}
	}
}

func fuzzPackage(ctx context.Context, pkg string) stageResult {
	data, result := captureCommand(command(ctx, pkg, "go", goTest, "-list", "^Fuzz", "."))
	if result.ExitCode != 0 {
		return result
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if !strings.HasPrefix(line, "Fuzz") {
			continue
		}
		args := []string{goTest, "-run", "^$", "-fuzz", "^" + regexp.QuoteMeta(line) + "$", "-fuzztime", "20s", "."}
		if result := runCommand(command(ctx, pkg, "go", args...)); result.ExitCode != 0 {
			return result
		}
	}
	return pass()
}

func (c *ciRun) mutateModule(ctx context.Context, dir string) stageResult {
	if c.base == "" || !c.toolchain {
		return refusal(statusError, "mutation comparison or tool is unavailable", 1)
	}
	data, result := captureCommand(command(ctx, dir, "git", "diff", "--relative", "--name-only", "-z", c.base, "--", "*.go", ":!*_test.go"))
	if result.ExitCode != 0 {
		return result
	}
	if len(data) == 0 {
		return skip("no production Go source changed in this module")
	}
	config := filepath.Join(c.dir, "implementations", ".gremlins.yaml")
	cmd := command(ctx, dir, filepath.Join(c.scratch, "gremlins"), "unleash", "--workers", "2", "--config", config, "--diff", c.base)
	// The baseline needs a bounded per-package deadline. Explicit mutant timeouts override it.
	cmd.Env = append(cmd.Env, "GOFLAGS=-mod=readonly -p=1 -timeout=30m", "GOGC=10", "RAES_TEST_SOURCE_ROOT="+c.dir, "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=diff.relative", "GIT_CONFIG_VALUE_0=true")
	return runCommand(cmd)
}
