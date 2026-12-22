package verification

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/tooling/go/arch"
)

const crossingObserver = "implementations/go/internal/runtime/crossingobserve"

type reductionOptions struct {
	module, evidence, revision string
	groups                     int
}

func (r runner) reduceCoverage(ctx context.Context) stageResult {
	opts := r.reduction
	if opts.groups < 1 || opts.groups > 64 || !slices.ContainsFunc(r.model.Modules, func(module arch.Module) bool { return module.Dir == opts.module }) {
		return refusal(statusError, "coverage reduction requires one modeled module and a bounded group count", 1)
	}
	dir, ok := r.moduleDir(opts.module)
	if !ok || !regularPath(r.root, "implementations/tooling/go-coverage-reduce.sh") {
		return refusal(statusError, "native coverage reducer or module is unavailable", 1)
	}
	if strings.ContainsAny(opts.evidence, ",\x00\r\n") || slices.Contains(strings.Split(filepath.ToSlash(opts.evidence), "/"), ".secrets") {
		return refusal(statusError, "coverage evidence directory is unsafe", 1)
	}
	evidence, err := filepath.Abs(opts.evidence)
	if err != nil || opts.evidence == "" {
		return refusal(statusError, "coverage evidence directory is unavailable", 1)
	}
	info, err := os.Lstat(evidence)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return refusal(statusError, "coverage evidence directory is not a regular directory", 1)
	}
	tooling, product := opts.module == toolingDir, opts.module == productDir
	if (tooling || product) && !objectID(opts.revision) {
		return refusal(statusError, "coverage reduction requires the exact source identity", 1)
	}
	// The crossing observer moves with the runtime. Its coverage is necessary only here.
	product = product && slices.ContainsFunc(r.model.Packages, func(pkg arch.Package) bool { return pkg.Dir == crossingObserver })
	cmd := command(ctx, dir, "bash", filepath.Join(r.dir, "implementations/tooling/go-coverage-reduce.sh"))
	cmd.Env = append(cmd.Env, "RUNNER_TEMP="+evidence, "EXPECTED_GROUPS="+strconv.Itoa(opts.groups),
		"TOOLING_COVERAGE="+strconv.FormatBool(tooling), "PRODUCT_COVERAGE="+strconv.FormatBool(product), "COVERAGE_REF="+opts.revision)
	return runCommand(cmd)
}
