package researchcapture

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

type refusal string

func (e refusal) Error() string          { return string(e) }
func (refusal) Category() fault.Category { return fault.InvalidInput }

type usageError string

func (e usageError) Error() string { return string(e) }

type family struct {
	name, schema, history string
}

const formalFamily = "formal-semantic-validation"
const crossingFamily = "participant-crossing"

func evidenceFamily(name string) (family, bool) {
	switch name {
	case crossingFamily:
		return family{name, "participant-crossing-capture-index/v1", ""}, true
	case formalFamily:
		return family{name, "formal-semantic-validation-bundle-index/v2", "db52f783eac308e56840346989dbc57adc17b27bfab10d308676b9b849871f17"}, true
	case "specification-coverage":
		return family{name, "specification-coverage-bundle-index/v1", "97aed459b5cd547b1b771bd0e80ebbf9ef91705313d59fd388dc1c7a5697de32"}, true
	default:
		return family{}, false
	}
}

func (f family) folder() string { return "docs/research/" + f.name }

type captureOptions struct {
	inputRoots                                                                          []string
	inputOutput                                                                         string
	outputDir                                                                           string
	buildClosures                                                                       map[string]string
	template, snapshot, analysis, observation, instrument, instrumentSHA, sourceProfile string
	sourceInventory, sourceInventorySHA, moduleCache                                    string
	exportDir                                                                           string
	proof, proofSHA, proofCache                                                         string
	observer, observerSHA, solver, solverSHA                                            string
	replayInputs, replayInputsSHA                                                       string
	artifacts                                                                           map[string]string
}

const (
	recordCommand    = "record"
	verifyCommand    = "verify"
	replayCommand    = "replay"
	publishCommand   = "publish"
	candidateCommand = "candidate"
	prepareCommand   = "prepare"
	inputsCommand    = "inputs"
)

// Run executes the research capture command with explicit streams and cancellation.
func Run(ctx context.Context, args []string, out, stderr io.Writer) int {
	return run(ctx, args, out, stderr)
}

func run(ctx context.Context, args []string, out, stderr io.Writer) int {
	global := flag.NewFlagSet("researchcapture", flag.ContinueOnError)
	global.SetOutput(stderr)
	root := global.String("repo-root", ".", "repository root")
	if err := global.Parse(args); err != nil || global.NArg() < 2 {
		_, _ = fmt.Fprintln(stderr, "usage: researchcapture [--repo-root DIR] record|verify|replay|publish|candidate|prepare|inputs FAMILY")
		return 2
	}
	action := global.Arg(0)
	selectedFamily, known := evidenceFamily(global.Arg(1))
	if !known {
		_, _ = fmt.Fprintln(stderr, "unknown research evidence family")
		return 2
	}
	result, err := captureCommand(ctx, *root, action, selectedFamily, global.Args()[2:], out)
	if err == nil && result != "" {
		_, err = fmt.Fprintln(out, result)
	}
	return captureExit(err, stderr)
}

func captureExit(err error, stderr io.Writer) int {
	if err == nil {
		return 0
	}
	if _, usage := errors.AsType[usageError](err); usage {
		_, _ = fmt.Fprintln(stderr, err)
		return 2
	}
	if _, known := fault.CategoryOf(err); known {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	_, _ = fmt.Fprintln(stderr, "researchcapture: the operation could not complete")
	return 70
}

func parseCaptureOptions(action string, args []string) (captureOptions, error) {
	flags := flag.NewFlagSet(action, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	options := captureOptions{artifacts: map[string]string{}, buildClosures: map[string]string{}}
	switch action {
	case inputsCommand:
		flags.StringVar(&options.inputOutput, "output", "", "new repository-relative input inventory")
		flags.Func("input-root", "explicit allowed replay data root", func(value string) error { options.inputRoots = append(options.inputRoots, value); return nil })
	case prepareCommand:
		flags.StringVar(&options.template, "template", "", "indexed historical template; empty selects the latest recorded template")
		flags.StringVar(&options.outputDir, "output-dir", "", "new repository-relative prepared-input directory")
		options.instrumentFlags(flags)
		options.sourceFlags(flags)
		flags.Func("build-closure", "absolute Go build closure path=SHA256", options.addBuildClosure)
	case recordCommand, candidateCommand:
		flags.StringVar(&options.template, "template", "", "admitted manifest")
		flags.StringVar(&options.snapshot, snapshotLabel, "", "prepared snapshot")
		flags.StringVar(&options.analysis, analysisLabel, "", "prepared analysis")
		flags.StringVar(&options.observation, "observation-run", "", "Go observation run record")
		flags.StringVar(&options.sourceInventory, "source-inventory", "", "approved Go source inventory")
		options.sourceFlags(flags)
		flags.Func("artifact", "replacement ARTIFACT_ID=PATH", options.addArtifact)
		options.instrumentFlags(flags)
		if action == candidateCommand {
			flags.StringVar(&options.exportDir, "export-dir", "", "new absolute directory for the candidate artifact")
		}
	case publishCommand, replayCommand:
		options.instrumentFlags(flags)
		options.sourceFlags(flags)
		flags.StringVar(&options.sourceProfile, "source-profile", "", "replay or publication source profile")
	case verifyCommand:
	default:
		return options, usageError("unknown research capture command")
	}
	if err := flags.Parse(args); err != nil {
		return options, usageError(err.Error())
	}
	if flags.NArg() != 0 {
		return options, usageError("unexpected positional argument")
	}
	if action == recordCommand && options.template == "" {
		return options, usageError("record requires --template")
	}
	if action == candidateCommand {
		if err := options.validateCandidate(); err != nil {
			return options, err
		}
	}
	return options, nil
}

func (options *captureOptions) instrumentFlags(flags *flag.FlagSet) {
	flags.StringVar(&options.instrument, "instrument", "", "approved local family instrument executable")
	flags.StringVar(&options.instrumentSHA, "instrument-sha256", "", "approved instrument binary digest")
	flags.StringVar(&options.observer, "observer", "", "approved native observer executable")
	flags.StringVar(&options.observerSHA, "observer-sha256", "", "approved native observer binary digest")
	flags.StringVar(&options.solver, "solver", "", "approved native solver executable")
	flags.StringVar(&options.solverSHA, "solver-sha256", "", "approved native solver binary digest")
	flags.StringVar(&options.proof, "proof", "", "approved native proof adapter executable")
	flags.StringVar(&options.proofSHA, "proof-sha256", "", "independent proof adapter binary digest")
	flags.StringVar(&options.proofCache, "proof-cache-root", "", "absolute qualified proof installation namespace")
	flags.StringVar(&options.replayInputs, "replay-inputs", "", "repository-relative pinned replay input inventory")
	flags.StringVar(&options.replayInputsSHA, "replay-inputs-sha256", "", "independent replay input inventory digest")
}

func (options *captureOptions) sourceFlags(flags *flag.FlagSet) {
	flags.StringVar(&options.sourceInventorySHA, "source-inventory-sha256", "", "digest from the approved producer build")
	flags.StringVar(&options.moduleCache, "module-cache", "", "absolute path to the verified offline Go module cache")
}

func (options *captureOptions) validateCandidate() error {
	if options.template == "" || options.snapshot == "" || options.analysis == "" || options.observation == "" || options.sourceInventory == "" {
		return usageError("candidate requires a template, snapshot, analysis, Go observation run, and source inventory")
	}
	if !filepath.IsAbs(options.instrument) || !digestPattern.MatchString(options.instrumentSHA) || !filepath.IsAbs(options.exportDir) {
		return usageError("candidate requires an approved absolute instrument, its SHA-256, and an absolute export directory")
	}
	return nil
}

func (options *captureOptions) addArtifact(value string) error {
	id, path, split := strings.Cut(value, "=")
	if !split || id == "" || path == "" || options.artifacts[id] != "" {
		return usageError("--artifact requires one unique ARTIFACT_ID=PATH")
	}
	options.artifacts[id] = path
	return nil
}

func captureCommand(ctx context.Context, path, action string, family family, args []string, out io.Writer) (string, error) {
	opts, err := parseCaptureOptions(action, args)
	if err != nil {
		return "", err
	}
	if family.name != crossingFamily && (opts.proof != "" || opts.proofSHA != "" || opts.proofCache != "") {
		return "", usageError("proof tools require the participant-crossing family")
	}
	root, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	repo, err := os.OpenRoot(root)
	if err != nil {
		return "", refusal("research evidence repository is unavailable")
	}
	defer func() { _ = repo.Close() }()
	if family.name == crossingFamily && opts.sourceProfile == "" {
		opts.sourceProfile = goProfile
	}
	store := evidenceStore{root: root, repo: repo, family: family, now: time.Now} //nolint:forbidigo // The CLI supplies the system clock to the evidence store.
	return store.executeCapture(ctx, action, opts, out)
}

func (s evidenceStore) executeCapture(ctx context.Context, action string, opts captureOptions, out io.Writer) (string, error) {
	if action == inputsCommand {
		return s.prepareReplayInputs(ctx, opts)
	}
	if action == prepareCommand {
		if s.family.name == crossingFamily {
			return s.prepareCrossing(ctx, opts)
		}
		return s.prepareNative(ctx, opts)
	}
	if action == verifyCommand || action == replayCommand {
		return "", s.read(ctx, action, opts, out)
	}
	unlock, err := s.familyLock(ctx)
	if err != nil {
		return "", err
	}
	defer unlock()
	if action == recordCommand {
		return s.record(ctx, opts)
	}
	if action == candidateCommand {
		return s.recordCandidate(ctx, opts)
	}
	return s.publish(ctx, opts)
}

func (s evidenceStore) read(ctx context.Context, action string, opts captureOptions, out io.Writer) error {
	catalog, err := s.inventory(ctx, action)
	if err != nil {
		return err
	}
	if err := catalog.requireRetention(""); err != nil {
		return err
	}
	if action == replayCommand {
		return s.replay(ctx, catalog, opts, out)
	}
	return nil
}

func (options *captureOptions) addBuildClosure(value string) error {
	name, pin, ok := strings.Cut(value, "=")
	if !ok || !filepath.IsAbs(name) || !digestPattern.MatchString(pin) || options.buildClosures[name] != "" {
		return usageError("build-closure requires one unique absolute path=SHA256")
	}
	options.buildClosures[name] = pin
	return nil
}
