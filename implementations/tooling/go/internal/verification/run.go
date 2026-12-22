// Package verification runs the repository's Go verification graph.
package verification

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/tooling/go/arch"
	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

const (
	laneHygiene        = "hygiene"
	lanePolicy         = "policy"
	laneCommitHook     = "hook-pre-commit"
	laneContracts      = "contracts"
	laneLint           = "lint"
	laneDocs           = "docs"
	laneDocsLocal      = "docs-local"
	laneDocsLinks      = "docs-links"
	laneDocsProse      = "docs-prose"
	laneOSV            = "osv_scan"
	laneIntegration    = "integration"
	laneVerifyShard    = "verify-shard"
	laneQualifyInstall = "local-installation-qualification"
	laneQualifyProof   = "proof-input-qualification"
	laneOpacityProof   = "participant-opacity-proof"
	laneCrossing       = "participant-crossing-machine-check"
	laneCoverageReduce = "verify-coverage-reduce"
	laneSDLStaging     = "sdl-staging"
	laneSDLRuntime     = "sdl-runtime-integration"
	gitHead            = "HEAD"

	laneChanged        = "verify-changed"
	laneFastFeedback   = "verify-fast-feedback"
	laneVerify         = "verify"
	laneVerifyTests    = "verify-tests"
	laneFuzz           = "fuzz"
	laneMutation       = "mutation"
	laneShardPlan      = "shard-plan"
	laneVerifyShards   = "verify-shards"
	policyRepo         = "repo-policy"
	policyRequirements = "requirement-governance"
	goTest             = "test"
	modelPath          = "implementations/architecture.json"
	toolingDir         = "implementations/tooling/go"
	productDir         = "implementations/go"
	statusPassed       = "passed"
	statusFailed       = "failed"
	statusSkipped      = "skipped"
	statusError        = "error"
	statusCancelled    = "cancelled"
	needCI             = "change selection unavailable; CI verification required"
)

type stageResult struct {
	Name         string               `json:"name"`
	Status       string               `json:"status"`
	ExitCode     int                  `json:"exit_code"`
	DurationS    float64              `json:"duration_s"`
	Reason       string               `json:"reason,omitempty"`
	PolicyStatus string               `json:"policy_status,omitempty"`
	Findings     []governance.Finding `json:"findings,omitempty"`
	Changes      []change             `json:"changes,omitempty"`
	Tests        []string             `json:"tests,omitempty"`
	SkippedTests []string             `json:"skipped_tests,omitempty"`
	Artifacts    []string             `json:"artifacts,omitempty"`
	Pair         *sdlRuntimePair      `json:"pair,omitempty"`
}

type report struct {
	Lane     string        `json:"lane"`
	ExitCode int           `json:"exit_code"`
	Stages   []stageResult `json:"stages"`
}

type step struct {
	name string
	run  func(context.Context) stageResult
}

type runner struct {
	root        *os.Root
	dir         string
	model       *arch.Model
	base        string
	requirement string
	scratch     string
	trusted     bool
	forward     []string
	outputDir   string
	reduction   reductionOptions
	staged, all bool
	research    governance.ResearchRequest
}

type options struct {
	root, base, requirement string
	checks                  []string
	trusted                 bool
	paths                   []string
	staged, all             bool
	indexTree               string
	outputDir               string
	reduction               reductionOptions
	research                governance.ResearchRequest
}

// Run executes one verification lane and returns the command exit status.
func Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return usageError(stderr, "specify a verification lane")
	}
	lane := canonicalLane(args[0])
	opts, err := parseOptions(lane, args[1:], stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return usageError(stderr, err.Error())
	}
	switch lane {
	case laneHygiene, laneCommitHook:
		result := runHygiene(ctx, lane, opts)
		if err := json.NewEncoder(stdout).Encode(result); err != nil {
			return 1
		}
		return result.ExitCode
	case "latency":
		return runLatency(stdin, stdout, stderr, opts.checks)
	case laneShardPlan, laneVerifyShards:
		return runShards(lane, stdin, stdout, stderr)
	case laneVerify, laneVerifyTests, laneFuzz, laneMutation, laneIntegration, laneVerifyShard, laneQualifyInstall, laneQualifyProof, laneOpacityProof, laneCrossing, laneSDLRuntime:
		if !inCI() {
			return usageError(stderr, "full lanes require the CI runner")
		}
	case laneChanged, laneFastFeedback, lanePolicy, laneContracts, laneLint, laneDocs, laneDocsLocal, laneDocsLinks, laneDocsProse, laneOSV, laneCoverageReduce, laneSDLStaging:
	default:
		return usageError(stderr, "unknown verification lane")
	}
	result := runRepository(ctx, lane, opts)
	if err := json.NewEncoder(stdout).Encode(result); err != nil {
		return 1
	}
	return result.ExitCode
}

func parseOptions(lane string, args []string, stderr io.Writer) (options, error) {
	flags := flag.NewFlagSet(lane, flag.ContinueOnError)
	flags.SetOutput(stderr)
	opts := options{}
	switch lane {
	case "latency":
		flags.Func("required-check", "name of a required CI check", func(value string) error {
			opts.checks = append(opts.checks, value)
			return nil
		})
	case laneShardPlan, laneVerifyShards:
	default:
		repositoryFlags(flags, &opts, lane)
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return options{}, err
		}
		return options{}, errors.New("invalid lane options")
	}
	if flags.NArg() != 0 && !laneArguments(lane) {
		return options{}, errors.New("unexpected positional argument")
	}
	opts.paths = flags.Args()
	if lane == laneCommitHook && (opts.all || opts.base != "") {
		return options{}, errors.New("commit hook accepts only index selection")
	}
	return opts, nil
}

func repositoryFlags(flags *flag.FlagSet, opts *options, lane string) {
	flags.StringVar(&opts.root, "repo-root", ".", "repository root")
	flags.StringVar(&opts.base, "base-rev", "", "Git comparison revision")
	flags.StringVar(&opts.requirement, "requirement-uid", os.Getenv("RAES_REQUIREMENT_UID"), "requirement context for governance")
	flags.StringVar(&opts.outputDir, "output-dir", "", "explicit directory for retained lane evidence")
	flags.StringVar(&opts.research.ObserverPath, "observer-path", "", "absolute admitted research observer executable")
	flags.StringVar(&opts.research.ObserverSHA256, "observer-sha256", "", "independent SHA-256 of the research observer")
	flags.StringVar(&opts.research.SolverPath, "solver-path", "", "absolute admitted research solver executable")
	flags.StringVar(&opts.research.SolverSHA256, "solver-sha256", "", "independent SHA-256 of the research solver")
	if lane == laneCoverageReduce {
		flags.StringVar(&opts.reduction.module, "module", "", "modeled module to reduce")
		flags.StringVar(&opts.reduction.evidence, "evidence-dir", "", "directory containing downloaded native coverage artifacts")
		flags.StringVar(&opts.reduction.revision, "source-sha", "", "exact source identity of the artifact set")
		flags.IntVar(&opts.reduction.groups, "group-count", 0, "expected native package groups")
	}
	if lane == laneHygiene || lane == laneCommitHook || lane == laneDocsProse {
		flags.BoolVar(&opts.staged, "staged", false, "select staged files; hygiene reads immutable index bytes")
		flags.BoolVar(&opts.all, "all-files", false, "check tracked and non-ignored untracked files")
	}
	if lane == laneHygiene || lane == laneCommitHook {
		flags.StringVar(&opts.indexTree, "index-tree", "", "immutable index tree supplied by the commit hook")
	}
	if lane == laneChanged || lane == laneFastFeedback {
		flags.BoolVar(&opts.trusted, "trusted-checkout", false, "allow execution of Go tests from this trusted checkout")
	}
}

func usageError(stderr io.Writer, message string) int {
	_, _ = fmt.Fprintln(stderr, "goverify:", message)
	return 2
}

func inCI() bool {
	if os.Getenv("CI") != "true" || os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" {
		return false
	}
	for _, name := range []string{"GITHUB_RUN_ID", "GITHUB_RUN_ATTEMPT"} {
		value, err := strconv.ParseUint(os.Getenv(name), 10, 64)
		if err != nil || value == 0 {
			return false
		}
	}
	return true
}

func runRepository(ctx context.Context, lane string, opts options) report {
	if gitScopeOverride() {
		return initializationFailure(lane, "inherited Git repository overrides are not supported")
	}
	dir, err := filepath.Abs(opts.root)
	if err != nil {
		return initializationFailure(lane, "repository path is invalid")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return initializationFailure(lane, "repository root could not be opened")
	}
	defer func() { _ = root.Close() }()
	model, err := arch.Load(root.FS(), modelPath)
	if err != nil || len(model.Modules) == 0 {
		return initializationFailure(lane, "Go architecture model could not be loaded")
	}
	verified := runner{root: root, dir: dir, model: model, base: opts.base, requirement: opts.requirement, trusted: opts.trusted, forward: opts.paths, outputDir: opts.outputDir, reduction: opts.reduction, staged: opts.staged, all: opts.all}
	verified.research = opts.research
	if lane != laneChanged && lane != laneFastFeedback {
		scratch, err := os.MkdirTemp("", "goverify-")
		if err != nil {
			return initializationFailure(lane, "private verification directory could not be created")
		}
		defer func() { _ = os.RemoveAll(scratch) }()
		verified.scratch = scratch
	}
	return collect(ctx, lane, verified.steps(lane))
}

func initializationFailure(lane, reason string) report {
	result := refusal(statusError, reason, 1)
	result.Name = "initialization"
	return report{Lane: lane, ExitCode: 1, Stages: []stageResult{result}}
}

func (r runner) steps(lane string) []step {
	switch lane {
	case laneChanged, laneFastFeedback:
		return r.localSteps()
	case lanePolicy:
		return r.policySteps(func() (string, bool) { return r.base, true })
	case laneVerify:
		steps := []step{{laneHygiene, func(ctx context.Context) stageResult {
			return summarizeHygiene(runHygiene(ctx, laneHygiene, options{root: r.dir, base: r.base, all: r.base == ""}))
		}}}
		steps = append(steps, r.ciSteps(laneVerify)...)
		return append(steps, r.contractResearchSteps()...)
	case laneCoverageReduce:
		return []step{{"coverage-reduction", r.reduceCoverage}}
	case laneSDLStaging:
		return r.sdlStagingSteps()
	case laneSDLRuntime:
		return r.sdlRuntimeSteps()
	case laneContracts, laneLint, laneDocs, laneDocsLocal, laneDocsLinks, laneDocsProse, laneOSV, laneIntegration, laneVerifyShard, laneQualifyInstall, laneQualifyProof, laneOpacityProof, laneCrossing:
		return r.remainingSteps(lane)
	default:
		return r.ciSteps(lane)
	}
}

func collect(ctx context.Context, lane string, steps []step) report {
	result := report{Lane: lane, Stages: make([]stageResult, 0, len(steps))}
	for _, stage := range steps {
		out := runStep(ctx, stage)
		result.Stages = append(result.Stages, out)
		if out.ExitCode != 0 {
			result.ExitCode = 1
		}
	}
	return result
}

func runStep(ctx context.Context, stage step) stageResult {
	started := clock.Read(nil)
	result := refusal(statusCancelled, "verification was cancelled", 1)
	if ctx.Err() == nil {
		result = stage.run(ctx)
		if ctx.Err() != nil {
			result = refusal(statusCancelled, "verification was cancelled", 1)
		}
	}
	result.Name = stage.name
	result.DurationS = max(0, clock.Read(nil).Sub(started).Seconds())
	return result
}

func pass() stageResult { return stageResult{Status: statusPassed} }

func skip(reason string) stageResult { return refusal(statusSkipped, reason, 0) }

func refusal(status, reason string, code int) stageResult {
	return stageResult{Status: status, Reason: reason, ExitCode: code}
}
