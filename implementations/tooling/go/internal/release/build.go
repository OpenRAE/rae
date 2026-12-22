package release

import (
	"context"
	"debug/buildinfo"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"golang.org/x/mod/modfile"

	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

type buildResult struct {
	subjects  []subject
	info      *debug.BuildInfo
	mod, sum  []byte
	graph     []string
	toolchain string
}

type outputDirectory struct {
	root, parent *os.Root
	name         string
}

func reserveOutput(name string) (*outputDirectory, error) {
	parent, err := openDirectory(filepath.Dir(name))
	if err != nil {
		return nil, err
	}
	base := filepath.Base(name)
	if !safeName(base) {
		_ = parent.Close()
		return nil, refuse(pathUnsafeCode)
	}
	if err = parent.Mkdir(base, 0o700); err != nil {
		_ = parent.Close()
		return nil, refuse(outputUnavailableCode)
	}
	root, err := parent.OpenRoot(base)
	if err != nil {
		_ = parent.RemoveAll(base)
		_ = parent.Close()
		return nil, refuse(outputUnavailableCode)
	}
	return &outputDirectory{root: root, parent: parent, name: base}, nil
}

func (o *outputDirectory) close()         { _ = o.root.Close(); _ = o.parent.Close() }
func (o *outputDirectory) discard() error { return o.parent.RemoveAll(o.name) }

func createOutput(name string) (*os.Root, error) {
	output, err := reserveOutput(name)
	if err != nil {
		return nil, err
	}
	_ = output.parent.Close()
	return output.root, nil
}

func buildRelease(ctx context.Context, opts options, identity releaseIdentity, p releaseProfile, policy map[string]string) error {
	distOutput, err := reserveOutput(opts.dist)
	if err != nil {
		return err
	}
	defer distOutput.close()
	dist := distOutput.root
	ok := false
	defer func() {
		if !ok {
			_ = distOutput.discard()
		}
	}()
	evidenceOutput, err := reserveOutput(opts.evidence)
	if err != nil {
		return err
	}
	defer evidenceOutput.close()
	evidence := evidenceOutput.root
	defer func() {
		if !ok {
			_ = evidenceOutput.discard()
		}
	}()
	workspace, err := os.MkdirTemp("", "rae-release-*")
	if err != nil {
		return refuse(outputUnavailableCode)
	}
	defer func() { _ = os.RemoveAll(workspace) }()
	result, err := constructArtifacts(ctx, opts, identity, p, dist, workspace)
	if err != nil {
		return err
	}
	if err = writeReleaseEvidence(opts, identity, p, policy, evidence, result); err != nil {
		return err
	}
	ok = true
	return nil
}

func writeReleaseEvidence(opts options, identity releaseIdentity, p releaseProfile, policy map[string]string, evidence *os.Root, result buildResult) error {
	index := releaseIndex{Schema: indexSchema, Release: identity, Policy: policy, Subjects: result.subjects}
	version, err := releaseVersion(identity.Tag, p)
	if err != nil {
		return err
	}
	if err = writeSubjectSBOMs(evidence, result, version); err != nil {
		return err
	}
	actions, err := governance.ReleaseWorkflowActions(opts.repo, nativeWorkflow)
	if err != nil {
		return refuse("workflow-input-invalid")
	}
	toolchain, err := governance.SelectArtifact(opts.repo, governance.ArtifactRequest{ArtifactID: "go", Version: result.toolchain, PlatformID: "linux-x86_64", ProfileID: "public-linux-x86_64"})
	if err != nil {
		return refuse(toolchainUnavailableCode)
	}
	inventory := buildInventory{Schema: "raes-go-build-inventory/v1", Release: identity, Policy: policy, Subjects: result.subjects, Smokes: map[string]string{"source-rebuild": passedStatus, "mcp-initialize": passedStatus, "mcp-tools": passedStatus}, BuildInputs: map[string]any{"go_version": result.toolchain, "go_toolchain": toolchain, "goos": "linux", "goarch": "amd64", "cgo_enabled": false, "flags": []string{"-trimpath", "-buildvcs=false", "-mod=readonly"}, "ldflags": "-X " + p.ModulePath + "/internal/base/release.buildVersion=" + version, "module_locks": map[string]string{"go_mod_sha256": digestBytes(result.mod), "go_sum_sha256": digestBytes(result.sum)}, "actions": actions, "native_inputs": []string{}, "runner": map[string]any{"selected": "ubuntu-24.04", "observed": false}}}
	if checkErr := writeNewJSON(evidence, inventoryFilename, inventory); checkErr != nil {
		return checkErr
	}
	names, err := expectedNames(p, identity.Tag)
	if err != nil {
		return err
	}
	for name := range requiredEvidence(names) {
		record, err := fileIdentity(evidence, name)
		if err != nil {
			return err
		}
		index.Evidence = append(index.Evidence, record)
	}
	sortAssets(index.Evidence)
	if checkErr := writeNewJSON(evidence, indexFilename, index); checkErr != nil {
		return checkErr
	}
	if checkErr := validateIndex(index, p); checkErr != nil {
		return checkErr
	}
	return nil
}

func writeSubjectSBOMs(evidence *os.Root, result buildResult, version string) error {
	var err error
	for _, record := range result.subjects {
		info := result.info
		if record.Role == sourceRole {
			info, err = sourceModuleInfo(info, result.mod, result.sum)
			if err != nil {
				return err
			}
		}
		data, err := renderSBOM(record, version, info, result.mod, result.sum, result.graph)
		if err != nil {
			return err
		}
		if checkErr := writeNew(evidence, record.File.Filename+sbomSuffix, append(data, '\n')); checkErr != nil {
			return checkErr
		}
	}
	return nil
}

type artifactBuild struct {
	opts                        options
	identity                    releaseIdentity
	profile                     releaseProfile
	dist                        *os.Root
	workspace                   string
	result                      buildResult
	source                      []byte
	sourceRoot, binary, version string
	names                       map[string]string
	args                        []string
}

func constructArtifacts(ctx context.Context, opts options, identity releaseIdentity, p releaseProfile, dist *os.Root, workspace string) (buildResult, error) {
	b := artifactBuild{opts: opts, identity: identity, profile: p, dist: dist, workspace: workspace}
	if err := b.prepare(ctx); err != nil {
		return buildResult{}, err
	}
	if err := b.compile(ctx); err != nil {
		return buildResult{}, err
	}
	if err := b.packageAndSmoke(ctx); err != nil {
		return buildResult{}, err
	}
	return b.result, nil
}

func (b *artifactBuild) prepare(ctx context.Context) error {
	git := func(args ...string) ([]byte, error) {
		data, err := execute(ctx, "/usr/bin/git", b.opts.candidate, args, releaseEnvironment(false), nil, artifactLimit)
		if err != nil {
			return nil, refuse("release-source-unavailable")
		}
		return data, nil
	}
	typeData, err := git("cat-file", "-t", b.identity.SourceSHA)
	if err != nil || strings.TrimSpace(string(typeData)) != "commit" {
		return refuse("release-source-unavailable")
	}
	version, err := releaseVersion(b.identity.Tag, b.profile)
	if err != nil {
		return err
	}
	names, err := expectedNames(b.profile, b.identity.Tag)
	if err != nil {
		return err
	}
	var source []byte
	if b.opts.command == buildSDLOperation {
		opts := b.opts
		opts.sourceSHA, opts.tag = b.identity.SourceSHA, b.identity.Tag
		files, sourceErr := sdlSourceInventory(ctx, opts, true)
		if sourceErr != nil {
			return sourceErr
		}
		source, err = archiveSDLSource(files)
		if err == nil {
			err = verifySDLSource(ctx, opts, source, true)
		}
	} else {
		source, err = git("archive", "--format=tar.gz", "--mtime=1970-01-01T00:00:00Z", b.identity.SourceSHA+"^{tree}", "--", b.profile.ModuleDir, "contracts", "specs", licenseFilename, noticesFilename)
	}
	if err != nil {
		return err
	}
	if checkErr := writeNew(b.dist, names[sourceRole], source); checkErr != nil {
		return checkErr
	}
	sourceRoot := filepath.Join(b.workspace, sourceRole)
	if checkErr := extractArchive(ctx, source, sourceRoot); checkErr != nil {
		return checkErr
	}
	b.version = version
	b.names = names
	b.source = source
	b.sourceRoot = sourceRoot
	return nil
}

func (b *artifactBuild) compile(ctx context.Context) error {
	moduleRoot := filepath.Join(b.sourceRoot, b.profile.ModuleDir)
	modRoot, err := openDirectory(moduleRoot)
	if err != nil {
		return err
	}
	defer func() { _ = modRoot.Close() }()
	b.result.mod, b.result.sum, err = sourceMetadata(modRoot, b.profile)
	if err != nil {
		return err
	}
	if _, checkErr := goCommand(ctx, moduleRoot, "mod", "download"); checkErr != nil {
		return checkErr
	}
	if _, checkErr := goCommand(ctx, moduleRoot, "mod", "verify"); checkErr != nil {
		return checkErr
	}
	graph, err := goCommand(ctx, moduleRoot, "mod", "graph")
	if err != nil {
		return err
	}
	b.result.graph = strings.Split(strings.TrimSpace(string(graph)), "\n")
	if b.opts.command == buildSDLOperation {
		modules, err := goCommand(ctx, moduleRoot, "list", "-m", "-json", "all")
		if err != nil {
			return err
		}
		if err = checkSDLResolution(modules, moduleRoot, b.result.mod, b.result.sum); err != nil {
			return err
		}
	}
	binary := filepath.Join(b.workspace, b.profile.Binary)
	linker := "-X " + b.profile.ModulePath + "/internal/base/release.buildVersion=" + b.version
	args := []string{buildOperation, "-mod=readonly", "-trimpath", "-buildvcs=false", "-ldflags", linker, "-o", binary, "./cmd/" + b.profile.Binary}
	if _, checkErr := goCommand(ctx, moduleRoot, args...); checkErr != nil {
		return checkErr
	}
	b.binary = binary
	b.args = args
	if err := b.inspect(); err != nil {
		return err
	}
	if b.opts.command == buildSDLOperation {
		return checkSDLDependencies(b.result.info, b.result.mod, b.result.sum, b.result.graph)
	}
	return nil
}

func (b *artifactBuild) inspect() error {
	var err error
	b.result.info, err = buildinfo.ReadFile(b.binary)
	if err != nil {
		return refuse("release-build-info-invalid")
	}
	if b.result.info.Path != b.profile.ModulePath+"/cmd/"+b.profile.Binary {
		return refuse("release-build-info-invalid")
	}
	b.result.toolchain, err = governance.LockedVersion(b.opts.repo, "go")
	if err != nil {
		return refuse(toolchainUnavailableCode)
	}
	if b.result.info.GoVersion != "go"+b.result.toolchain {
		return refuse(toolchainUnavailableCode)
	}
	if _, checkErr := lockedModules(b.result.info, b.result.mod, b.result.sum); checkErr != nil {
		return checkErr
	}
	if checkErr := buildSettings(b.result.info, linuxAMD64Role); checkErr != nil {
		return checkErr
	}
	return nil
}

func (b *artifactBuild) packageAndSmoke(ctx context.Context) error {
	if checkErr := rebuildSource(ctx, b.source, b.workspace, b.profile, b.args, b.binary); checkErr != nil {
		return checkErr
	}
	archive, executable, err := packageExecutable(ctx, b.binary, b.sourceRoot, b.profile, b.result.info)
	if err != nil {
		return err
	}
	if checkErr := writeNew(b.dist, b.names[linuxAMD64Role], archive); checkErr != nil {
		return checkErr
	}
	extracted := filepath.Join(b.workspace, "installed")
	if checkErr := extractArchive(ctx, archive, extracted); checkErr != nil {
		return checkErr
	}
	if checkErr := smokeMCP(ctx, filepath.Join(extracted, b.profile.Binary), b.version); checkErr != nil {
		return checkErr
	}
	expected := []subject{
		{Role: sourceRole, File: asset{Filename: b.names[sourceRole], Size: int64(len(b.source)), SHA256: digestBytes(b.source)}},
		{Role: linuxAMD64Role, File: asset{Filename: b.names[linuxAMD64Role], Size: int64(len(archive)), SHA256: digestBytes(archive)}, Executable: &executable},
	}
	if err = verifyDistributions(ctx, b.dist, expected, b.profile); err != nil {
		return err
	}
	installed, err := openDirectory(extracted)
	if err != nil {
		return err
	}
	defer func() { _ = installed.Close() }()
	if err = matchAsset(installed, executable, "admission-subject-missing", "admission-executable-digest-mismatch"); err != nil {
		return err
	}
	b.result.subjects = expected

	return nil
}

func rebuildSource(ctx context.Context, source []byte, workspace string, p releaseProfile, args []string, binary string) error {
	rebuild := filepath.Join(workspace, "rebuilt-source")
	if checkErr := extractArchive(ctx, source, rebuild); checkErr != nil {
		return checkErr
	}
	rebuilt := filepath.Join(workspace, "rebuilt-"+p.Binary)
	args = append([]string{}, args...)
	args[len(args)-2] = rebuilt
	if _, checkErr := goCommand(ctx, filepath.Join(rebuild, p.ModuleDir), args...); checkErr != nil {
		return checkErr
	}
	root, err := openDirectory(workspace)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	first, err := fileIdentity(root, filepath.Base(binary))
	if err != nil {
		return err
	}
	second, err := fileIdentity(root, filepath.Base(rebuilt))
	if err != nil {
		return err
	}
	if first.Size != second.Size || first.SHA256 != second.SHA256 {
		return refuse("release-source-rebuild-mismatch")
	}
	return nil
}

func sourceModuleInfo(binary *debug.BuildInfo, modData, sumData []byte) (*debug.BuildInfo, error) {
	mod, err := modfile.Parse(goModFilename, modData, nil)
	if err != nil || mod.Module == nil {
		return nil, refuse("runtime-dependency-unlocked")
	}
	sums := map[string]string{}
	for line := range strings.SplitSeq(string(sumData), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 3 {
			sums[fields[0]+" "+fields[1]] = fields[2]
		}
	}
	info := &debug.BuildInfo{GoVersion: binary.GoVersion, Main: binary.Main}
	for _, entry := range mod.Require {
		info.Deps = append(info.Deps, &debug.Module{Path: entry.Mod.Path, Version: entry.Mod.Version, Sum: sums[entry.Mod.Path+" "+entry.Mod.Version]})
	}
	return info, nil
}

func sourceMetadata(root *os.Root, profile releaseProfile) ([]byte, []byte, error) {
	modData, err := readRegularBytes(root, goModFilename, evidenceLimit)
	if err != nil {
		return nil, nil, err
	}
	sumData, err := readRegularBytes(root, goSumFilename, evidenceLimit)
	if err != nil {
		return nil, nil, err
	}
	mod, err := modfile.Parse(goModFilename, modData, nil)
	if err != nil || mod.Module == nil || mod.Module.Mod.Path != profile.ModulePath || len(mod.Replace) > 0 {
		return nil, nil, refuse("runtime-dependency-unlocked")
	}
	return modData, sumData, nil
}

func sortAssets(assets []asset) {
	slices.SortFunc(assets, func(a, b asset) int { return strings.Compare(a.Filename, b.Filename) })
}

func goCommand(ctx context.Context, root string, args ...string) ([]byte, error) {
	goPath, err := exec.LookPath("go")
	if err != nil {
		return nil, refuse(toolchainUnavailableCode)
	}
	goPath, err = filepath.Abs(goPath)
	if err != nil {
		return nil, refuse(toolchainUnavailableCode)
	}
	child, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	data, err := execute(child, goPath, root, args, releaseEnvironment(false), nil, evidenceLimit)
	if err != nil {
		return nil, refuse("release-build-failed")
	}
	return data, nil
}
