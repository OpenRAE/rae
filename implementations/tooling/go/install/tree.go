package install

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/OpenRAE/rae/implementations/tooling/go/archive"
	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

const (
	treePolicy       = "install-tree-v1"
	treeContentName  = "tree"
	treeManifestName = "installed-tree.json"
	rawObjectName    = "raw-object"
	legacyPrefix     = ".legacy-carrier-"
	maxTreeRawBytes  = 2 * 1024 * 1024 * 1024
	maxTreeMembers   = 262_144
	maxTreeBytes     = 16 * 1024 * 1024 * 1024
)

// treeLockTimeout bounds the wait for a tree identity lock.
var treeLockTimeout = 5400 * time.Second //nolint:gochecknoglobals // Test seam for the lock wait; production keeps the fixed bound.

type rawMode int

const (
	rawInput rawMode = iota
	rawInstalled
	rawStaged
	rawCarrier
)

type treePlan struct {
	selection  Locked
	descriptor archive.Descriptor
	raw        governance.LockedObject
	rawParent  string
	target     string
}

// Tree returns the root of one verified complete tree installation.
func Tree(ctx context.Context, root string, selection Locked, fetch FetchFile, legacy TreeLegacy) (string, error) {
	var tree string
	err := guarded(ctx, root, func(installRoot string) error {
		plan, err := planTree(installRoot, selection)
		if err != nil {
			return err
		}
		tree, err = plan.ensure(ctx, installRoot, fetch, legacy)
		return err
	})
	return tree, err
}

// RequireTree verifies an existing installation completely, without
// acquiring or installing.
func RequireTree(ctx context.Context, root string, selection Locked) (string, error) {
	var tree string
	err := guarded(ctx, root, func(installRoot string) error {
		plan, err := planTree(installRoot, selection)
		if err != nil {
			return err
		}
		if !present(plan.target) {
			return errMissing
		}
		if tree, err = plan.validated(); err != nil {
			return errCacheIntegrity
		}
		return nil
	})
	return tree, err
}

// planTree accepts a tree selection only inside the implementation-owned bounds.
func planTree(installRoot string, selection Locked) (treePlan, error) {
	locked, ok := selection.Tree()
	raw, installed, refs := selection.Raw(), selection.Installed(), selection.PolicyRefs()
	if !ok || locked.Format != string(archive.TarGz) && locked.Format != string(archive.Deb) || !sha256Text.MatchString(locked.ManifestSHA256) ||
		locked.FileCount < 1 || locked.DirectoryCount < 1 || locked.SymlinkCount < 0 || locked.ExpandedBytes < 1 ||
		locked.FileCount+locked.DirectoryCount+locked.SymlinkCount > maxTreeMembers || locked.ExpandedBytes > maxTreeBytes {
		return treePlan{}, errInvalidSelect
	}
	executables := 0
	for _, entry := range installed {
		if entry.Executable {
			executables++
		}
	}
	if len(raw) != 1 || !sha256Text.MatchString(raw[0].SHA256) || raw[0].Size < 1 || raw[0].Size > maxTreeRawBytes ||
		len(installed) == 0 || executables != 1 || len(refs) == 0 || slices.Contains(refs, "") {
		return treePlan{}, errInvalidSelect
	}
	for _, entry := range installed {
		if !treePath(entry.Path) {
			return treePlan{}, archive.ErrUnsafeMember
		}
	}
	artifact, platform, err := selectionComponents(selection)
	if err != nil {
		return treePlan{}, err
	}
	policy, err := policyIdentity(treePolicy, refs)
	if err != nil {
		return treePlan{}, err
	}
	descriptor := archive.Descriptor{Format: archive.Format(locked.Format), ManifestSHA256: locked.ManifestSHA256, Files: locked.FileCount,
		Directories: locked.DirectoryCount, Symlinks: locked.SymlinkCount, Bytes: locked.ExpandedBytes}
	rawParent := filepath.Join(installRoot, artifact, platform, raw[0].SHA256)
	return treePlan{selection: selection, descriptor: descriptor, raw: raw[0], rawParent: rawParent,
		target: filepath.Join(rawParent, treePolicy, policy, locked.ManifestSHA256)}, nil
}

func treePath(name string) bool {
	if name == "" || strings.HasPrefix(name, "/") || strings.ContainsAny(name, "\\\x00") || len(name) > 1024 || strings.Count(name, "/") >= 64 {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return len(name) < 2 || name[1] != ':'
}

// prepareLayout creates the private directories of one tree installation and
// names its locks.
func (p treePlan) prepareLayout(ctx context.Context, installRoot string) (toolLayout, error) {
	artifactRoot := filepath.Join(installRoot, p.selection.ArtifactID())
	locks, quarantineRoot := filepath.Join(artifactRoot, ".locks"), filepath.Join(artifactRoot, ".quarantine")
	for _, directory := range []string{filepath.Dir(p.target), locks, quarantineRoot} {
		if err := ensurePrivateSubdirectory(ctx, directory, installRoot); err != nil {
			return toolLayout{}, err
		}
	}
	return toolLayout{
		target:         p.target,
		quarantineRoot: quarantineRoot,
		identityLock:   filepath.Join(locks, "install-tree-"+p.raw.SHA256+".lock"),
		migrationLock:  filepath.Join(locks, "migration-tree-"+p.selection.PlatformID()+".lock"),
	}, nil
}

func (p treePlan) ensure(ctx context.Context, installRoot string, fetch FetchFile, legacy TreeLegacy) (string, error) {
	layout, err := p.prepareLayout(ctx, installRoot)
	if err != nil {
		return "", err
	}
	if present(p.target) {
		return p.reuse(ctx, layout)
	}
	if legacy.RawCarrier != "" || len(legacy.Derived) > 0 {
		if migrateErr := withLock(layout.migrationLock, treeLockTimeout, func() error {
			return migrateLegacy(ctx, legacy, p.rawParent, layout.quarantineRoot)
		}); migrateErr != nil {
			return "", migrateErr
		}
	}
	var tree string
	err = withLock(layout.identityLock, treeLockTimeout, func() error {
		var installErr error
		tree, installErr = p.install(ctx, fetch, layout.quarantineRoot)
		return installErr
	})
	return tree, err
}

// reuse admits an existing installation. A failed fast check is repeated
// under the identity lock, where an invalid installation is quarantined.
func (p treePlan) reuse(ctx context.Context, layout toolLayout) (string, error) {
	if tree, err := p.validated(); err == nil {
		return tree, nil
	}
	var tree string
	err := withLock(layout.identityLock, treeLockTimeout, func() error {
		if !present(p.target) {
			return errCacheIntegrity
		}
		var err error
		tree, err = p.validOrQuarantined(ctx, layout.quarantineRoot)
		return err
	})
	return tree, err
}

// install publishes a new installation under the identity lock.
func (p treePlan) install(ctx context.Context, fetch FetchFile, quarantineRoot string) (string, error) {
	if err := cleanStaging(ctx, filepath.Dir(p.target), filepath.Base(p.target)); err != nil {
		return "", err
	}
	if err := discardMatching(p.rawParent, ".stage-raw-"); err != nil {
		return "", err
	}
	if present(p.target) {
		return p.validOrQuarantined(ctx, quarantineRoot)
	}
	raw, err := p.admitRaw(ctx, fetch, quarantineRoot)
	if err != nil {
		return "", err
	}
	return p.installFromRaw(ctx, raw)
}

func (p treePlan) validOrQuarantined(ctx context.Context, quarantineRoot string) (string, error) {
	var tree string
	err := validOrQuarantined(ctx, p.target, quarantineRoot, func() error {
		var err error
		tree, err = p.validated()
		return err
	})
	return tree, err
}

func discardMatching(parent, prefix string) error {
	children, err := os.ReadDir(parent)
	if err != nil {
		return err
	}
	for _, child := range children {
		if strings.HasPrefix(child.Name(), prefix) {
			discard(filepath.Join(parent, child.Name()))
		}
	}
	return nil
}

func discard(name string) {
	if !present(name) {
		return
	}
	makeNonExecutable(name)
	_ = os.RemoveAll(name)
}

func migrateLegacy(ctx context.Context, legacy TreeLegacy, rawParent, quarantineRoot string) error {
	if legacy.RawCarrier != "" && present(legacy.RawCarrier) {
		if err := moveLegacyCarrier(ctx, legacy.RawCarrier, rawParent, quarantineRoot); err != nil {
			return err
		}
	}
	for _, derived := range legacy.Derived {
		if present(derived) {
			if err := quarantine(ctx, derived, quarantineRoot, "legacy"); err != nil {
				return err
			}
		}
	}
	return nil
}

// moveLegacyCarrier moves a legacy raw carrier beside the raw object for
// later verification. A carrier that is not an owned regular file is
// quarantined and refused.
func moveLegacyCarrier(ctx context.Context, carrier, rawParent, quarantineRoot string) error {
	state, err := lstat(carrier)
	if err != nil {
		return err
	}
	if kind(state) != unix.S_IFREG || !ownedByMe(state) {
		if quarantineErr := quarantine(ctx, carrier, quarantineRoot, "legacy"); quarantineErr != nil {
			return quarantineErr
		}
		return errLegacyIntegrity
	}
	destination := filepath.Join(rawParent, legacyPrefix+randomHex())
	if err := os.Rename(carrier, destination); err != nil {
		return err
	}
	if err := os.Chmod(destination, 0o600); err != nil {
		return err
	}
	if err := fsyncDirectory(ctx, filepath.Dir(carrier)); err != nil {
		return err
	}
	return fsyncDirectory(ctx, rawParent)
}

// admitRaw returns a verified raw object, from an existing object, a legacy
// carrier or a fresh acquisition into private staging.
func (p treePlan) admitRaw(ctx context.Context, fetch FetchFile, quarantineRoot string) (string, error) {
	raw := filepath.Join(p.rawParent, rawObjectName)
	carriers, err := filepath.Glob(filepath.Join(p.rawParent, legacyPrefix+"*"))
	if err != nil {
		return "", err
	}
	slices.Sort(carriers)
	if present(raw) {
		return raw, p.reuseRaw(ctx, raw, carriers, quarantineRoot)
	}
	if len(carriers) > 0 {
		return raw, p.adoptCarrier(ctx, raw, carriers, quarantineRoot)
	}
	return raw, p.acquireRaw(ctx, fetch, raw)
}

// quarantineAll moves each named object into quarantine.
func quarantineAll(ctx context.Context, names []string, quarantineRoot, prefix string) error {
	for _, name := range names {
		if err := quarantine(ctx, name, quarantineRoot, prefix); err != nil {
			return err
		}
	}
	return nil
}

// reuseRaw admits an existing raw object. Every legacy carrier is
// quarantined, and so is a raw object that fails verification.
func (p treePlan) reuseRaw(ctx context.Context, raw string, carriers []string, quarantineRoot string) error {
	if err := quarantineAll(ctx, carriers, quarantineRoot, "legacy"); err != nil {
		return err
	}
	if verifyRaw(raw, p.raw, rawInstalled) != nil {
		if err := quarantine(ctx, raw, quarantineRoot, "raw"); err != nil {
			return err
		}
		return errRawIntegrity
	}
	return nil
}

// adoptCarrier publishes the first legacy carrier as the raw object when it
// verifies. Every other carrier is quarantined.
func (p treePlan) adoptCarrier(ctx context.Context, raw string, carriers []string, quarantineRoot string) error {
	if err := quarantineAll(ctx, carriers[1:], quarantineRoot, "legacy"); err != nil {
		return err
	}
	if verifyRaw(carriers[0], p.raw, rawCarrier) != nil {
		if err := quarantine(ctx, carriers[0], quarantineRoot, "legacy"); err != nil {
			return err
		}
		return errLegacyIntegrity
	}
	return publishRaw(ctx, carriers[0], raw)
}

// acquireRaw fetches the raw object into private staging and publishes it
// when it verifies.
func (p treePlan) acquireRaw(ctx context.Context, fetch FetchFile, raw string) error {
	staged, err := os.CreateTemp(p.rawParent, ".stage-raw-")
	if err != nil {
		return err
	}
	_ = staged.Close()
	defer func() { _ = os.Remove(staged.Name()) }()
	if err := fetch(ctx, staged.Name()); err != nil {
		return err
	}
	if verifyRaw(staged.Name(), p.raw, rawStaged) != nil {
		return errRawMismatch
	}
	return publishRaw(ctx, staged.Name(), raw)
}

func publishRaw(ctx context.Context, source, raw string) error {
	if err := os.Chmod(source, 0o400); err != nil {
		return err
	}
	if err := fsyncFile(source); err != nil {
		return err
	}
	checkpoint("raw-staged-durable", source)
	if err := os.Rename(source, raw); err != nil {
		return err
	}
	if err := fsyncDirectory(ctx, filepath.Dir(raw)); err != nil {
		return err
	}
	checkpoint("raw-published", raw)
	return nil
}

// openVerifiedRaw opens one raw inode and verifies its exact size and digest
// through that descriptor. The returned file is positioned at its start.
func openVerifiedRaw(name string, entry governance.LockedObject, mode rawMode) (*os.File, *unix.Stat_t, error) {
	before, err := lstat(name)
	if err != nil || !rawStateAdmissible(before, entry, mode) {
		return nil, nil, errRawMismatch
	}
	file, err := os.OpenFile(name, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0) // #nosec G304 -- A raw object path below the guarded private root or an explicit input; O_NOFOLLOW and the inode check admit only the file that lstat saw.
	if err != nil {
		return nil, nil, err
	}
	opened, err := fstat(int(file.Fd()))
	if err == nil && kind(opened) == unix.S_IFREG && sameFile(before, opened) {
		digest, total, digestErr := digestStream(file, entry.Size)
		if digestErr == nil && total == entry.Size && digest == entry.SHA256 {
			if _, err := file.Seek(0, io.SeekStart); err == nil {
				return file, opened, nil
			}
		}
	}
	_ = file.Close()
	return nil, nil, errRawMismatch
}

func rawStateAdmissible(state *unix.Stat_t, entry governance.LockedObject, mode rawMode) bool {
	expected := map[rawMode]uint32{rawInstalled: 0o400, rawStaged: 0o600, rawCarrier: 0o600}[mode]
	private := mode == rawInput || ownedByMe(state) && state.Nlink == 1 && permissions(state) == expected
	return kind(state) == unix.S_IFREG && state.Size == entry.Size && private
}

func digestStream(source io.Reader, size int64) (string, int64, error) {
	digest := sha256.New()
	total, err := io.Copy(digest, io.LimitReader(source, size+1))
	return hex.EncodeToString(digest.Sum(nil)), total, err
}

func verifyRaw(name string, entry governance.LockedObject, mode rawMode) error {
	file, _, err := openVerifiedRaw(name, entry, mode)
	if err != nil {
		return err
	}
	return file.Close()
}

// rawUnchanged requires that the raw object stayed the same inode with the
// same size and times while it was used.
func rawUnchanged(name string, file *os.File, opened *unix.Stat_t) bool {
	after, err := fstat(int(file.Fd()))
	current, lerr := lstat(name)
	return err == nil && lerr == nil && after.Size == opened.Size && statTimes(after) == statTimes(opened) && sameFile(opened, current)
}

func (p treePlan) installFromRaw(ctx context.Context, raw string) (string, error) {
	stage, err := os.MkdirTemp(filepath.Dir(p.target), ".stage-"+filepath.Base(p.target)+"-")
	if err != nil {
		return "", err
	}
	defer discard(stage)
	if chmodErr := os.Chmod(stage, 0o700); chmodErr != nil { // #nosec G302 -- A private stage directory needs the owner search bit.
		return "", chmodErr
	}
	content := filepath.Join(stage, treeContentName)
	if mkdirErr := os.Mkdir(content, 0o700); mkdirErr != nil {
		return "", mkdirErr
	}
	entries, err := p.admitInto(ctx, raw, content)
	if err != nil {
		return "", err
	}
	payload, err := archive.ManifestBytes(entries, p.descriptor.Format)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(payload)
	if len(payload) > archive.MaxManifestBytes {
		return "", archive.ErrSizeLimit
	}
	if hex.EncodeToString(sum[:]) != p.descriptor.ManifestSHA256 {
		return "", archive.ErrManifestMismatch
	}
	if err := requireInstalled(p.selection, indexEntries(entries)); err != nil {
		return "", err
	}
	if err := writeFile(filepath.Join(stage, treeManifestName), payload); err != nil {
		return "", err
	}
	checkpoint("staged-written", stage)
	if err := sealTreeStage(ctx, stage, entries); err != nil {
		return "", err
	}
	if err := sealStagedRoot(ctx, stage); err != nil {
		return "", err
	}
	checkpoint("staged-durable", stage)
	if err := publishStagedRoot(ctx, stage, p.target); err != nil {
		return "", err
	}
	checkpoint("published", p.target)
	if err := fsyncDirectory(ctx, filepath.Dir(p.target)); err != nil {
		return "", err
	}
	checkpoint("parent-durable", p.target)
	return p.validated()
}

func (p treePlan) admitInto(ctx context.Context, raw, content string) ([]archive.Entry, error) {
	file, opened, err := openVerifiedRaw(raw, p.raw, rawInstalled)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	limits := archive.Limits{Files: p.descriptor.Files, Directories: p.descriptor.Directories, Symlinks: p.descriptor.Symlinks, Bytes: p.descriptor.Bytes, Exact: true}
	entries, err := archive.Tree(ctx, p.descriptor.Format, file, limits, stageSink{root: content})
	if err != nil {
		return nil, err
	}
	if !rawUnchanged(raw, file, opened) {
		return nil, errRawMismatch
	}
	return entries, nil
}

func indexEntries(entries []archive.Entry) map[string]archive.Entry {
	index := map[string]archive.Entry{}
	for _, entry := range entries {
		index[entry.Path] = entry
	}
	return index
}

// requireInstalled requires each locked installed file in the admitted tree.
func requireInstalled(selection Locked, entries map[string]archive.Entry) error {
	for _, expected := range selection.Installed() {
		entry, ok := entries[expected.Path]
		if !ok || entry.Kind != archive.Regular || entry.SHA256 != expected.SHA256 || entry.Size != expected.Size || entry.Executable != expected.Executable {
			return archive.ErrManifestMismatch
		}
	}
	return nil
}

func sealTreeStage(ctx context.Context, stage string, entries []archive.Entry) error {
	content := filepath.Join(stage, treeContentName)
	if err := sealTreeFiles(content, entries); err != nil {
		return err
	}
	if err := sealTreeDirectories(content, entries); err != nil {
		return err
	}
	if err := os.Chmod(content, 0o500); err != nil { // #nosec G302 -- A sealed installed directory is owner read and search only.
		return err
	}
	if err := os.Chmod(filepath.Join(stage, treeManifestName), 0o400); err != nil {
		return err
	}
	return makeStageDurable(ctx, stage, entries)
}

// sealTreeFiles makes each regular file read-only, keeping only the locked
// executable bit.
func sealTreeFiles(content string, entries []archive.Entry) error {
	for _, entry := range entries {
		if entry.Kind != archive.Regular {
			continue
		}
		mode := os.FileMode(0o400)
		if entry.Executable {
			mode = 0o500
		}
		if err := os.Chmod(filepath.Join(content, filepath.FromSlash(entry.Path)), mode); err != nil {
			return err
		}
	}
	return nil
}

// sealTreeDirectories seals each directory, deepest first.
func sealTreeDirectories(content string, entries []archive.Entry) error {
	directories := []string{}
	for _, entry := range entries {
		if entry.Kind == archive.Directory {
			directories = append(directories, entry.Path)
		}
	}
	slices.SortStableFunc(directories, func(a, b string) int { return strings.Count(b, "/") - strings.Count(a, "/") })
	for _, directory := range directories {
		if err := os.Chmod(filepath.Join(content, filepath.FromSlash(directory)), 0o500); err != nil { // #nosec G302 -- A sealed installed directory is owner read and search only.
			return err
		}
	}
	return nil
}

// makeStageDurable makes the sealed stage durable. Linux sync(2) waits for
// completion, so one call replaces per-file fsync for large trees.
func makeStageDurable(ctx context.Context, stage string, entries []archive.Entry) error {
	content := filepath.Join(stage, treeContentName)
	if !darwinHost {
		syncAll()
	} else {
		for _, entry := range entries {
			name := filepath.Join(content, filepath.FromSlash(entry.Path))
			var err error
			switch entry.Kind {
			case archive.Regular:
				err = fsyncFile(name)
			case archive.Directory:
				err = fsyncDirectory(ctx, name)
			case archive.Symlink:
			}
			if err != nil {
				return err
			}
		}
		if err := fsyncFile(filepath.Join(stage, treeManifestName)); err != nil {
			return err
		}
	}
	if err := fsyncDirectory(ctx, content); err != nil {
		return err
	}
	return fsyncDirectory(ctx, stage)
}

// stageSink materializes admitted entries inside one private stage. Every
// path is resolved again so a substituted parent cannot escape the stage.
type stageSink struct{ root string }

func (s stageSink) resolve(name string) (string, error) {
	root, err := filepath.EvalSymlinks(s.root)
	if err != nil {
		return "", err
	}
	candidate := filepath.Join(root, filepath.FromSlash(name))
	parent, err := filepath.EvalSymlinks(filepath.Dir(candidate))
	if err != nil {
		return "", err
	}
	resolved := filepath.Join(parent, filepath.Base(candidate))
	if resolved == root || !strings.HasPrefix(resolved, root+string(filepath.Separator)) {
		return "", archive.ErrUnsafeMember
	}
	return resolved, nil
}

func (s stageSink) Directory(name string) error {
	resolved, err := s.resolve(name)
	if err != nil {
		return err
	}
	return os.Mkdir(resolved, 0o700)
}

func (s stageSink) File(name string, content io.Reader, size int64) (string, error) {
	resolved, err := s.resolve(name)
	if err != nil {
		return "", err
	}
	file, err := os.OpenFile(resolved, os.O_WRONLY|os.O_CREATE|os.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600) // #nosec G304 -- resolve confines the new exclusive file to the private stage; O_NOFOLLOW refuses a link.
	if err != nil {
		return "", err
	}
	digest, copyErr := archive.CopyExact(stageFileWriter(file), content, size)
	closeErr := file.Close()
	if copyErr != nil {
		return "", copyErr
	}
	return digest, closeErr
}

// Symlink creates one confined link after the tree is admitted. The written
// target must be the canonical relative path of its in-stage resolution.
func (s stageSink) Symlink(name, target string) error {
	resolved, err := s.resolve(name)
	if err != nil {
		return err
	}
	root, err := filepath.EvalSymlinks(s.root)
	if err != nil {
		return err
	}
	directory := filepath.Dir(resolved)
	destination := filepath.Join(directory, filepath.FromSlash(target))
	if resolvedTarget, evalErr := filepath.EvalSymlinks(destination); evalErr == nil {
		destination = resolvedTarget
	}
	if destination != root && !strings.HasPrefix(destination, root+string(filepath.Separator)) {
		return archive.ErrUnsafeMember
	}
	canonical, err := filepath.Rel(directory, destination)
	if err != nil || filepath.ToSlash(canonical) != target {
		return archive.ErrUnsafeMember
	}
	return os.Symlink(target, resolved)
}

// validated checks an installed tree completely: root shape, retained
// manifest, the reviewed digest and every entry on disk.
func (p treePlan) validated() (string, error) {
	state, err := lstat(p.target)
	if err != nil || kind(state) != unix.S_IFDIR || !ownedByMe(state) || permissions(state) != 0o500 {
		return "", archive.ErrTreeIntegrity
	}
	names, err := os.ReadDir(p.target)
	if err != nil || len(names) != 2 || names[0].Name() != treeManifestName || names[1].Name() != treeContentName {
		return "", archive.ErrTreeIntegrity
	}
	payload, err := readManifest(filepath.Join(p.target, treeManifestName))
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(payload)
	if hex.EncodeToString(sum[:]) != p.descriptor.ManifestSHA256 {
		return "", archive.ErrTreeIntegrity
	}
	entries, err := archive.ParseManifest(payload, p.descriptor)
	if err != nil {
		return "", err
	}
	if err := requireInstalled(p.selection, entries); err != nil {
		return "", err
	}
	content := filepath.Join(p.target, treeContentName)
	return content, validateTreeContents(content, entries)
}

func readManifest(name string) ([]byte, error) {
	before, err := lstat(name)
	if err != nil || kind(before) != unix.S_IFREG || !ownedByMe(before) || before.Nlink != 1 || permissions(before) != 0o400 || before.Size > archive.MaxManifestBytes {
		return nil, archive.ErrTreeIntegrity
	}
	file, err := os.OpenFile(name, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0) // #nosec G304 -- The retained manifest below the guarded private root; O_NOFOLLOW and the inode check admit only the file that lstat saw.
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	opened, err := fstat(int(file.Fd()))
	if err != nil || !sameFile(before, opened) {
		return nil, archive.ErrTreeIntegrity
	}
	payload, err := io.ReadAll(io.LimitReader(file, archive.MaxManifestBytes+1))
	after, lerr := lstat(name)
	if err != nil || lerr != nil || int64(len(payload)) != before.Size || !sameFile(opened, after) {
		return nil, archive.ErrTreeIntegrity
	}
	return payload, nil
}

func validateTreeContents(root string, entries map[string]archive.Entry) error {
	state, err := lstat(root)
	if err != nil || kind(state) != unix.S_IFDIR || !ownedByMe(state) || permissions(state) != 0o500 {
		return archive.ErrTreeIntegrity
	}
	seen := map[string]bool{}
	pending := []string{""}
	for len(pending) > 0 {
		prefix := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		descend, visitErr := visitTreeDirectory(root, prefix, entries, seen)
		if visitErr != nil {
			return visitErr
		}
		pending = append(pending, descend...)
	}
	if len(seen) != len(entries) {
		return archive.ErrTreeIntegrity
	}
	return nil
}

// visitTreeDirectory verifies each child of one directory, records it as seen
// and returns the child directories to visit.
func visitTreeDirectory(root, prefix string, entries map[string]archive.Entry, seen map[string]bool) ([]string, error) {
	children, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(prefix)))
	if err != nil {
		return nil, err
	}
	descend := []string{}
	for _, child := range children {
		relative := child.Name()
		if prefix != "" {
			relative = prefix + "/" + child.Name()
		}
		directory, verifyErr := verifyTreeEntry(filepath.Join(root, filepath.FromSlash(relative)), relative, entries)
		if verifyErr != nil {
			return nil, verifyErr
		}
		if directory {
			descend = append(descend, relative)
		}
		seen[relative] = true
	}
	return descend, nil
}

func verifyTreeEntry(name, relative string, entries map[string]archive.Entry) (bool, error) {
	expected, ok := entries[relative]
	state, err := lstat(name)
	if !ok || err != nil || !ownedByMe(state) {
		return false, archive.ErrTreeIntegrity
	}
	switch kind(state) {
	case unix.S_IFLNK:
		target, err := os.Readlink(name)
		if expected.Kind != archive.Symlink || err != nil || target != expected.Target {
			return false, archive.ErrTreeIntegrity
		}
		return false, nil
	case unix.S_IFDIR:
		if expected.Kind != archive.Directory || permissions(state) != 0o500 {
			return false, archive.ErrTreeIntegrity
		}
		return true, nil
	}
	if expected.Kind != archive.Regular {
		return false, archive.ErrTreeIntegrity
	}
	return false, verifyTreeFile(name, state, expected)
}

func verifyTreeFile(name string, before *unix.Stat_t, entry archive.Entry) error {
	expected := uint32(0o400)
	if entry.Executable {
		expected = 0o500
	}
	if kind(before) != unix.S_IFREG || before.Nlink != 1 || before.Size != entry.Size || permissions(before) != expected {
		return archive.ErrTreeIntegrity
	}
	file, err := os.OpenFile(name, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0) // #nosec G304 -- An installed tree file below the guarded private root; O_NOFOLLOW and the inode check admit only the file that lstat saw.
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	opened, err := fstat(int(file.Fd()))
	if err != nil || !sameFile(before, opened) {
		return archive.ErrTreeIntegrity
	}
	digest, total, err := digestStream(file, entry.Size)
	after, lerr := lstat(name)
	if err != nil || lerr != nil || total != entry.Size || digest != entry.SHA256 || !sameFile(opened, after) {
		return archive.ErrTreeIntegrity
	}
	return nil
}
