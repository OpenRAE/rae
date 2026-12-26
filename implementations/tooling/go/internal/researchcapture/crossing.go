package researchcapture

import (
	"context"
	"flag"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type crossingOptions struct {
	coverage                                                                   string
	observer, observerSHA, observations, observationsSHA                       string
	model, modelSHA, validator, validatorSHA, proof, proofSHA, export, archive string
	source                                                                     captureOptions
	observerIdentity                                                           document
}

type crossingCapture struct {
	inputs, admitted, comparisons           map[string][]byte
	state, inventory, generation, admission document
	pins                                    map[string]string
}

func parseCrossing(args []string) (crossingOptions, error) {
	opts := crossingOptions{source: captureOptions{buildClosures: map[string]string{}}}
	flags := flag.NewFlagSet("crossing", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&opts.coverage, "coverage-dir", "", "new private native coverage directory")
	flags.StringVar(&opts.model, "model-tool", "", "approved model generator executable")
	flags.StringVar(&opts.modelSHA, "model-tool-sha256", "", "independent model executable SHA-256")
	flags.StringVar(&opts.validator, "validation-tool", "", "approved independent result validator executable")
	flags.StringVar(&opts.validatorSHA, "validation-tool-sha256", "", "independent validator SHA-256")
	flags.StringVar(&opts.proof, "proof-tool", "", "approved proof tool executable")
	flags.StringVar(&opts.proofSHA, "proof-tool-sha256", "", "independent proof executable SHA-256")
	flags.StringVar(&opts.export, "export-dir", "", "new absolute candidate directory")
	flags.StringVar(&opts.archive, "mcrl2-archive", "", "approved local locked mCRL2 carrier")
	flags.StringVar(&opts.observer, "runtime-observer", "", "approved native runtime observer")
	flags.StringVar(&opts.observerSHA, "runtime-observer-sha256", "", "independent native runtime observer digest")
	flags.StringVar(&opts.observations, "observations", "", "approved synthetic native observations")
	flags.StringVar(&opts.observationsSHA, "observations-sha256", "", "independent native observation input digest")
	flags.StringVar(&opts.source.moduleCache, "module-cache", "", "approved offline Go module cache")
	flags.Func("build-closure", "independently pinned Go build closure", opts.source.addBuildClosure)
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		return opts, usageError("invalid crossing options")
	}
	for _, spec := range [][2]string{{opts.model, opts.modelSHA}, {opts.validator, opts.validatorSHA}, {opts.proof, opts.proofSHA}} {
		if !filepath.IsAbs(spec[0]) || !digestPattern.MatchString(spec[1]) {
			return opts, usageError("crossing requires approved absolute executables and independent SHA-256 values")
		}
	}
	if !filepath.IsAbs(opts.archive) || !filepath.IsAbs(opts.export) || len(opts.source.buildClosures) == 0 || !filepath.IsAbs(opts.source.moduleCache) {
		return opts, usageError("crossing requires build closures, the offline module cache, and a new absolute export directory")
	}
	if err := checkCrossingObservationOptions(opts); err != nil {
		return opts, err
	}
	opts.source.instrumentSHA = opts.modelSHA
	return opts, nil
}

func crossingCommand(ctx context.Context, repoPath string, args []string) (string, error) {
	closure := len(args) == 3 && args[0] == "closure"
	var opts crossingOptions
	var err error
	if !closure {
		if opts, err = parseCrossing(args); err != nil {
			return "", err
		}
	}
	rootPath, err := filepath.Abs(repoPath)
	if err != nil {
		return "", err
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	store := evidenceStore{root: rootPath, repo: root, now: time.Now, moduleFileLimit: 16 << 20} //nolint:forbidigo // The command binds the system clock; candidates cannot choose it.
	if closure {
		return "", store.bindCrossingClosure(ctx, args[1], args[2])
	}
	limited, cancel := context.WithTimeout(ctx, 2160*time.Second)
	defer cancel()
	return store.crossingRun(limited, opts)
}

func (s evidenceStore) crossingRun(ctx context.Context, opts crossingOptions) (string, error) {
	if err := crossingLocalBuilds(ctx, opts.source); err != nil {
		return "", err
	}
	required := []string{"github.com/OpenRAE/rae/implementations/tooling/go/cmd/crossingcheck", "github.com/OpenRAE/rae/implementations/tooling/go/cmd/researchcapture", "github.com/OpenRAE/rae/implementations/tooling/go/cmd/prooftool"}
	if opts.observer != "" {
		required = append(required, "github.com/OpenRAE/rae/implementations/go/internal/runtime/crossingobserve")
	}
	state, inventory, err := s.prepareSourceStateFor(ctx, opts.source, required)
	if err != nil {
		return "", err
	}
	pins, err := s.crossingSourcePins(ctx, inventory, opts)
	if err != nil {
		return "", err
	}
	stage, err := os.MkdirTemp("", "raes-crossing-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	tools, err := stageCrossingExecutables(stage, opts)
	if err != nil {
		return "", err
	}
	tools[crossingCoordinatorRole] = "/proc/self/exe"
	builds, err := crossingBuildIdentities(ctx, tools, state, opts)
	if err != nil {
		return "", err
	}
	opts.observerIdentity = object(builds[observerRole])
	if err = ctx.Err(); err != nil {
		return "", err
	}
	opts.coverage, err = crossingCoverage(opts)
	if err != nil {
		return "", err
	}
	capture, err := s.crossingStageCapture(ctx, stage, tools, opts, state, inventory, pins)
	if err != nil {
		return "", err
	}
	if err = s.checkCrossingSources(ctx, state, inventory, opts, pins); err != nil {
		return "", err
	}
	checkedBuilds, err := crossingBuildIdentities(ctx, tools, state, opts)
	if err != nil || !equalCaptureJSON(builds, checkedBuilds) {
		return "", refusal("crossing build identity changed during execution")
	}
	capture.admission["build_identities"] = builds
	return exportCrossing(ctx, opts, capture)
}

func (s evidenceStore) crossingStageCapture(ctx context.Context, stage string, tools map[string]string, opts crossingOptions, state, inventory document, pins map[string]string) (crossingCapture, error) {
	source := filepath.Join(stage, "source")
	if err := stageCrossingSource(ctx, s, source, pins); err != nil {
		return crossingCapture{}, err
	}
	generated := filepath.Join(stage, "generated")
	generation, err := crossingStage(ctx, source, tools[crossingModelRole], "", generated, "generate", crossingCoverageFor(opts, "tooling"))
	if err != nil {
		return crossingCapture{}, err
	}
	inputs, err := readCrossingStage(generated, generation, 2<<20, 8<<20)
	if err != nil {
		return crossingCapture{}, err
	}
	comparisons, err := compareCrossingStage(ctx, s, stage, pins, tools[crossingProofRole], generated, opts.archive)
	if err != nil {
		return crossingCapture{}, err
	}
	validated := filepath.Join(stage, "validated")
	admission, err := crossingStage(ctx, source, tools[crossingValidationRole], generated, validated, "admit", crossingCoverageFor(opts, "tooling"))
	if err != nil {
		return crossingCapture{}, err
	}
	admitted, err := readCrossingStage(validated, admission, 2<<20, 16<<20)
	if err != nil {
		return crossingCapture{}, err
	}
	capture := crossingCapture{inputs: inputs, admitted: admitted, comparisons: comparisons, state: state, inventory: inventory, generation: generation, admission: admission, pins: pins}
	if err = s.appendCrossingMapping(ctx, stage, source, tools[observerRole], tools[crossingValidationRole], opts, capture); err != nil {
		return crossingCapture{}, err
	}
	if err = appendCrossingMulti(ctx, stage, source, tools[crossingModelRole], tools[crossingValidationRole], opts, capture); err != nil {
		return crossingCapture{}, err
	}
	return capture, nil
}

func (s evidenceStore) checkCrossingSources(ctx context.Context, state, inventory document, opts crossingOptions, pins map[string]string) error {
	if err := s.checkSourceInventory(ctx, inventory, state, opts.modelSHA, opts.source.moduleCache, true); err != nil {
		return err
	}
	for _, name := range sortedPaths(pins) {
		if err := s.requireUnlinkedInput(name); err != nil {
			return err
		}
		raw, err := s.file(name, documentLimit, true)
		if err != nil || digest(raw) != pins[name] {
			return refusal("crossing executing source drift")
		}
	}
	return ctx.Err()
}

func exportCrossing(ctx context.Context, opts crossingOptions, capture crossingCapture) (string, error) {
	files := map[string][]byte{}
	for name, raw := range capture.inputs {
		files["inputs/"+name] = raw
	}
	for name, raw := range capture.comparisons {
		files["comparisons/"+name] = raw
	}
	maps.Copy(files, capture.admitted)
	inv, err := canonical(capture.inventory, true)
	if err != nil {
		return "", err
	}
	files[sourceInventoryFile] = inv
	coordinatorSHA, err := crossingCoordinatorSHA()
	if err != nil {
		return "", err
	}
	run := document{"schema": "go-participant-crossing-run/v1", repositoryField: referenceRepo, revisionKey: capture.state["base_revision"], "source_state": capture.state, sourceInventorySHAField: digest(inv), "executables": document{crossingCoordinatorRole: coordinatorSHA, crossingModelRole: opts.modelSHA, crossingValidationRole: opts.validatorSHA, crossingProofRole: opts.proofSHA}, "stages": document{"generation": capture.generation, "comparison_outputs": crossingFilePins(capture.comparisons), "admission": capture.admission}, "admitted_input_sha256": capture.pins, "artifact_sha256": crossingFilePins(files), "authenticity": "unsigned", "runtime_realization": crossingNotEstablished}
	if opts.observer != "" {
		object(run["executables"])[observerRole] = opts.observerSHA
	}
	raw, err := canonical(run, true)
	if err != nil {
		return "", err
	}
	if len(raw) > documentLimit {
		return "", refusal("crossing run manifest exceeds its limit")
	}
	identity := digest(raw)
	captureName := "capture-" + identity
	files["run.json"] = raw
	if err = ctx.Err(); err != nil {
		return "", err
	}
	stage, err := os.MkdirTemp(filepath.Dir(opts.export), ".crossing-candidate-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	root, err := os.OpenRoot(stage)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	for name, raw := range files {
		if err = writeCandidateFile(root, filepath.ToSlash(filepath.Join(captureName, name)), raw); err != nil {
			return "", err
		}
	}
	if err = publishCandidateDirectory(stage, opts.export); err != nil {
		return "", refusal("crossing candidate export could not be published")
	}
	result, err := canonical(document{pathField: filepath.Join(opts.export, captureName), "identity": identity, revisionKey: capture.state["base_revision"], filesField: crossingFilePins(files)}, false)
	return string(result), err
}

func crossingFilePins(files map[string][]byte) document {
	pins := document{}
	for name, raw := range files {
		pins[name] = sha256Prefix + digest(raw)
	}
	return pins
}

func crossingDecision(raw []byte) (bool, error) {
	doc, err := decodeDocument(raw, documentLimit)
	if err != nil || !hasKeys(doc, "equivalent", "formula") {
		return false, refusal("model checker returned an invalid decision")
	}
	v, ok := doc["equivalent"].(bool)
	if !ok {
		return false, refusal("model checker returned an invalid decision")
	}
	if doc["formula"] != nil {
		if _, ok := doc["formula"].(string); !ok {
			return false, refusal("model checker returned an invalid witness")
		}
	}
	return v, nil
}

func crossingSafeEnvironment() []string {
	return []string{"PATH=/usr/bin:/bin", "LANG=C.UTF-8", "LC_ALL=C.UTF-8"}
}

func compareCrossingStage(ctx context.Context, s evidenceStore, stage string, pins map[string]string, proof, generated, archive string) (map[string][]byte, error) {
	var err error
	proofRoot := filepath.Join(stage, "proof-inputs")
	if err = stageCrossingSource(ctx, s, proofRoot, crossingToolPins(pins)); err != nil {
		return nil, err
	}
	if _, err = crossingProofCommand(ctx, proof, []string{"--repo-root", proofRoot, "mcrl2", "acquire", "--local-input", archive}); err != nil {
		return nil, err
	}
	comparisons, err := runCrossingComparisons(ctx, proofRoot, proof, generated)
	if err != nil {
		return nil, err
	}
	return comparisons, nil
}

func checkCrossingObservationOptions(opts crossingOptions) error {
	if opts.observer != "" || opts.observerSHA != "" || opts.observations != "" || opts.observationsSHA != "" {
		if !filepath.IsAbs(opts.observer) || !digestPattern.MatchString(opts.observerSHA) {
			return usageError("native observations require a pinned observer")
		}
		if (opts.observations != "" || opts.observationsSHA != "") && (!safePath(opts.observations) || !strings.HasPrefix(opts.observations, "implementations/go/") || !strings.Contains(opts.observations, "/testdata/") || !digestPattern.MatchString(opts.observationsSHA)) {
			return usageError("native observations require a pinned observer and synthetic testdata input")
		}
	}
	return nil
}

func (s evidenceStore) appendCrossingMapping(ctx context.Context, stage, source, observer, validator string, opts crossingOptions, capture crossingCapture) error {
	if opts.observer != "" {
		mapping, report, mappingErr := s.crossingMapping(ctx, stage, source, observer, validator, opts)
		if mappingErr != nil {
			return mappingErr
		}
		for name, raw := range mapping {
			capture.admitted["mapping/"+name] = raw
		}
		capture.admission["runtime_mapping"] = report
	}
	return nil
}

func (s evidenceStore) crossingSourcePins(ctx context.Context, inventory document, opts crossingOptions) (map[string]string, error) {
	approved, err := crossingApprovedProjectPins(ctx, opts.source)
	if err != nil {
		return nil, err
	}
	if err = crossingCheckProjectPins(inventory, approved); err != nil {
		return nil, err
	}

	pins := map[string]string{}
	for _, v := range values(inventory["project_files"]) {
		row := object(v)
		pins[text(row[pathField])] = text(row[sha256Field])
	}
	pins, err = crossingInputPins(s, pins)
	if err == nil && opts.observations != "" {
		pins[opts.observations] = opts.observationsSHA
	}
	if err != nil {
		return nil, err
	}
	return pins, nil
}

func crossingCoordinatorSHA() (string, error) {
	// This kernel path identifies the running image even if its pathname was replaced.
	file, err := os.Open("/proc/self/exe")
	if err != nil {
		return "", refusal("crossing coordinator image is unavailable")
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > sourceLimit {
		return "", refusal("crossing coordinator image is unsafe or oversized")
	}
	raw, err := io.ReadAll(io.LimitReader(file, sourceLimit+1))
	if err != nil || len(raw) > sourceLimit {
		return "", refusal("crossing coordinator image could not be identified")
	}
	return digest(raw), nil
}
