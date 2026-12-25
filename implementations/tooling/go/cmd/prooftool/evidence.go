package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

const readOnlyModuleFlag = "-mod=readonly"
const trimPathFlag = "-trimpath"

const (
	proofRepository  = "OpenRAE/sdl"
	toolingModule    = "implementations/tooling/go"
	productModule    = "implementations/go"
	productVersion   = "v0.0.0-20261216210907-98e50ccc89f9"
	productRevision  = "98e50ccc89f9aa38a9c9d2dbbc26adaa8e1f8429"
	proofPackage     = "./cmd/prooftool"
	buildRecordLimit = 32 << 20
)

type materialPin struct {
	Repository string `json:"repository"`
	Revision   string `json:"revision"`
	Path       string `json:"path"`
	SHA256     string `json:"sha256"`
}

type buildModule struct {
	Path    string `json:"path"`
	Version string `json:"version"`
	Sum     string `json:"sum"`
}

type buildInputRecord struct {
	Version       int           `json:"version"`
	Repository    string        `json:"repository"`
	Revision      string        `json:"revision"`
	BinarySHA256  string        `json:"binary_sha256"`
	GoVersion     string        `json:"go_version"`
	Toolchain     string        `json:"go_archive_sha256"`
	Configuration []string      `json:"build_configuration"`
	Checkout      []materialPin `json:"checkout_inputs"`
	Modules       []buildModule `json:"modules"`
	Sources       []materialPin `json:"build_sources"`
}

func proofInputs(ctx context.Context, root string, args []string, out io.Writer) error {
	var goBinary, toolchain string
	err := options("inputs", args, func(flags *flag.FlagSet) {
		flags.StringVar(&goBinary, "go-executable", "", "admitted Go executable")
		flags.StringVar(&toolchain, "go-archive-sha256", "", "admitted Go archive digest")
	})
	if err != nil {
		return err
	}
	if !filepath.IsAbs(goBinary) || !digestPattern.MatchString(toolchain) {
		return usageError("inputs requires --go-executable and --go-archive-sha256")
	}
	record, err := recordBuildInputs(ctx, root, goBinary, toolchain)
	if err != nil {
		return err
	}
	return writeJSON(out, record)
}

func recordBuildInputs(ctx context.Context, root, goBinary, toolchain string) (buildInputRecord, error) {
	revision, err := proofRevision(ctx, root)
	if err != nil {
		return buildInputRecord{}, err
	}
	record, err := ownBuildIdentity(revision)
	if err != nil {
		return buildInputRecord{}, err
	}
	record.Toolchain = toolchain
	repo, err := os.OpenRoot(root)
	if err != nil {
		return buildInputRecord{}, err
	}
	defer func() { _ = repo.Close() }()
	manifest, err := proofJSON(repo, manifestPath)
	if err != nil {
		return buildInputRecord{}, err
	}
	record.Checkout, err = proofMaterial(repo, manifest, revision)
	if err != nil {
		return buildInputRecord{}, err
	}
	record.Sources, err = listBuildSources(ctx, root, goBinary, record)
	if err != nil {
		return buildInputRecord{}, err
	}
	if err := verifyGitInputs(ctx, root, slices.Concat(record.Checkout, record.Sources)); err != nil {
		return buildInputRecord{}, err
	}
	if err := verifyProofRebuild(ctx, root, goBinary, record.BinarySHA256); err != nil {
		return buildInputRecord{}, err
	}
	return record, nil
}

var (
	revisionPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
	digestPattern   = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

func proofRevision(ctx context.Context, root string) (string, error) {
	output, err := proofGit(ctx, root, 256, "rev-parse", "--verify", "HEAD")
	revision := strings.TrimSpace(string(output))
	if err != nil || !revisionPattern.MatchString(revision) {
		return "", refusal("proof checkout revision is unavailable")
	}
	status, err := proofGit(ctx, root, 4096, "status", "--porcelain", "--untracked-files=no")
	if err != nil || len(status) != 0 {
		return "", refusal("proof input verification requires a clean tracked checkout")
	}
	return revision, nil
}

func proofGit(ctx context.Context, root string, limit int64, arguments ...string) ([]byte, error) {
	bounded, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	prefix := []string{"-C", root, "--no-replace-objects", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null"}
	cmd := exec.CommandContext(bounded, "/usr/bin/git", append(prefix, arguments...)...) // #nosec G204 -- Fixed Git operations and a checkout directory.
	cmd.Env = []string{"PATH=/usr/bin", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1", "GIT_OPTIONAL_LOCKS=0"}
	pipe, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return nil, refusal("proof Git input check could not start")
	}
	output, err := readLimited(pipe, limit)
	if err != nil {
		_ = cmd.Process.Kill()
	}
	return output, errors.Join(err, cmd.Wait())
}

func verifyGitInputs(ctx context.Context, root string, pins []materialPin) error {
	for _, pin := range pins {
		if pin.Repository != proofRepository {
			continue
		}
		committed, err := proofGit(ctx, root, 8<<20, "show", "--end-of-options", pin.Revision+":"+pin.Path)
		if err != nil || bytesDigest(committed) != pin.SHA256 {
			return refusal("proof input differs from its committed bytes: " + pin.Path)
		}
	}
	return nil
}

func ownBuildIdentity(revision string) (buildInputRecord, error) {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return buildInputRecord{}, refusal("proof build identity is unavailable")
	}
	settings := make(map[string]string, len(info.Settings))
	for _, entry := range info.Settings {
		settings[entry.Key] = entry.Value
	}
	if !matchesProofBuildSettings(settings, revision) {
		return buildInputRecord{}, refusal("proof binary was not built with the approved clean Linux amd64 configuration")
	}
	binary, err := os.Executable()
	if err != nil {
		return buildInputRecord{}, err
	}
	digest, err := proofFileDigest(binary, 256<<20)
	if err != nil {
		return buildInputRecord{}, err
	}
	modules := make([]buildModule, 0, len(info.Deps))
	for _, dep := range info.Deps {
		if dep.Replace != nil || dep.Sum == "" {
			return buildInputRecord{}, refusal("proof executable has an unlocked module")
		}
		modules = append(modules, buildModule{Path: dep.Path, Version: dep.Version, Sum: dep.Sum})
	}
	return buildInputRecord{Version: 1, Repository: proofRepository, Revision: revision, BinarySHA256: digest,
		GoVersion: info.GoVersion, Configuration: []string{"GOOS=linux", "GOARCH=amd64", "GOAMD64=v1", "CGO_ENABLED=0", readOnlyModuleFlag, trimPathFlag},
		Modules: modules}, nil
}

func matchesProofBuildSettings(settings map[string]string, revision string) bool {
	return settings["vcs.revision"] == revision && settings["vcs.modified"] == "false" &&
		settings["CGO_ENABLED"] == "0" && settings["GOOS"] == "linux" && settings["GOARCH"] == "amd64" &&
		settings["GOAMD64"] == "v1" && settings[trimPathFlag] == "true" && settings["-buildmode"] == "exe" &&
		settings["-compiler"] == "gc" && supportedHost()
}

func proofGo(ctx context.Context, root, goBinary string, arguments ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, goBinary, arguments...) // #nosec G204 -- The build job supplies the admitted Go executable.
	cmd.Dir = filepath.Join(root, toolingModule)
	cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH=amd64", "GOAMD64=v1", "CGO_ENABLED=0", "GOTOOLCHAIN=local",
		"GOPROXY=off", "GOSUMDB=off", "GOWORK=off", "GOENV=off", "GOEXPERIMENT=", "GOFLAGS="+readOnlyModuleFlag)
	return cmd
}

func verifyProofRebuild(ctx context.Context, root, goBinary, expected string) error {
	stage, err := os.MkdirTemp("", "raes-proof-build-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	executable := filepath.Join(stage, "prooftool")
	bounded, cancel := context.WithTimeout(ctx, 180*time.Second)
	defer cancel()
	cmd := proofGo(bounded, root, goBinary, "build", readOnlyModuleFlag, trimPathFlag, "-buildvcs=true", "-o", executable, proofPackage)
	if runErr := cmd.Run(); runErr != nil {
		return refusal("the proof binary could not be rebuilt with the approved inputs")
	}
	actual, err := proofFileDigest(executable, 256<<20)
	if err != nil || actual != expected {
		return refusal("the proof binary differs from the build of the approved inputs")
	}
	return nil
}

func proofFileDigest(path string, limit int64) (string, error) {
	file, err := os.Open(path) // #nosec G304 -- Caller provides a verified Go input or the running executable.
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()
	stat, err := file.Stat()
	if err != nil || !stat.Mode().IsRegular() {
		return "", refusal("proof source file is unavailable")
	}
	return digestReader(file, limit)
}

func digestReader(file io.Reader, limit int64) (string, error) {
	hash := sha256.New()
	count, err := io.Copy(hash, io.LimitReader(file, limit+1))
	if err != nil || count > limit {
		return "", refusal("proof source exceeds verification bounds or could not be read")
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func admittedInputPaths(manifest proofObject) []string {
	paths := []string{manifestPath, sessionRoot, theoryPath, toolingModule + "/go.mod", toolingModule + "/go.sum",
		contractPathPrefix + taxonomyFile, contractPathPrefix + profileFile,
		"implementations/tooling/artifacts.lock.json", "implementations/tooling/admission-policy.json",
		"implementations/tooling/selector-bindings.json", "implementations/tooling/profiles/development-profiles.json"}
	for _, name := range []string{"semantic_sources", "dependencies"} {
		for _, raw := range items(manifest[name]) {
			paths = append(paths, text(object(raw)["path"]))
		}
	}
	for _, raw := range items(object(manifest["toolchain"])["tool_sources"]) {
		paths = append(paths, text(object(raw)["path"]))
	}
	return paths
}

func proofMaterial(repo *os.Root, manifest proofObject, revision string) ([]materialPin, error) {
	paths := admittedInputPaths(manifest)
	slices.Sort(paths)
	paths = slices.Compact(paths)
	pins := make([]materialPin, 0, len(paths))
	for _, path := range paths {
		if origin, digest, retired := governance.RetiredSource(path); retired {
			pins = append(pins, materialPin{Repository: proofRepository, Revision: origin, Path: path, SHA256: digest})
			continue
		}
		file, err := openProofFile(repo, path)
		if err != nil {
			return nil, err
		}
		sum, err := digestReader(file, 8<<20)
		_ = file.Close()
		if err != nil {
			return nil, err
		}
		pins = append(pins, materialPin{Repository: proofRepository, Revision: revision, Path: path, SHA256: sum})
	}
	return pins, nil
}

type listedModule struct {
	Path    string `json:"Path"`
	Version string `json:"Version"`
	Dir     string `json:"Dir"`
	Main    bool   `json:"Main"`
}

type buildPackage struct {
	Dir          string        `json:"Dir"`
	Standard     bool          `json:"Standard"`
	Module       *listedModule `json:"Module"`
	GoFiles      []string      `json:"GoFiles"`
	CgoFiles     []string      `json:"CgoFiles"`
	CFiles       []string      `json:"CFiles"`
	CXXFiles     []string      `json:"CXXFiles"`
	MFiles       []string      `json:"MFiles"`
	HFiles       []string      `json:"HFiles"`
	FFiles       []string      `json:"FFiles"`
	SFiles       []string      `json:"SFiles"`
	SwigFiles    []string      `json:"SwigFiles"`
	SwigCXXFiles []string      `json:"SwigCXXFiles"`
	SysoFiles    []string      `json:"SysoFiles"`
	EmbedFiles   []string      `json:"EmbedFiles"`
}

func listBuildSources(ctx context.Context, root, goBinary string, record buildInputRecord) ([]materialPin, error) {
	bounded, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	cmd := proofGo(bounded, root, goBinary, "list", readOnlyModuleFlag, "-deps", "-json", proofPackage)
	pipe, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return nil, refusal("Go proof input inventory could not start")
	}
	pins, err := decodeBuildSources(io.LimitReader(pipe, buildRecordLimit+1), record)
	if err != nil {
		_ = cmd.Process.Kill()
	}
	waitErr := cmd.Wait()
	if err != nil || waitErr != nil || len(pins) == 0 {
		return nil, refusal("Go proof input inventory could not be verified")
	}
	return pins, nil
}

func decodeBuildSources(input io.Reader, record buildInputRecord) ([]materialPin, error) {
	result := map[string]materialPin{}
	decoder := json.NewDecoder(input)
	for {
		var pkg buildPackage
		if err := decoder.Decode(&pkg); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, err
		}
		if pkg.Standard {
			continue
		}
		if err := appendPackagePins(result, pkg, record); err != nil {
			return nil, err
		}
	}
	names := make([]string, 0, len(result))
	for key := range result {
		names = append(names, key)
	}
	slices.Sort(names)
	pins := make([]materialPin, 0, len(names))
	for _, key := range names {
		pins = append(pins, result[key])
	}
	return pins, nil
}

func appendPackagePins(result map[string]materialPin, pkg buildPackage, record buildInputRecord) error {
	if pkg.Module == nil || !filepath.IsAbs(pkg.Module.Dir) {
		return refusal("proof package has no verified source module")
	}
	files := slices.Concat(pkg.GoFiles, pkg.CgoFiles, pkg.CFiles, pkg.CXXFiles, pkg.MFiles, pkg.HFiles, pkg.FFiles,
		pkg.SFiles, pkg.SwigFiles, pkg.SwigCXXFiles, pkg.SysoFiles, pkg.EmbedFiles)
	identity, revision, prefix := moduleSourceIdentity(*pkg.Module, record)
	if identity == "" {
		return refusal("proof package source module was not linked into the executable")
	}
	for _, name := range files {
		if !insideRepo(name) || len(result) >= 10000 {
			return refusal("unsafe or excessive proof build inputs")
		}
		path := filepath.Join(pkg.Dir, name)
		relative, err := filepath.Rel(pkg.Module.Dir, path)
		if err != nil || !insideRepo(relative) {
			return refusal("proof build input escapes its source module")
		}
		sum, err := proofFileDigest(path, 8<<20)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(filepath.Join(prefix, relative))
		key := identity + ":" + revision + ":" + relative
		pin := materialPin{Repository: identity, Revision: revision, Path: relative, SHA256: sum}
		if previous, found := result[key]; found && previous != pin {
			return refusal("proof build source changed during collection")
		}
		result[key] = pin
	}
	return nil
}

func moduleSourceIdentity(module listedModule, record buildInputRecord) (string, string, string) {
	if module.Main {
		if module.Path != "github.com/OpenRAE/rae/"+toolingModule {
			return "", "", ""
		}
		return proofRepository, record.Revision, toolingModule
	}
	for _, locked := range record.Modules {
		if locked.Path != module.Path || locked.Version != module.Version {
			continue
		}
		if locked.Path == "github.com/OpenRAE/rae/"+productModule {
			if locked.Version != productVersion {
				break
			}
			return "OpenRAE/rae", productRevision, productModule
		}
		return locked.Path, locked.Version, ""
	}
	return "", "", ""
}

type proofRecordOptions struct {
	build, expectedSHA, output string
}

func completeProof(ctx context.Context, root string, repo *os.Root, manifest proofObject, session proofSession, opts proofRecordOptions) error {
	var input buildInputRecord
	if opts.build != "" {
		record, err := validateBuildHandoff(ctx, root, repo, manifest, opts.build, opts.expectedSHA)
		if err != nil {
			return err
		}
		input = record
	}
	result, err := replayIsabelle(ctx, root, session)
	if err != nil || opts.output == "" {
		return err
	}
	return saveProofRecord(opts.output, input, result)
}

func validateBuildHandoff(ctx context.Context, root string, repo *os.Root, manifest proofObject, source, expectedSHA string) (buildInputRecord, error) {
	data, err := readRegular(source, buildRecordLimit)
	if err != nil {
		return buildInputRecord{}, err
	}
	if bytesDigest(data) != expectedSHA {
		return buildInputRecord{}, refusal("Go proof build input record differs from the approved digest")
	}
	var input buildInputRecord
	err = json.Unmarshal(data, &input)
	if err != nil || input.Version != 1 || input.Repository != proofRepository || len(input.Sources) == 0 ||
		!digestPattern.MatchString(input.Toolchain) {
		return buildInputRecord{}, refusal("invalid Go proof build input record")
	}
	revision, err := proofRevision(ctx, root)
	if err != nil {
		return buildInputRecord{}, err
	}
	live, err := ownBuildIdentity(revision)
	if err != nil || input.Revision != revision || input.BinarySHA256 != live.BinarySHA256 ||
		input.GoVersion != live.GoVersion || !slices.Equal(input.Modules, live.Modules) ||
		!slices.Equal(input.Configuration, live.Configuration) {
		return buildInputRecord{}, refusal("Go proof build identity differs from the verified handoff")
	}
	pins, err := proofMaterial(repo, manifest, revision)
	if err != nil || !slices.Equal(input.Checkout, pins) {
		return buildInputRecord{}, refusal("proof checkout inputs differ from the build record")
	}
	if err := verifyGitInputs(ctx, root, pins); err != nil {
		return buildInputRecord{}, err
	}
	return input, nil
}

func saveProofRecord(name string, input buildInputRecord, result map[string]any) error {
	file, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- Output explicitly selected by the operator.
	if err != nil {
		return err
	}
	err = writeJSON(file, map[string]any{"build": input, "result": result})
	return errors.Join(err, file.Close())
}
