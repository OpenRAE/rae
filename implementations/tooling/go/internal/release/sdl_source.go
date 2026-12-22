package release

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/mod/modfile"
	modzip "golang.org/x/mod/zip"

	"github.com/OpenRAE/rae/implementations/tooling/go/archive"
)

const sdlOwner = "rae"
const runtimeOwner = "runtime"

const sdlSelectionPath = "implementations/tooling/release/sdl-source.json"
const sdlSourceInvalid = "sdl-source-invalid"
const sdlInventoryMismatch = "sdl-source-inventory-mismatch"

type sdlSourceSelection struct {
	Schema      string            `json:"schema_version"`
	Roots       []string          `json:"roots"`
	ModuleFiles map[string]string `json:"module_files"`
	MixedInputs []struct {
		Path  string `json:"path"`
		Owner string `json:"owner"`
	} `json:"mixed_inputs"`
	Fixtures []struct {
		Path           string `json:"path"`
		SourceRevision string `json:"source_revision"`
		SourcePath     string `json:"source_path"`
		SHA256         string `json:"sha256"`
	} `json:"fixtures"`
	Extraction struct {
		SourceRevision  string `json:"source_revision"`
		RuntimeRevision string `json:"runtime_revision"`
		RecordSHA256    string `json:"record_sha256"`
	} `json:"extraction"`
}

// Read only the ownership view. The architecture command owns model validation.
type sdlOwnership struct {
	Packages []struct {
		Dir   string `json:"dir"`
		Layer string `json:"layer"`
	} `json:"packages"`
	ConsumerAPI struct {
		Packages []struct {
			Path  string `json:"path"`
			Owner string `json:"owner"`
		} `json:"packages"`
		Commands []struct {
			EntryPoint string `json:"entrypoint"`
			Owner      string `json:"owner"`
		} `json:"commands"`
	} `json:"consumer_api"`
}

type sdlSourcePolicy struct {
	selection sdlSourceSelection
	owners    map[string]string
	mod, sum  []byte
}

type sdlSourceFile struct {
	name, mode, blob string
	data             []byte
}

func sourcePath(name string) bool {
	if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\\r\n\x00") {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if part == gitMetadataName || part == secretStoreComponent {
			return false
		}
	}
	return true
}

func loadSDLSourcePolicy(root *os.Root) (sdlSourcePolicy, error) {
	p := sdlSourcePolicy{owners: map[string]string{}}
	raw, err := readDocument(root, sdlSelectionPath, sdlSourceInvalid, sdlSourceInvalid)
	if err != nil {
		return p, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&p.selection) != nil {
		return p, refuse(sdlSourceInvalid)
	}
	s := p.selection
	if s.Schema != "raes-sdl-source/v1" || !slices.Equal(s.Roots, []string{productModuleDir, "contracts", "specs", licenseFilename, noticesFilename}) || len(s.ModuleFiles) != 2 || s.ModuleFiles[goModFilename] != "implementations/tooling/release/sdl/sdl.mod" || s.ModuleFiles[goSumFilename] != "implementations/tooling/release/sdl/sdl.sum" || s.Extraction.SourceRevision != "67d84de8d17366c0b25d124ef85662d6ccd7f2bf" || s.Extraction.RuntimeRevision != "1aee4a442f94bc8db707bec835aed1789d673452" || s.Extraction.RecordSHA256 != "b8ad668e330a015972d3e071209ed150faaaf1b7c23dca04b6242a4237156ff0" {
		return p, refuse(sdlSourceInvalid)
	}
	modelData, err := readDocument(root, "implementations/architecture.json", sdlSourceInvalid, sdlSourceInvalid)
	if err != nil {
		return p, err
	}
	var model sdlOwnership
	if json.Unmarshal(modelData, &model) != nil || len(model.Packages) == 0 {
		return p, refuse(sdlSourceInvalid)
	}
	if err = p.loadOwners(model); err != nil {
		return p, err
	}
	if err = p.loadMigrationOwners(root, model); err != nil {
		return p, err
	}
	if err = p.loadSelectionOwners(); err != nil {
		return p, err
	}
	p.mod, err = readRegularBytes(root, s.ModuleFiles[goModFilename], evidenceLimit)
	if err != nil {
		return p, err
	}
	p.sum, err = readRegularBytes(root, s.ModuleFiles[goSumFilename], evidenceLimit)
	if err != nil {
		return p, err
	}
	return p, p.validateModuleFiles()
}

func (p sdlSourcePolicy) validateModuleFiles() error {
	mod, err := modfile.Parse(goModFilename, p.mod, nil)
	if err != nil || mod.Module == nil || mod.Module.Mod.Path != "github.com/OpenRAE/rae/implementations/go" || len(mod.Replace) > 0 || len(mod.Exclude) > 0 {
		return refuse(sdlSourceInvalid)
	}
	for _, req := range mod.Require {
		if runtimeModule(req.Mod.Path) {
			return refuse(sdlSourceInvalid)
		}
	}

	for line := range strings.SplitSeq(string(p.sum), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if len(fields) != 3 || runtimeModule(fields[0]) || !moduleSum(fields[2]) {
			return refuse(sdlSourceInvalid)
		}
	}
	return nil
}

func (model sdlOwnership) packageOwner(dir, layer string) string {
	owner := sdlOwner
	if layer == runtimeOwner {
		owner = runtimeOwner
	}
	for _, public := range model.ConsumerAPI.Packages {
		if dir == productPathPrefix+public.Path {
			owner = public.Owner
		}
	}
	for _, cmd := range model.ConsumerAPI.Commands {
		if dir == productPathPrefix+cmd.EntryPoint {
			owner = cmd.Owner
		}
	}
	return owner
}

func (p sdlSourcePolicy) loadOwners(model sdlOwnership) error {
	for _, pkg := range model.Packages {
		if !sourcePath(pkg.Dir) {
			return refuse(sdlSourceInvalid)
		}
		owner := model.packageOwner(pkg.Dir, pkg.Layer)
		if _, ok := p.owners[pkg.Dir]; ok || owner != sdlOwner && owner != runtimeOwner {
			return refuse(sdlSourceInvalid)
		}
		p.owners[pkg.Dir] = owner
	}
	return nil
}

func (p sdlSourcePolicy) loadMigrationOwners(root *os.Root, model sdlOwnership) error {
	inventoryData, err := readDocument(root, "docs/decisions/issue-1891-runtime-extraction-inventory.json", sdlSourceInvalid, sdlSourceInvalid)
	if err != nil {
		return err
	}
	var inventory struct {
		Rules []struct {
			OldPrefix   string `json:"old_prefix"`
			Owner       string `json:"owner"`
			Disposition string `json:"disposition"`
		} `json:"rules"`
	}
	if json.Unmarshal(inventoryData, &inventory) != nil {
		return refuse(sdlSourceInvalid)
	}
	seen := map[string]bool{}
	for _, rule := range inventory.Rules {
		if !sourcePath(rule.OldPrefix) || seen[rule.OldPrefix] {
			return refuse(sdlSourceInvalid)
		}
		seen[rule.OldPrefix] = true
		if rule.Disposition == "migration-only" {
			p.owners[rule.OldPrefix] = "migration"
		}
	}
	for _, pkg := range model.Packages {
		if pkg.Layer == "parity" && p.owners[pkg.Dir] != "migration" {
			return refuse(sdlSourceInvalid)
		}
	}
	return nil
}

func (p sdlSourcePolicy) loadSelectionOwners() error {
	for _, mixed := range p.selection.MixedInputs {
		if (mixed.Path != "implementations/go/internal/testdata/consoleworker" || mixed.Owner != runtimeOwner) && (mixed.Path != "implementations/go/testdata/consumer" || mixed.Owner != "consumer") {
			return refuse(sdlSourceInvalid)
		}
		if _, ok := p.owners[mixed.Path]; ok {
			return refuse(sdlSourceInvalid)
		}
		p.owners[mixed.Path] = mixed.Owner
	}
	if len(p.selection.MixedInputs) != 2 {
		return refuse(sdlSourceInvalid)
	}
	seen := map[string]bool{}
	for _, fixture := range p.selection.Fixtures {
		if !sourcePath(fixture.Path) || !sourcePath(fixture.SourcePath) || !strings.HasPrefix(fixture.Path, productPathPrefix) || !sourcePattern.MatchString(fixture.SourceRevision) || !digestPattern.MatchString(fixture.SHA256) || seen[fixture.Path] {
			return refuse(sdlSourceInvalid)
		}
		seen[fixture.Path] = true
	}
	return nil
}

func runtimeModule(name string) bool {
	for _, prefix := range []string{"github.com/OpenRAE/runtime", "github.com/jackc/", "go.temporal.io/", "modernc.org/"} {
		if name == strings.TrimSuffix(prefix, "/") || strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func (p sdlSourcePolicy) owner(name string) string {
	owner := ""
	longest := 0
	for prefix, value := range p.owners {
		if name == prefix || strings.HasPrefix(name, prefix+"/") {
			if len(prefix) > longest {
				owner, longest = value, len(prefix)
			}
		}
	}
	return owner
}

func (p sdlSourcePolicy) keep(name string) (bool, error) {
	if !sourcePath(name) {
		return false, refuse(sdlSourceInvalid)
	}
	if !strings.HasPrefix(name, productPathPrefix) {
		return true, nil
	}
	if name == productGoModPath || name == productGoSumPath || name == "implementations/go/README.md" {
		return true, nil
	}
	owner := p.owner(name)
	if owner == "" {
		return false, refuse(sdlSourceInvalid)
	}
	if owner != sdlOwner {
		return false, nil
	}
	if path.Base(name) == goModFilename || path.Base(name) == goSumFilename {
		return false, refuse(sdlSourceInvalid)
	}
	if strings.HasSuffix(name, ".go") && p.owners[path.Dir(name)] != sdlOwner {
		return false, refuse(sdlSourceInvalid)
	}
	return true, nil
}

func sourceGit(ctx context.Context, repo string, args []string, input []byte) ([]byte, error) {
	data, err := execute(ctx, "/usr/bin/git", repo, args, releaseEnvironment(false), input, artifactLimit)
	if err != nil {
		return nil, refuse("release-source-unavailable")
	}
	return data, nil
}

// checkTagModules refuses Go source and modules outside the declared modules.
// The source selection does not contain these files, so it cannot detect them.
func checkTagModules(ctx context.Context, opts options) error {
	names, err := sourceGit(ctx, opts.candidate, []string{"ls-tree", "-r", "-z", "--name-only", "--full-tree", opts.sourceSHA}, nil)
	if err != nil {
		return err
	}
	modules := []string{productModuleDir, "implementations/go/testdata/consumer", "implementations/tooling/go"}
	for name := range strings.SplitSeq(strings.TrimSuffix(string(names), "\x00"), "\x00") {
		switch base := path.Base(name); {
		case base == "go.work", base == goModFilename && !slices.Contains(modules, path.Dir(name)):
			return refuse(sdlInventoryMismatch)
		case strings.HasSuffix(base, ".go") && !strings.HasPrefix(name, productPathPrefix) && !strings.HasPrefix(name, "implementations/tooling/go/"):
			return refuse(sdlInventoryMismatch)
		}
	}
	return nil
}

func sdlGitFiles(ctx context.Context, opts options, p sdlSourcePolicy, tag bool) ([]sdlSourceFile, error) {
	if err := checkSDLSourceRevision(ctx, opts, tag); err != nil {
		return nil, err
	}
	args := append([]string{"ls-tree", "-r", "-z", "--full-tree", opts.sourceSHA, "--"}, p.selection.Roots...)
	data, err := sourceGit(ctx, opts.candidate, args, nil)
	if err != nil {
		return nil, err
	}
	files, err := p.parseGitFiles(data, tag)
	if err != nil {
		return nil, err
	}
	if err = readSDLGitBlobs(ctx, opts, files); err != nil {
		return nil, err
	}
	return p.admitFiles(ctx, opts, files, tag)
}

func checkSDLSourceRevision(ctx context.Context, opts options, tag bool) error {
	if !sourcePattern.MatchString(opts.sourceSHA) {
		return refuse(sdlSourceInvalid)
	}
	kind, err := sourceGit(ctx, opts.candidate, []string{"cat-file", "-t", opts.sourceSHA}, nil)
	if err != nil || strings.TrimSpace(string(kind)) != "commit" {
		return refuse("release-source-unavailable")
	}
	if tag {
		if _, versionErr := releaseVersion(opts.tag, releaseProfile{TagPrefix: productModuleDir + "/"}); versionErr != nil {
			return versionErr
		}
		if tagErr := checkSDLProposedTag(ctx, opts); tagErr != nil {
			return tagErr
		}
		return checkTagModules(ctx, opts)
	}
	return nil
}

// A proposed tag can be absent. An existing tag must resolve to the candidate.
func checkSDLProposedTag(ctx context.Context, opts options) error {
	ref := "refs/tags/" + opts.tag
	refs, err := sourceGit(ctx, opts.candidate, []string{"for-each-ref", "--format=%(refname)", ref}, nil)
	if err != nil {
		return err
	}
	if !slices.Contains(strings.Fields(string(refs)), ref) {
		return nil
	}
	revision, err := sourceGit(ctx, opts.candidate, []string{"rev-parse", "--verify", ref + "^{commit}"}, nil)
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(revision)) != opts.sourceSHA {
		return refuse(sdlInventoryMismatch)
	}
	return nil
}

func (p sdlSourcePolicy) parseGitRecord(record string, tag bool) (sdlSourceFile, bool, error) {
	head, name, ok := strings.Cut(record, "\t")
	fields := strings.Fields(head)
	if !ok || len(fields) != 3 || !sourcePattern.MatchString(fields[2]) {
		return sdlSourceFile{}, false, refuse(sdlSourceInvalid)
	}
	keep, err := p.keep(name)
	if err != nil {
		return sdlSourceFile{}, false, err
	}
	if !keep {
		if tag && p.owner(name) != "consumer" {
			return sdlSourceFile{}, false, refuse(sdlInventoryMismatch)
		}
		return sdlSourceFile{}, false, nil
	}
	if fields[1] != "blob" || fields[0] != "100644" && fields[0] != "100755" {
		return sdlSourceFile{}, false, refuse(sdlSourceInvalid)
	}
	return sdlSourceFile{name: name, mode: fields[0], blob: fields[2]}, true, nil
}

func (p sdlSourcePolicy) parseGitFiles(data []byte, tag bool) ([]sdlSourceFile, error) {
	var files []sdlSourceFile
	for record := range strings.SplitSeq(strings.TrimSuffix(string(data), "\x00"), "\x00") {
		file, keep, err := p.parseGitRecord(record, tag)
		if err != nil {
			return nil, err
		}
		if keep {
			files = append(files, file)
		}
	}
	if len(files) == 0 {
		return nil, refuse(sdlSourceInvalid)
	}
	return files, nil
}

func readSDLGitBlobs(ctx context.Context, opts options, files []sdlSourceFile) error {
	var input strings.Builder
	for _, file := range files {
		input.WriteString(file.blob + "\n")
	}
	blobs, err := sourceGit(ctx, opts.candidate, []string{"cat-file", "--batch"}, []byte(input.String()))
	if err != nil {
		return err
	}
	reader := bufio.NewReader(bytes.NewReader(blobs))
	for i := range files {
		data, readErr := readSDLGitBlob(reader, files[i], len(blobs))
		if readErr != nil {
			return readErr
		}
		files[i].data = data
	}
	if _, err := reader.Peek(1); err != io.EOF {
		return refuse(sdlSourceInvalid)
	}
	return nil
}

func readSDLGitBlob(reader *bufio.Reader, file sdlSourceFile, blobBytes int) ([]byte, error) {
	header, err := reader.ReadString('\n')
	if err != nil {
		return nil, refuse(sdlSourceInvalid)
	}
	fields := strings.Fields(header)
	if len(fields) != 3 || fields[0] != file.blob || fields[1] != "blob" {
		return nil, refuse(sdlSourceInvalid)
	}
	size, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil || size < 0 || size > int64(blobBytes) || size > artifactLimit {
		return nil, refuse(sdlSourceInvalid)
	}
	data := make([]byte, size)
	if _, err = io.ReadFull(reader, data); err != nil {
		return nil, refuse(sdlSourceInvalid)
	}
	if end, readErr := reader.ReadByte(); readErr != nil || end != '\n' {
		return nil, refuse(sdlSourceInvalid)
	}
	return data, nil
}

func (p sdlSourcePolicy) admitFiles(ctx context.Context, opts options, files []sdlSourceFile, tag bool) ([]sdlSourceFile, error) {
	seen := map[string][]byte{}
	for i := range files {
		file := &files[i]
		if err := p.admitFile(file, tag); err != nil {
			return nil, err
		}
		seen[file.name] = file.data
	}
	for _, name := range []string{productGoModPath, productGoSumPath, licenseFilename, noticesFilename} {
		if _, ok := seen[name]; !ok {
			return nil, refuse(sdlSourceInvalid)
		}
	}
	if err := p.admitFixtures(ctx, opts, seen); err != nil {
		return nil, err
	}
	return files, nil
}

func (p sdlSourcePolicy) admitFile(file *sdlSourceFile, tag bool) error {
	if replacement, ok := map[string][]byte{productGoModPath: p.mod, productGoSumPath: p.sum}[file.name]; ok {
		if tag && (!bytes.Equal(file.data, replacement) || file.mode != "100644") {
			return refuse(sdlInventoryMismatch)
		}
		file.data, file.mode = replacement, "100644"
	}
	if strings.HasSuffix(file.name, ".go") {
		return p.admitImports(file)
	}
	return nil
}

func (p sdlSourcePolicy) admitImports(file *sdlSourceFile) error {
	parsed, err := parser.ParseFile(token.NewFileSet(), file.name, file.data, parser.ImportsOnly)
	if err != nil {
		return refuse(sdlSourceInvalid)
	}
	for _, imported := range parsed.Imports {
		name, err := strconv.Unquote(imported.Path.Value)
		if err != nil {
			return refuse(sdlSourceInvalid)
		}
		if runtimeModule(name) {
			return refuse(sdlSourceInvalid)
		}
		if relative, ok := strings.CutPrefix(name, "github.com/OpenRAE/rae/implementations/go/"); ok && p.owner(productPathPrefix+relative) != sdlOwner {
			return refuse(sdlSourceInvalid)
		}
	}
	return nil
}

func (p sdlSourcePolicy) admitFixtures(ctx context.Context, opts options, seen map[string][]byte) error {
	for _, fixture := range p.selection.Fixtures {
		actual, ok := seen[fixture.Path]
		if !ok || digestBytes(actual) != fixture.SHA256 {
			return refuse(sdlInventoryMismatch)
		}
		original, err := sourceGit(ctx, opts.repo, []string{"show", fixture.SourceRevision + ":" + fixture.SourcePath}, nil)
		if err != nil || !bytes.Equal(actual, original) {
			return refuse(sdlInventoryMismatch)
		}
	}
	return nil
}

func sdlSourceInventory(ctx context.Context, opts options, tag bool) ([]sdlSourceFile, error) {
	root, err := openDirectory(opts.repo)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	p, err := loadSDLSourcePolicy(root)
	if err != nil {
		return nil, err
	}
	return sdlGitFiles(ctx, opts, p, tag)
}

func archiveSDLSource(files []sdlSourceFile) ([]byte, error) {
	var data bytes.Buffer
	gz := gzip.NewWriter(&data)
	tw := tar.NewWriter(gz)
	for _, file := range files {
		mode := int64(0o644)
		if file.mode == "100755" {
			mode = 0o755
		}
		if err := tw.WriteHeader(&tar.Header{Name: file.name, Mode: mode, Size: int64(len(file.data)), Typeflag: tar.TypeReg}); err != nil {
			return nil, err
		}
		if _, err := tw.Write(file.data); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return data.Bytes(), nil
}

// Re-read protected policy and Git objects. Do not trust the builder's index.
func verifySDLSource(ctx context.Context, opts options, source []byte, tag bool) error {
	files, err := sdlSourceInventory(ctx, opts, tag)
	if err != nil {
		return err
	}
	entries, err := archive.Tree(ctx, archive.TarGz, bytes.NewReader(source), archive.Limits{Files: int64(len(files)), Directories: int64(len(files) * 16), Bytes: artifactLimit}, nil)
	if err != nil {
		return refuse(sdlInventoryMismatch)
	}
	want, err := matchSDLSourceEntries(files, entries)
	if err != nil {
		return err
	}
	if err = matchSDLSourceHeaders(source, want); err != nil {
		return err
	}
	return checkSDLSourceZip(ctx, source)
}

func matchSDLSourceEntries(files []sdlSourceFile, entries []archive.Entry) (map[string]sdlSourceFile, error) {
	want := map[string]sdlSourceFile{}
	for _, file := range files {
		want[file.name] = file
	}
	count := 0
	for _, entry := range entries {
		if entry.Kind == archive.Directory {
			continue
		}
		file, ok := want[entry.Path]
		if !ok || entry.Kind != archive.Regular || entry.Size != int64(len(file.data)) || entry.SHA256 != digestBytes(file.data) || entry.Executable != (file.mode == "100755") {
			return nil, refuse(sdlInventoryMismatch)
		}
		count++
	}
	if count != len(files) {
		return nil, refuse(sdlInventoryMismatch)
	}
	return want, nil
}

func matchSDLSourceHeaders(source []byte, want map[string]sdlSourceFile) error {
	gz, err := gzip.NewReader(bytes.NewReader(source))
	if err != nil {
		return refuse(sdlInventoryMismatch)
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return refuse(sdlInventoryMismatch)
		}
		file, ok := want[header.Name]
		mode := int64(0o644)
		if file.mode == "100755" {
			mode = 0o755
		}
		if !ok || header.Mode != mode || header.Typeflag != tar.TypeReg {
			return refuse(sdlInventoryMismatch)
		}
	}

	return nil
}

func checkSDLSourceZip(ctx context.Context, source []byte) error {
	workspace, err := os.MkdirTemp("", "rae-sdl-zip-*")
	if err != nil {
		return refuse(outputUnavailableCode)
	}
	defer func() { _ = os.RemoveAll(workspace) }()
	tree := filepath.Join(workspace, "source")
	if err = extractArchive(ctx, source, tree); err != nil {
		return err
	}
	checked, err := modzip.CheckDir(filepath.Join(tree, productModuleDir))
	if err != nil || len(checked.Omitted) != 0 {
		return refuse(sdlInventoryMismatch)
	}
	return nil
}

func sdlPolicyHashes(root *os.Root) (map[string]string, error) {
	hashes := map[string]string{}
	for key, name := range map[string]string{"sdl_source_sha256": sdlSelectionPath, "sdl_go_mod_sha256": "implementations/tooling/release/sdl/sdl.mod", "sdl_go_sum_sha256": "implementations/tooling/release/sdl/sdl.sum", "ownership_model_sha256": "implementations/architecture.json", "extraction_inventory_sha256": "docs/decisions/issue-1891-runtime-extraction-inventory.json"} {
		record, err := fileIdentity(root, name)
		if err != nil {
			return nil, err
		}
		hashes[key] = record.SHA256
	}
	return hashes, nil
}

func stageSDLSource(ctx context.Context, opts options) error {
	files, err := sdlSourceInventory(ctx, opts, false)
	if err != nil {
		return err
	}
	source, err := archiveSDLSource(files)
	if err != nil {
		return err
	}
	if err = verifySDLSource(ctx, opts, source, false); err != nil {
		return err
	}
	tree, err := sourceGit(ctx, opts.candidate, []string{"rev-parse", "--verify", opts.sourceSHA + "^{tree}"}, nil)
	if err != nil || !sourcePattern.MatchString(strings.TrimSpace(string(tree))) {
		return refuse(sdlSourceInvalid)
	}
	root, err := openDirectory(opts.repo)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	hashes, err := sdlPolicyHashes(root)
	if err != nil {
		return err
	}
	output, err := reserveOutput(opts.dist)
	if err != nil {
		return err
	}
	defer output.close()
	ok := false
	defer func() {
		if !ok {
			_ = output.discard()
		}
	}()
	if err = writeNew(output.root, "sdl-source.tar.gz", source); err != nil {
		return err
	}
	if err = extractArchive(ctx, source, filepath.Join(opts.dist, "source")); err != nil {
		return err
	}
	inventory := map[string]any{"schema_version": "raes-sdl-stage/v1", "source_sha": opts.sourceSHA, "archive_sha256": digestBytes(source), "source_tree": strings.TrimSpace(string(tree)), "policy": hashes}
	if err = writeNewJSON(output.root, "sdl-stage.json", inventory); err != nil {
		return err
	}
	ok = true
	return nil
}
