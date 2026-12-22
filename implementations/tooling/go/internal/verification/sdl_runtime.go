package verification

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
)

const (
	sdlRuntimeSDL      = "github.com/OpenRAE/rae/implementations/go"
	sdlRuntimePath     = "github.com/OpenRAE/runtime/implementations/go"
	sdlRuntimeVersion  = "v0.0.0-20261221142032-1aee4a442f94"
	sdlRuntimeSum      = "h1:NrEzsISEkep2UApKo7flVnvaAXVWRfTP90KOGa5N+Ec="
	sdlRuntimeModSum   = "h1:5QEiIK3YVgXUyL8pcBQK9qHde4ntBj4+2ba9YwktmYc="
	sdlRuntimeCommit   = "1aee4a442f94bc8db707bec835aed1789d673452"
	sdlReadonly        = "-mod=readonly"
	sdlRuntimeFixtures = "67d84de8d17366c0b25d124ef85662d6ccd7f2bf"
)

type sdlRuntimeTarget struct {
	pkg   string
	tests []string
}

func sdlRuntimeTargets() []sdlRuntimeTarget {
	return []sdlRuntimeTarget{
		{"runtime/conformance", []string{"TestBackendTargetChecksRuntimeMutation", "TestBackendTargetRejectsNoMutation"}},
		{"runtime/control", []string{"TestRuntimePlanAuthorizationRequiresItsRegisteredOwner", "TestRuntimePlanRegistrationChecksThePlannerOwnsTheHandle"}},
		{"runtime/experiment", []string{"TestRuntimeRecordsMatchIndependentAssembly", "TestRetainedEvidenceRejectsConflictingVersionsAndCrossAttemptMixing"}},
	}
}

type sdlRuntimeOrigin struct {
	Hash string `json:"Hash"`
}

type sdlRuntimeDownload struct {
	Path     string            `json:"Path"`
	Version  string            `json:"Version"`
	Sum      string            `json:"Sum"`
	GoModSum string            `json:"GoModSum"`
	Dir      string            `json:"Dir"`
	Error    string            `json:"Error"`
	Origin   *sdlRuntimeOrigin `json:"Origin"`
}

type sdlRuntimeModule struct {
	Path    string            `json:"Path"`
	Version string            `json:"Version"`
	Dir     string            `json:"Dir"`
	Main    bool              `json:"Main"`
	Replace *sdlRuntimeModule `json:"Replace"`
}

type sdlRuntimePackage struct {
	ImportPath string            `json:"ImportPath"`
	Dir        string            `json:"Dir"`
	Module     *sdlRuntimeModule `json:"Module"`
}

// sdlRuntimePair identifies the exact inputs of one compatibility result.
type sdlRuntimePair struct {
	SourceSHA      string   `json:"source_sha"`
	SourceTree     string   `json:"source_tree"`
	ArchiveSHA256  string   `json:"archive_sha256"`
	RuntimeVersion string   `json:"runtime_version"`
	RuntimeSum     string   `json:"runtime_sum"`
	RuntimeCommit  string   `json:"runtime_commit"`
	Modules        []string `json:"modules"`
}

type sdlRuntimeRun struct {
	runner

	private, modfile, runtimeDir string
	before                       map[string][32]byte
}

func (r runner) sdlRuntimeSteps() []step {
	return inOrder((&sdlRuntimeRun{runner: r}).steps())
}

func (s *sdlRuntimeRun) steps() []step {
	return []step{
		{"stage-source", s.stage},
		{"runtime-pin", s.pin},
		{"resolution", s.resolution},
		{"module-cache", s.verifyCache},
		{"fixtures", s.fixtures},
		{"compile", s.compile},
		{"runtime-tests", s.tests},
		{"source-unchanged", s.unchanged},
	}
}

// inOrder refuses each step until all the steps before it pass.
func inOrder(stages []step) []step {
	next := 0
	for i, stage := range stages {
		stages[i].run = func(ctx context.Context) stageResult {
			if next != i {
				return refusal(statusFailed, "an earlier SDL runtime step did not pass", 1)
			}
			result := stage.run(ctx)
			if result.Status == statusPassed && result.ExitCode == 0 {
				next++
			}
			return result
		}
	}
	return stages
}

func (s *sdlRuntimeRun) modfileFlag() string { return "-modfile=" + s.modfile }

func (s *sdlRuntimeRun) stage(ctx context.Context) stageResult {
	if result := s.stageSDL(ctx); result.ExitCode != 0 {
		return result
	}
	var err error
	s.private, err = os.MkdirTemp(s.sdlStage(), "runtime-")
	if err != nil {
		return sdlRuntimeFailure(err)
	}
	s.modfile = filepath.Join(s.private, "runtime.mod")
	private, err := os.OpenRoot(s.private)
	if err != nil {
		return sdlRuntimeFailure(err)
	}
	defer func() { _ = private.Close() }()
	for _, name := range []string{"runtime.mod", "runtime.sum"} {
		data, readErr := fs.ReadFile(os.DirFS(filepath.Join(s.dir, "implementations/tooling/release/sdl")), name)
		if readErr != nil {
			return sdlRuntimeFailure(readErr)
		}
		if writeErr := private.WriteFile(name, data, 0600); writeErr != nil {
			return sdlRuntimeFailure(writeErr)
		}
	}
	s.before, err = sdlRuntimeDigests(filepath.Join(s.sdlStage(), "source"), s.modfile)
	return sdlRuntimeFailure(err)
}

func (s *sdlRuntimeRun) pin(ctx context.Context) stageResult {
	data, result := s.goSDL(ctx, "mod", "download", "-json", s.modfileFlag(), sdlRuntimePath+"@"+sdlRuntimeVersion)
	if result.ExitCode != 0 {
		return result
	}
	var pin sdlRuntimeDownload
	if err := json.Unmarshal(data, &pin); err != nil {
		return sdlRuntimeFailure(err)
	}
	if err := checkSDLRuntimePin(pin); err != nil {
		return sdlRuntimeFailure(err)
	}
	s.runtimeDir = pin.Dir
	return pass()
}

func checkSDLRuntimePin(pin sdlRuntimeDownload) error {
	if pin.Path != sdlRuntimePath || pin.Version != sdlRuntimeVersion || pin.Sum != sdlRuntimeSum || pin.GoModSum != sdlRuntimeModSum || pin.Origin == nil || pin.Origin.Hash != sdlRuntimeCommit || !filepath.IsAbs(pin.Dir) || pin.Error != "" {
		return errors.New("runtime download does not match the reviewed pin and origin")
	}
	return nil
}

func (s *sdlRuntimeRun) resolution(ctx context.Context) stageResult {
	modules, result := s.goSDL(ctx, "list", "-m", "-json", sdlReadonly, s.modfileFlag(), "all")
	if result.ExitCode != 0 {
		return result
	}
	args := []string{"list", "-deps", "-test", "-json=ImportPath,Dir,Module", sdlReadonly, s.modfileFlag(), "./..."}
	for _, target := range sdlRuntimeTargets() {
		args = append(args, sdlRuntimePath+"/"+target.pkg)
	}
	packages, result := s.goSDL(ctx, args...)
	if result.ExitCode != 0 {
		return result
	}
	if err := checkSDLRuntimeResolution(modules, packages, s.sdlModule()); err != nil {
		return sdlRuntimeFailure(err)
	}
	stage, err := os.ReadFile(filepath.Join(s.sdlStage(), "sdl-stage.json"))
	if err != nil {
		return sdlRuntimeFailure(err)
	}
	pair, err := newSDLRuntimePair(stage, modules)
	if err != nil {
		return sdlRuntimeFailure(err)
	}
	proof := pass()
	proof.Pair = pair
	return proof
}

// newSDLRuntimePair joins the admitted stage record with the checked module selection.
func newSDLRuntimePair(stage, modules []byte) (*sdlRuntimePair, error) {
	pair := &sdlRuntimePair{RuntimeVersion: sdlRuntimeVersion, RuntimeSum: sdlRuntimeSum, RuntimeCommit: sdlRuntimeCommit}
	if err := json.Unmarshal(stage, pair); err != nil {
		return nil, err
	}
	if !objectID(pair.SourceSHA) || !objectID(pair.SourceTree) || len(pair.ArchiveSHA256) != sha256.Size*2 {
		return nil, errors.New("SDL stage record has no exact source identity")
	}
	decoder := json.NewDecoder(bytes.NewReader(modules))
	for decoder.More() {
		var m sdlRuntimeModule
		if err := decoder.Decode(&m); err != nil {
			return nil, err
		}
		pair.Modules = append(pair.Modules, strings.TrimSuffix(m.Path+"@"+m.Version, "@"))
	}
	return pair, nil
}

// verifyCache checks the extracted modules before Go compiles them.
func (s *sdlRuntimeRun) verifyCache(ctx context.Context) stageResult {
	_, result := s.goSDL(ctx, "mod", "verify", s.modfileFlag())
	return result
}

func checkSDLRuntimeModule(m sdlRuntimeModule, dir string) error {
	if m.Replace != nil || (m.Main && (m.Path != sdlRuntimeSDL || m.Dir != dir)) || (m.Path == sdlRuntimeSDL && !m.Main) || (m.Path == sdlRuntimePath && m.Version != sdlRuntimeVersion) {
		return errors.New("runtime resolution contains a replacement or a foreign module")
	}
	return nil
}

func checkSDLRuntimeResolution(modules, packages []byte, dir string) error {
	if err := checkSDLRuntimeModules(modules, dir); err != nil {
		return err
	}
	return checkSDLRuntimePackages(packages, dir)
}

func checkSDLRuntimeModules(modules []byte, dir string) error {
	mainCount, runtimeCount := 0, 0
	decoder := json.NewDecoder(bytes.NewReader(modules))
	for {
		var m sdlRuntimeModule
		err := decoder.Decode(&m)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if err := checkSDLRuntimeModule(m, dir); err != nil {
			return err
		}
		if m.Main {
			mainCount++
		}
		if m.Path == sdlRuntimePath {
			runtimeCount++
		}
	}
	if mainCount != 1 || runtimeCount != 1 {
		return errors.New("runtime resolution requires one SDL main module and one pinned runtime")
	}
	return nil
}

func checkSDLRuntimePackage(p sdlRuntimePackage, dir string) (bool, error) {
	if p.Module != nil {
		if err := checkSDLRuntimeModule(*p.Module, dir); err != nil {
			return false, err
		}
	}
	isSDL := p.ImportPath == sdlRuntimeSDL || strings.HasPrefix(p.ImportPath, sdlRuntimeSDL+"/")
	if isSDL || (p.Module != nil && p.Module.Path == sdlRuntimeSDL) {
		if p.Module == nil || p.Module.Path != sdlRuntimeSDL || !sdlRuntimeWithin(dir, p.Dir) {
			return false, errors.New("an SDL package is outside the staged module")
		}
		return true, nil
	}
	return false, nil
}

func checkSDLRuntimePackages(packages []byte, dir string) error {
	sdlCount := 0
	decoder := json.NewDecoder(bytes.NewReader(packages))
	for {
		var p sdlRuntimePackage
		err := decoder.Decode(&p)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		isSDL, err := checkSDLRuntimePackage(p, dir)
		if err != nil {
			return err
		}
		if isSDL {
			sdlCount++
		}
	}
	if sdlCount == 0 {
		return errors.New("runtime resolution has no staged SDL packages")
	}
	return nil
}

func sdlRuntimeWithin(root, dir string) bool {
	rel, err := filepath.Rel(root, dir)
	return err == nil && (rel == "." || filepath.IsLocal(rel))
}

func (s *sdlRuntimeRun) fixtures(ctx context.Context) stageResult {
	if result := runCommand(command(ctx, s.dir, "git", "cat-file", "-e", sdlRuntimeFixtures+"^{commit}")); result.ExitCode != 0 {
		return refusal(statusFailed, "runtime fixture commit is unavailable", 1)
	}
	tree, result := captureCommand(command(ctx, s.dir, "git", "rev-parse", sdlRuntimeFixtures+":contracts"))
	if result.ExitCode != 0 || strings.TrimSpace(string(tree)) != "7f8d53f24ab48bfe1801fee04cfb5908dc71d97a" {
		return refusal(statusFailed, "runtime fixture contracts tree differs from the pin", 1)
	}
	dir := filepath.Join(s.private, ".tools/fixtures")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return sdlRuntimeFailure(err)
	}
	archive := filepath.Join(s.private, "fixtures.tar")
	args := []string{"archive", "--format=tar", "--output=" + archive, sdlRuntimeFixtures, "--",
		"contracts/fixtures", "contracts/schemas", "contracts/realization-envelopes",
		"implementations/go/contract/admission/testdata", "implementations/go/contract/runtime/testdata",
		"implementations/go/processor/testdata", "implementations/go/processor/realization/testdata",
		"implementations/go/processor/trial/testdata", "implementations/go/internal/parity/testdata",
		"docs/public/_static/examples/first-scenario.sdl.yaml", "docs/public/guides/cli.md",
		"docs/public/sdl/validate-compile-plan.md", "docs/public/tutorials/first-scenario.md",
		"examples/scenarios/guided-web-probe.sdl.yaml"}
	if result := runCommand(command(ctx, s.dir, "git", args...)); result.ExitCode != 0 {
		return result
	}
	if result := runCommand(command(ctx, s.private, "tar", "-xf", archive, "-C", dir)); result.ExitCode != 0 {
		return result
	}
	for _, target := range sdlRuntimeTargets() {
		work := filepath.Join(s.private, "implementations/go", target.pkg)
		if err := os.MkdirAll(work, 0700); err != nil {
			return sdlRuntimeFailure(err)
		}
		source := filepath.Join(s.runtimeDir, target.pkg, "testdata")
		if _, err := os.Stat(source); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return sdlRuntimeFailure(err)
		}
		if err := os.CopyFS(filepath.Join(work, "testdata"), os.DirFS(source)); err != nil {
			return sdlRuntimeFailure(err)
		}
	}
	return pass()
}

func (s *sdlRuntimeRun) compile(ctx context.Context) stageResult {
	for _, target := range sdlRuntimeTargets() {
		_, result := s.goSDL(ctx, "test", "-c", sdlReadonly, s.modfileFlag(), "-o", s.binary(target.pkg), sdlRuntimePath+"/"+target.pkg)
		if result.ExitCode != 0 {
			return result
		}
	}
	return pass()
}

func (s *sdlRuntimeRun) binary(pkg string) string {
	return filepath.Join(s.private, filepath.Base(pkg)+".test")
}

func (s *sdlRuntimeRun) tests(ctx context.Context) stageResult {
	proof := pass()
	for _, target := range sdlRuntimeTargets() {
		dir := filepath.Join(s.private, "implementations/go", target.pkg)
		data, result := captureCommand(command(ctx, dir, "go", "tool", "test2json", "-p", sdlRuntimePath+"/"+target.pkg,
			s.binary(target.pkg), "-test.v=test2json", "-test.count=1", "-test.timeout=5m", "-test.run", exactPattern(target.tests)))
		if result.ExitCode != 0 {
			return result
		}
		result = checkSDLRuntimeTests(data, target.tests)
		if result.ExitCode != 0 {
			return result
		}
		proof.Tests = append(proof.Tests, result.Tests...)
	}
	return proof
}

func checkSDLRuntimeTests(data []byte, wanted []string) stageResult {
	completed, skipped, err := observedTests(data, wanted)
	result := pass()
	if err != nil || len(wanted) == 0 || len(completed) != len(wanted) || len(skipped) != 0 {
		result = refusal(statusFailed, "a required runtime test did not pass", 1)
	}
	result.Tests, result.SkippedTests = completed, skipped
	return result
}

func sdlRuntimeDigests(source, modfile string) (map[string][32]byte, error) {
	digests := map[string][32]byte{}
	hash := func(name string) error {
		digest, err := sdlRuntimeFileDigest(name)
		if err != nil {
			return err
		}
		digests[name] = digest
		return nil
	}

	err := filepath.WalkDir(source, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return errors.New("staged SDL source contains a special file")
		}
		return hash(name)
	})
	if err != nil {
		return nil, err
	}
	for _, name := range []string{modfile, strings.TrimSuffix(modfile, ".mod") + ".sum"} {
		if err := hash(name); err != nil {
			return nil, err
		}
	}
	return digests, nil
}

func checkSDLRuntimeUnchanged(before, after map[string][32]byte) error {
	if len(before) == 0 || !maps.Equal(before, after) {
		return errors.New("staged SDL source or private module files changed")
	}
	return nil
}

func (s *sdlRuntimeRun) unchanged(context.Context) stageResult {
	after, err := sdlRuntimeDigests(filepath.Join(s.sdlStage(), "source"), s.modfile)
	if err != nil {
		return sdlRuntimeFailure(err)
	}
	return sdlRuntimeFailure(checkSDLRuntimeUnchanged(s.before, after))
}

func sdlRuntimeFailure(err error) stageResult {
	if err != nil {
		return refusal(statusFailed, err.Error(), 1)
	}
	return pass()
}

func sdlRuntimeFileDigest(name string) ([32]byte, error) {
	root, err := os.OpenRoot(filepath.Dir(name))
	if err != nil {
		return [32]byte{}, err
	}
	defer func() { _ = root.Close() }()
	file, err := root.Open(filepath.Base(name))
	if err != nil {
		return [32]byte{}, err
	}
	defer func() { _ = file.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, file); err != nil {
		return [32]byte{}, err
	}
	return [32]byte(h.Sum(nil)), nil
}
