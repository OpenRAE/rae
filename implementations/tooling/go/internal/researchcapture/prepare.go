package researchcapture

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const nativeSnapshotProfile = "go-research-observations/v1"
const nativeAnalysisProfile = "go-research-analysis/v1"

type buildModule struct {
	Path    string       `json:"Path"`
	Version string       `json:"Version"`
	Dir     string       `json:"Dir"`
	Sum     string       `json:"Sum"`
	Main    bool         `json:"Main"`
	Replace *buildModule `json:"Replace"`
}
type buildPackage struct {
	Dir          string       `json:"Dir"`
	ImportPath   string       `json:"ImportPath"`
	Standard     bool         `json:"Standard"`
	Module       *buildModule `json:"Module"`
	GoFiles      []string     `json:"GoFiles"`
	CgoFiles     []string     `json:"CgoFiles"`
	CFiles       []string     `json:"CFiles"`
	CXXFiles     []string     `json:"CXXFiles"`
	MFiles       []string     `json:"MFiles"`
	HFiles       []string     `json:"HFiles"`
	FFiles       []string     `json:"FFiles"`
	SFiles       []string     `json:"SFiles"`
	SwigFiles    []string     `json:"SwigFiles"`
	SwigCXXFiles []string     `json:"SwigCXXFiles"`
	SysoFiles    []string     `json:"SysoFiles"`
	EmbedFiles   []string     `json:"EmbedFiles"`
}

func (s evidenceStore) prepareNative(ctx context.Context, opts captureOptions) (string, error) {
	if opts.outputDir == "" || !safePath(opts.outputDir) || path.Clean(opts.outputDir) != opts.outputDir || len(opts.buildClosures) == 0 {
		return "", usageError("prepare requires a local output directory and pinned build closures")
	}
	template, err := s.nativeTemplate(ctx, opts)
	if err != nil {
		return "", err
	}
	state, inventory, err := s.prepareSourceState(ctx, opts)
	if err != nil {
		return "", err
	}
	replay, err := s.invokeInstrument(ctx, template, "recorded", opts, nil)
	if err != nil {
		return "", err
	}
	if !replayPassed(replay) {
		return "", refusal("native preparation requires passing replay observations")
	}
	collected := s.now().UTC().Format(time.RFC3339Nano)
	snapshot, err := canonical(document{profileField: nativeSnapshotProfile, crossingCaptureTextSourceState: state, "captured_at": collected, templatePathField: template.path, templateSHA256Field: template.digest, replayCommand: replay}, true)
	if err != nil {
		return "", err
	}
	reportBytes, err := canonical(replay, false)
	if err != nil {
		return "", err
	}
	analysis, err := canonical(document{profileField: nativeAnalysisProfile, crossingCaptureTextSnapshotPath: snapshotReference, templatePathField: template.path, templateSHA256Field: template.digest, "report_sha256": digest(reportBytes)}, true)
	if err != nil {
		return "", err
	}
	stateBytes, err := canonical(state, false)
	if err != nil {
		return "", err
	}
	inventoryBytes, err := canonical(inventory, true)
	if err != nil {
		return "", err
	}
	run, err := canonical(document{versionField: 1, crossingCaptureTextFamily: s.family.name, crossingCaptureTextProducerSHA256: opts.instrumentSHA, "collected_at": collected, crossingCaptureTextSourceStateSHA256: digest(stateBytes), crossingCaptureTextSourceInventorySHA256: digest(inventoryBytes), templatePathField: template.path, templateSHA256Field: template.digest, crossingCaptureTextSnapshotSHA256: digest(snapshot), crossingCaptureTextAnalysisSHA256: digest(analysis), crossingCaptureTextArtifacts: template.manifest[crossingCaptureTextArtifacts], replayCommand: replay}, true)
	if err != nil {
		return "", err
	}
	files := map[string][]byte{snapshotFile: snapshot, analysisFile: analysis, runFile: run, sourceInventoryFile: inventoryBytes}
	if err = s.writePrepared(ctx, opts.outputDir, files); err != nil {
		return "", err
	}
	result, err := canonical(document{"template": template.path, snapshotLabel: path.Join(opts.outputDir, snapshotFile), analysisLabel: path.Join(opts.outputDir, analysisFile), crossingCaptureTextObservationRun: path.Join(opts.outputDir, runFile), crossingCaptureTextSourceInventory: path.Join(opts.outputDir, sourceInventoryFile), crossingCaptureTextSourceInventorySHA256: digest(inventoryBytes)}, false)
	return string(result), err
}
func replayPassed(report document) bool {
	if !validReplayReport(report) || len(values(report["findings"])) != 0 || len(object(report["cases"])) == 0 {
		return false
	}
	for _, raw := range object(report["cases"]) {
		if object(raw)["validation"] != validationPassed {
			return false
		}
	}
	return true
}

func (s evidenceStore) prepareSourceState(ctx context.Context, opts captureOptions) (document, document, error) {
	revision, posture, err := s.nativeCheckoutIdentity(ctx)
	if err != nil {
		return nil, nil, err
	}
	builder := nativeBuildInputs{store: s, opts: opts, project: map[string]string{}, modules: map[[4]string]document{}, commands: map[string]bool{}}
	if err = builder.collect(ctx); err != nil {
		return nil, nil, err
	}
	modules := builder.modules
	sourceRows, projectRows, tuples, total, err := builder.projectRows(revision)
	if err != nil {
		return nil, nil, err
	}
	var moduleRows []any
	identities := slices.Collect(maps.Keys(modules))
	slices.SortFunc(identities, func(a, b [4]string) int { return slices.Compare(a[:], b[:]) })
	for _, identity := range identities {
		moduleRows = append(moduleRows, modules[identity])
	}
	if moduleRows == nil {
		moduleRows = []any{}
	}
	state := document{profileField: goProfile, "source_repository": referenceRepo, "base_revision": revision, "checkout_state": posture, "implementation_digest": strings.Repeat("0", 64), "sources": sourceRows}
	pins, err := s.goSourcePins(ctx, state, true)
	if err != nil {
		return nil, nil, err
	}
	moduleTuples, err := s.checkModuleSources(ctx, state, pins, moduleRows, opts.moduleCache, sourceLimit-total)
	if err != nil {
		return nil, nil, err
	}
	combined, err := canonical([2]any{tuples, moduleTuples}, false)
	if err != nil {
		return nil, nil, err
	}
	state["implementation_digest"] = digest(combined)
	raw, err := canonical(state, false)
	if err != nil {
		return nil, nil, err
	}
	inventory := document{versionField: json.Number("1"), crossingCaptureTextProducerSHA256: opts.instrumentSHA, crossingCaptureTextSourceStateSHA256: digest(raw), "project_files": projectRows, "module_sources": moduleRows}
	if err = s.checkSourceInventory(ctx, inventory, state, opts.instrumentSHA, opts.moduleCache, true); err != nil {
		return nil, nil, err
	}
	return state, inventory, nil
}
func readBuildClosure(name, pin string) ([]byte, error) {
	if !filepath.IsAbs(name) || !safePath(strings.TrimPrefix(name, "/")) || !digestPattern.MatchString(pin) {
		return nil, refusal("Go build closure requires an absolute path and independent digest")
	}
	current := string(filepath.Separator)
	for part := range strings.SplitSeq(strings.TrimPrefix(filepath.Clean(name), current), current) {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return nil, refusal("Go build closure uses a symbolic link")
		}
	}
	// #nosec G304 -- Absolute unlinked build-closure path and independent digest are checked above.
	file, err := os.Open(name)
	if err != nil {
		return nil, refusal("Go build closure is unavailable")
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 64<<20 {
		return nil, refusal("Go build closure is unsafe or oversized")
	}
	raw, err := io.ReadAll(io.LimitReader(file, 64<<20+1))
	if err != nil || digest(raw) != pin {
		return nil, refusal("Go build closure digest differs")
	}
	return raw, nil
}

func (s evidenceStore) writePrepared(ctx context.Context, target string, files map[string][]byte) error {
	unlock, err := s.familyLock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	return s.writeCapture(target, files)
}

func (s evidenceStore) nativeCheckoutIdentity(ctx context.Context) (string, string, error) {
	revision, err := s.git(ctx, "rev-parse", "--verify", "HEAD")
	if err != nil || !commitPattern.MatchString(revision) {
		return "", "", refusal("native build revision is unavailable")
	}
	status, err := s.git(ctx, "status", "--porcelain", "--untracked-files=all", "--", "implementations/go", "implementations/tooling/go", "contracts")
	if err != nil {
		return "", "", err
	}
	posture := checkoutClean
	if status != "" {
		posture = checkoutModified
	}
	return revision, posture, nil
}

type nativeBuildInputs struct {
	store    evidenceStore
	opts     captureOptions
	project  map[string]string
	modules  map[[4]string]document
	commands map[string]bool
	total    int
}

func (b *nativeBuildInputs) collect(ctx context.Context) error {
	for file, pin := range b.opts.buildClosures {
		raw, err := readBuildClosure(file, pin)
		if err != nil {
			return err
		}
		if err = b.readClosure(ctx, raw); err != nil {
			return err
		}
	}
	required := []string{"github.com/OpenRAE/rae/implementations/go/cmd/researchobserve", "github.com/OpenRAE/rae/implementations/tooling/go/cmd/researchcheck"}
	if b.store.family.name == crossingFamily {
		required = []string{"github.com/OpenRAE/rae/implementations/go/internal/runtime/cmd/crossingobserve", "github.com/OpenRAE/rae/implementations/tooling/go/cmd/researchcheck", "github.com/OpenRAE/rae/implementations/tooling/go/cmd/prooftool"}
	}
	for _, command := range required {
		if !b.commands[command] {
			return refusal("Go build closures omit a native research command")
		}
	}
	for _, name := range []string{"implementations/go/go.mod", "implementations/go/go.sum", "implementations/tooling/go/go.mod", "implementations/tooling/go/go.sum"} {
		if err := b.projectInput(name); err != nil {
			return err
		}
	}
	return nil
}
func (b *nativeBuildInputs) readClosure(ctx context.Context, raw []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	for decoder.More() {
		if err := ctx.Err(); err != nil {
			return err
		}
		var pkg buildPackage
		if err := decoder.Decode(&pkg); err != nil {
			return refusal("invalid Go build closure")
		}
		if err := b.addPackage(pkg); err != nil {
			return err
		}
	}
	if _, err := decoder.Token(); err != io.EOF {
		return refusal("trailing Go build closure data")
	}
	return nil
}
func (b *nativeBuildInputs) addPackage(pkg buildPackage) error {
	if pkg.Standard {
		return nil
	}
	if pkg.Module == nil || pkg.Module.Replace != nil || !filepath.IsAbs(pkg.Dir) || !filepath.IsAbs(pkg.Module.Dir) {
		return refusal("Go build closure has an unpinned or replaced module")
	}
	if pkg.Module.Main {
		b.commands[pkg.ImportPath] = true
	}
	names := slices.Concat(pkg.GoFiles, pkg.CgoFiles, pkg.CFiles, pkg.CXXFiles, pkg.MFiles, pkg.HFiles, pkg.FFiles, pkg.SFiles, pkg.SwigFiles, pkg.SwigCXXFiles, pkg.SysoFiles, pkg.EmbedFiles)
	for _, name := range names {
		if !safePath(name) || !filepath.IsLocal(name) {
			return refusal("unsafe Go build input")
		}
		absolute := filepath.Join(pkg.Dir, name)
		if err := b.addInput(pkg, absolute); err != nil {
			return err
		}
	}
	return nil
}
func (b *nativeBuildInputs) addInput(pkg buildPackage, absolute string) error {
	if !pkg.Module.Main {
		return b.moduleInput(pkg.Module, absolute)
	}
	relative, err := filepath.Rel(b.store.root, absolute)
	relative = filepath.ToSlash(relative)
	if err != nil || !approvedSource(relative) {
		return refusal("Go project source is outside the approved checkout")
	}
	return b.projectInput(relative)
}
func (b *nativeBuildInputs) projectInput(name string) error {
	if b.project[name] != "" {
		return nil
	}
	data, err := b.store.file(name, b.store.sourceFileReadLimit(), true)
	if err != nil {
		return err
	}
	if err = b.admitSize(len(data)); err != nil {
		return err
	}
	b.project[name] = digest(data)
	return nil
}
func (b *nativeBuildInputs) moduleInput(mod *buildModule, absolute string) error {
	relative, err := filepath.Rel(mod.Dir, absolute)
	relative = filepath.ToSlash(relative)
	if err != nil || !safePath(relative) || !validModuleChecksum(mod.Sum) {
		return refusal("Go module input lacks its build checksum")
	}
	identity := [4]string{mod.Path, mod.Version, mod.Sum, relative}
	if b.modules[identity] != nil {
		return nil
	}
	cacheRelative, err := filepath.Rel(b.opts.moduleCache, absolute)
	if err != nil || !filepath.IsLocal(cacheRelative) {
		return refusal("Go module source is outside the approved offline cache")
	}
	cache, err := os.OpenRoot(b.opts.moduleCache)
	if err != nil {
		return err
	}
	defer func() { _ = cache.Close() }()
	offline := evidenceStore{root: b.opts.moduleCache, repo: cache}
	data, err := offline.file(filepath.ToSlash(cacheRelative), b.store.sourceFileReadLimit(), true)
	if err != nil {
		return err
	}
	if err = b.admitSize(len(data)); err != nil {
		return err
	}
	b.modules[identity] = document{"module": mod.Path, versionField: mod.Version, "checksum": mod.Sum, pathField: relative, sha256Field: digest(data)}
	return nil
}
func (b *nativeBuildInputs) admitSize(size int) error {
	b.total += size
	if b.total > sourceLimit || len(b.project)+len(b.modules) >= sourceCount {
		return refusal("Go build closure exceeds its source budget")
	}
	return nil
}
func (b *nativeBuildInputs) projectRows(revision string) ([]any, []any, [][3]string, int, error) {
	var sourceRows, projectRows []any
	var tuples [][3]string
	total := 0
	for _, name := range sortedPaths(b.project) {
		data, err := b.store.file(name, b.store.sourceFileReadLimit(), true)
		if err != nil {
			return nil, nil, nil, 0, err
		}
		if digest(data) != b.project[name] {
			return nil, nil, nil, 0, refusal("Go project source changed during collection")
		}
		total += len(data)
		sha, err := releaseSourceDigest(name, data)
		if err != nil {
			return nil, nil, nil, 0, err
		}
		tuples = append(tuples, [3]string{referenceRepo, name, sha})
		sourceRows = append(sourceRows, document{"repository": referenceRepo, "commit": revision, pathField: name, sha256Field: sha})
		projectRows = append(projectRows, document{pathField: name, sha256Field: b.project[name]})
	}
	return sourceRows, projectRows, tuples, total, nil
}

func (s evidenceStore) nativeTemplate(ctx context.Context, opts captureOptions) (captureRecord, error) {
	index, err := s.inventory(ctx, verifyCommand)
	if err != nil {
		return captureRecord{}, err
	}
	if opts.template == "" {
		return s.selectCapture(ctx, index, pythonProfile, "", false)
	}
	template, found := index.records[opts.template]
	if !found {
		return captureRecord{}, refusal("prepare requires an indexed template")
	}
	return template, nil
}
