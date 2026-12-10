package install

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/OpenRAE/rae/implementations/tooling/go/archive"
	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

const (
	toolPolicy   = "install-v1"
	maxToolBytes = 512 * 1024 * 1024
)

// toolLockTimeout bounds the wait for a tool identity lock.
var toolLockTimeout = 120 * time.Second //nolint:gochecknoglobals // Test seam for the lock wait; production keeps the fixed bound.

type verifyMode int

const (
	modeInstalled verifyMode = iota
	modeStaged
	modeLegacy
)

// Tool returns the executable of one verified single-file tool installation.
// legacy names an old version-keyed cache file that is always quarantined and
// is reused only when it verifies.
func Tool(ctx context.Context, root string, selection Locked, format archive.Format, fetch Fetch, legacy string) (string, error) {
	if legacy != "" && !legacyContained(root, legacy) {
		return "", errLegacyIntegrity
	}
	var executable string
	err := guarded(ctx, root, func(installRoot string) error {
		var err error
		executable, err = ensureTool(ctx, installRoot, selection, format, fetch, legacy)
		return err
	})
	return executable, err
}

// toolTarget returns the content-addressed tree path of a valid selection.
func toolTarget(installRoot string, selection Locked) (string, error) {
	artifact, platform, err := selectionComponents(selection)
	if err != nil {
		return "", err
	}
	raw, installed, refs := selection.Raw(), selection.Installed(), selection.PolicyRefs()
	seen := map[string]bool{}
	executables := 0
	for _, entry := range installed {
		seen[entry.Path] = true
		if entry.Executable {
			executables++
		}
	}
	if len(raw) != 1 || len(installed) == 0 || len(seen) != len(installed) || executables != 1 || len(refs) == 0 || slices.Contains(refs, "") {
		return "", errInvalidSelect
	}
	for _, entry := range slices.Concat(raw, installed) {
		if !sha256Text.MatchString(entry.SHA256) || entry.Size < 1 || entry.Size > maxToolBytes || !portableToolPath(entry.Path) {
			return "", errInvalidSelect
		}
	}
	policy, err := policyIdentity(toolPolicy, refs)
	if err != nil {
		return "", err
	}
	identity, err := manifestIdentity(installed)
	if err != nil {
		return "", err
	}
	return filepath.Join(installRoot, artifact, platform, raw[0].SHA256, toolPolicy, policy, identity), nil
}

func portableToolPath(name string) bool {
	if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, `\`) || len(name) > 1024 || strings.Count(name, "/") >= 16 {
		return false
	}
	if len(name) >= 2 && name[1] == ':' {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

// manifestIdentity hashes the installed manifest in Python's compact sorted
// form, with entries sorted by path.
func manifestIdentity(entries []governance.LockedObject) (string, error) {
	sorted := slices.Clone(entries)
	slices.SortFunc(sorted, func(a, b governance.LockedObject) int { return strings.Compare(a.Path, b.Path) })
	documents := make([]map[string]any, len(sorted))
	for i, entry := range sorted {
		documents[i] = map[string]any{"executable": entry.Executable, "path": entry.Path, "sha256": entry.SHA256, "size": entry.Size}
	}
	return compactDigest(documents)
}

func executableEntry(selection Locked) governance.LockedObject {
	for _, entry := range selection.Installed() {
		if entry.Executable {
			return entry
		}
	}
	return governance.LockedObject{}
}

// toolLayout names the private paths of one tool installation.
type toolLayout struct {
	target         string
	quarantineRoot string
	identityLock   string
	migrationLock  string
}

// prepareToolLayout creates the private directories of one installation and
// names its locks.
func prepareToolLayout(ctx context.Context, installRoot string, selection Locked, target string) (toolLayout, error) {
	artifactRoot := filepath.Join(installRoot, selection.ArtifactID())
	locks, quarantineRoot := filepath.Join(artifactRoot, ".locks"), filepath.Join(artifactRoot, ".quarantine")
	for _, directory := range []string{filepath.Dir(target), locks, quarantineRoot} {
		if err := ensurePrivateSubdirectory(ctx, directory, installRoot); err != nil {
			return toolLayout{}, err
		}
	}
	return toolLayout{
		target:         target,
		quarantineRoot: quarantineRoot,
		identityLock:   filepath.Join(locks, "install-"+filepath.Base(target)+".lock"),
		migrationLock:  filepath.Join(locks, "migration-"+selection.PlatformID()+".lock"),
	}, nil
}

func ensureTool(ctx context.Context, installRoot string, selection Locked, format archive.Format, fetch Fetch, legacy string) (string, error) {
	target, err := toolTarget(installRoot, selection)
	if err != nil {
		return "", err
	}
	layout, err := prepareToolLayout(ctx, installRoot, selection, target)
	if err != nil {
		return "", err
	}
	executable := filepath.Join(target, filepath.FromSlash(executableEntry(selection).Path))
	if present(target) {
		if reuseErr := reuseTool(ctx, layout, selection); reuseErr != nil {
			return "", reuseErr
		}
		return executable, nil
	}
	legacyFiles, err := migrateLegacyTool(ctx, layout, selection, legacy)
	if err != nil {
		return "", err
	}
	return executable, withLock(layout.identityLock, toolLockTimeout, func() error {
		return installTool(ctx, layout, selection, format, fetch, legacyFiles)
	})
}

// legacyContained reports whether a legacy carrier path stays in the
// checkout's tooling cache and outside the private installation root, after
// lexical normalization.
func legacyContained(root, legacy string) bool {
	base := filepath.Join(root, ".cache", "raes-sdl", "tooling")
	relative, err := filepath.Rel(base, filepath.Clean(legacy))
	if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return false
	}
	return !within(installationRoot(root), filepath.Clean(legacy))
}

func within(parent, name string) bool {
	relative, err := filepath.Rel(parent, name)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

// reuseTool admits an existing installation and makes its directory entry
// durable. A failed fast check is repeated under the identity lock, where an
// invalid installation is quarantined. A failed sync is an error.
func reuseTool(ctx context.Context, layout toolLayout, selection Locked) error {
	target := layout.target
	if validateToolTree(ctx, target, selection.Installed(), modeInstalled) == nil {
		return fsyncDirectory(ctx, filepath.Dir(target))
	}
	return withLock(layout.identityLock, toolLockTimeout, func() error {
		if !present(target) {
			return errCacheIntegrity
		}
		return validDurableTool(ctx, layout, selection)
	})
}

// validDurableTool admits the installation at the target, or quarantines it,
// and then makes its directory entry durable.
func validDurableTool(ctx context.Context, layout toolLayout, selection Locked) error {
	target := layout.target
	if err := validOrQuarantined(ctx, target, layout.quarantineRoot, func() error { return validateToolTree(ctx, target, selection.Installed(), modeInstalled) }); err != nil {
		return err
	}
	return fsyncDirectory(ctx, filepath.Dir(target))
}

// migrateLegacyTool quarantines a legacy carrier under the migration lock and
// returns its files when they verify.
func migrateLegacyTool(ctx context.Context, layout toolLayout, selection Locked, legacy string) (map[string][]byte, error) {
	if legacy == "" {
		return nil, nil //nolint:nilnil // No legacy carrier is a successful, empty migration.
	}
	var legacyFiles map[string][]byte
	err := withLock(layout.migrationLock, toolLockTimeout, func() error {
		var err error
		legacyFiles, err = legacyCarrier(ctx, legacy, selection, layout.quarantineRoot)
		return err
	})
	if err != nil {
		return nil, err
	}
	return legacyFiles, nil
}

// installTool publishes a new installation under the identity lock, from the
// legacy files or a fresh acquisition.
func installTool(ctx context.Context, layout toolLayout, selection Locked, format archive.Format, fetch Fetch, legacyFiles map[string][]byte) error {
	target := layout.target
	if err := cleanStaging(ctx, filepath.Dir(target), filepath.Base(target)); err != nil {
		return err
	}
	if present(target) {
		return validDurableTool(ctx, layout, selection)
	}
	files := legacyFiles
	if files == nil {
		var err error
		if files, err = materialize(ctx, selection, format, fetch); err != nil {
			return err
		}
	}
	if err := matchInstalled(files, selection.Installed()); err != nil {
		return err
	}
	return publishTool(ctx, target, selection.Installed(), files)
}

func materialize(ctx context.Context, selection Locked, format archive.Format, fetch Fetch) (map[string][]byte, error) {
	data, err := fetch(ctx)
	if err != nil {
		return nil, err
	}
	raw := selection.Raw()
	sum := sha256.Sum256(data)
	if len(raw) != 1 || int64(len(data)) != raw[0].Size || hex.EncodeToString(sum[:]) != raw[0].SHA256 {
		return nil, errRawMismatch
	}
	want := []archive.Want{}
	for _, entry := range selection.Installed() {
		want = append(want, archive.Want{Path: entry.Path, Size: entry.Size})
	}
	return archive.Extract(format, data, want)
}

// matchInstalled requires exactly the installed manifest, by path, size and digest.
func matchInstalled(files map[string][]byte, entries []governance.LockedObject) error {
	if len(files) != len(entries) {
		return archive.ErrManifestMismatch
	}
	for _, entry := range entries {
		payload, ok := files[entry.Path]
		sum := sha256.Sum256(payload)
		if !ok || int64(len(payload)) != entry.Size || hex.EncodeToString(sum[:]) != entry.SHA256 {
			return archive.ErrManifestMismatch
		}
	}
	return nil
}

// validOrQuarantined validates an existing installation under its lock. An
// interrupted APFS seal is completed first; anything else invalid is
// quarantined and refused for this call.
func validOrQuarantined(ctx context.Context, target, quarantineRoot string, validate func() error) error {
	if err := completeInterruptedSeal(ctx, target); err != nil {
		return err
	}
	if err := validate(); err != nil {
		if qerr := quarantine(ctx, target, quarantineRoot, "cache"); qerr != nil {
			return qerr
		}
		return errCacheIntegrity
	}
	return nil
}

// completeInterruptedSeal seals an installed root that an APFS publication
// left writable, and makes the seal durable. A failed sync is an error.
func completeInterruptedSeal(ctx context.Context, target string) error {
	if !renameNeedsWritableSource {
		return nil
	}
	state, err := lstat(target)
	if err != nil {
		return nil //nolint:nilerr // An absent target has no seal to complete; validation reports it.
	}
	if kind(state) != unix.S_IFDIR || !ownedByMe(state) || permissions(state) != 0o700 {
		return nil
	}
	_ = os.Chmod(target, 0o500) // #nosec G302 -- A sealed installed directory is owner read and search only.
	return fsyncDirectory(ctx, target)
}

// legacyCarrier always moves a legacy cache file into quarantine and reuses
// its bytes only when they verify.
func legacyCarrier(ctx context.Context, legacy string, selection Locked, quarantineRoot string) (map[string][]byte, error) {
	if !present(legacy) {
		return nil, nil //nolint:nilnil // no legacy carrier is a successful, empty migration.
	}
	installed := selection.Installed()
	if len(installed) != 1 {
		return nil, errLegacyIntegrity
	}
	container := filepath.Join(quarantineRoot, "legacy-"+randomHex())
	if err := os.Mkdir(container, 0o700); err != nil {
		return nil, err
	}
	moved := filepath.Join(container, filepath.Base(legacy))
	if err := os.Rename(legacy, moved); err != nil {
		return nil, err
	}
	if err := fsyncDirectory(ctx, filepath.Dir(legacy)); err != nil {
		return nil, err
	}
	if err := fsyncDirectory(ctx, container); err != nil {
		return nil, err
	}
	payload, err := readVerifiedFile(ctx, moved, installed[0], modeLegacy)
	makeNonExecutable(container)
	if err != nil {
		return nil, errLegacyIntegrity
	}
	if err := fsyncDirectory(ctx, container); err != nil {
		return nil, err
	}
	return map[string][]byte{installed[0].Path: payload}, nil
}

// readVerifiedFile reads one installed file through its opened inode and
// checks its owner, mode, link count, size and digest before and after.
func readVerifiedFile(ctx context.Context, name string, entry governance.LockedObject, mode verifyMode) ([]byte, error) {
	before, err := lstat(name)
	if err != nil {
		return nil, err
	}
	expected := uint32(0o400)
	if entry.Executable {
		expected = 0o500
	}
	modeOK := permissions(before) == expected
	switch mode {
	case modeLegacy:
		modeOK = !crossPrincipalWritable(ctx, before) && (!entry.Executable || before.Mode&0o100 != 0)
	case modeStaged:
		modeOK = permissions(before) == 0o600
	case modeInstalled:
	}
	if !ownedByMe(before) || !modeOK || kind(before) != unix.S_IFREG || before.Nlink != 1 || before.Size != entry.Size {
		return nil, errFileIntegrity
	}
	file, err := os.OpenFile(name, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0) // #nosec G304 -- An installation path below the guarded private root; O_NOFOLLOW and the inode check admit only the file that lstat saw.
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	opened, err := fstat(int(file.Fd()))
	if err != nil || kind(opened) != unix.S_IFREG || !sameFile(before, opened) {
		return nil, errFileIntegrity
	}
	payload, err := io.ReadAll(io.LimitReader(file, entry.Size+1))
	if err != nil {
		return nil, err
	}
	after, err := lstat(name)
	sum := sha256.Sum256(payload)
	if err != nil || int64(len(payload)) != entry.Size || hex.EncodeToString(sum[:]) != entry.SHA256 || !sameFile(opened, after) || kind(after) != unix.S_IFREG {
		return nil, errFileIntegrity
	}
	return payload, nil
}

// validateToolTree checks the whole installed tree: owner and mode of every
// directory, exactly the manifest's files and implied directories, and each file.
func validateToolTree(ctx context.Context, tree string, entries []governance.LockedObject, mode verifyMode) error {
	expectedFiles, expectedDirectories := map[string]bool{}, map[string]bool{".": true}
	for _, entry := range entries {
		expectedFiles[entry.Path] = true
		for parent := path.Dir(entry.Path); parent != "."; parent = path.Dir(parent) {
			expectedDirectories[parent] = true
		}
	}
	files, directories, err := scanToolTree(tree, mode)
	if err != nil {
		return err
	}
	if !mapsEqual(files, expectedFiles) || !mapsEqual(directories, expectedDirectories) {
		return archive.ErrTreeIntegrity
	}
	for _, entry := range entries {
		if _, err := readVerifiedFile(ctx, filepath.Join(tree, filepath.FromSlash(entry.Path)), entry, mode); err != nil {
			return err
		}
	}
	return nil
}

// scanToolTree lists the files and directories of a tree and checks the owner
// and mode of every directory.
func scanToolTree(tree string, mode verifyMode) (files, directories map[string]bool, err error) {
	directoryMode := uint32(0o500)
	if mode == modeStaged {
		directoryMode = 0o700
	}
	files, directories = map[string]bool{}, map[string]bool{}
	pending := []string{"."}
	for len(pending) > 0 {
		relative := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		state, statErr := lstat(filepath.Join(tree, filepath.FromSlash(relative)))
		if statErr != nil || kind(state) != unix.S_IFDIR || !ownedByMe(state) || mode != modeLegacy && permissions(state) != directoryMode {
			return nil, nil, archive.ErrTreeIntegrity
		}
		directories[relative] = true
		children, readErr := os.ReadDir(filepath.Join(tree, filepath.FromSlash(relative)))
		if readErr != nil {
			return nil, nil, readErr
		}
		for _, child := range children {
			name := path.Join(relative, child.Name())
			if child.IsDir() {
				pending = append(pending, name)
			} else {
				files[name] = true
			}
		}
	}
	return files, directories, nil
}

func mapsEqual(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for key := range a {
		if !b[key] {
			return false
		}
	}
	return true
}

// cleanStaging removes stale staging directories of one target.
func cleanStaging(ctx context.Context, parent, name string) error {
	children, err := os.ReadDir(parent)
	if err != nil {
		return err
	}
	for _, child := range children {
		if !strings.HasPrefix(child.Name(), ".stage-"+name+"-") {
			continue
		}
		stale := filepath.Join(parent, child.Name())
		if child.Type()&os.ModeSymlink != 0 || !child.IsDir() {
			_ = os.Remove(stale)
			continue
		}
		makeNonExecutable(stale)
		if err := os.RemoveAll(stale); err != nil {
			return err
		}
	}
	return fsyncDirectory(ctx, parent)
}

func writeFile(name string, payload []byte) error {
	file, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600) // #nosec G304 -- A new exclusive file in the caller's private stage; O_NOFOLLOW refuses a link.
	if err != nil {
		return err
	}
	_, writeErr := io.Copy(stageFileWriter(file), bytes.NewReader(payload))
	syncErr := file.Sync()
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}

func fsyncFile(name string) error {
	file, err := os.OpenFile(name, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0) // #nosec G304 -- A file that this package staged below the guarded private root; O_NOFOLLOW refuses a link.
	if err != nil {
		return err
	}
	syncErr := file.Sync()
	closeErr := file.Close()
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}

// sealStagedRoot seals the root before publication wherever the host can
// still rename a read-only directory.
func sealStagedRoot(ctx context.Context, stage string) error {
	if !renameNeedsWritableSource {
		if err := os.Chmod(stage, 0o500); err != nil { // #nosec G302 -- A sealed installed directory is owner read and search only.
			return err
		}
	}
	return fsyncDirectory(ctx, stage)
}

// publishStagedRoot renames the stage into place; only APFS seals afterward.
func publishStagedRoot(ctx context.Context, stage, target string) error {
	if err := os.Rename(stage, target); err != nil {
		return err
	}
	if renameNeedsWritableSource {
		checkpoint("renamed-unsealed", target)
		if err := os.Chmod(target, 0o500); err != nil { // #nosec G302 -- A sealed installed directory is owner read and search only.
			return err
		}
	}
	return fsyncDirectory(ctx, target)
}

func publishTool(ctx context.Context, target string, entries []governance.LockedObject, files map[string][]byte) (resultErr error) {
	stage, err := os.MkdirTemp(filepath.Dir(target), ".stage-"+filepath.Base(target)+"-")
	if err != nil {
		return err
	}
	defer func() {
		if present(stage) {
			makeNonExecutable(stage)
			_ = os.RemoveAll(stage)
		}
	}()
	if err := os.Chmod(stage, 0o700); err != nil { // #nosec G302 -- A private stage directory needs the owner search bit.
		return err
	}
	for _, entry := range entries {
		name := filepath.Join(stage, filepath.FromSlash(entry.Path))
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			return err
		}
		if err := writeFile(name, files[entry.Path]); err != nil {
			return err
		}
	}
	checkpoint("staged-written", stage)
	if err := validateToolTree(ctx, stage, entries, modeStaged); err != nil {
		return err
	}
	if err := sealToolStage(ctx, stage, entries); err != nil {
		return err
	}
	if err := sealStagedRoot(ctx, stage); err != nil {
		return err
	}
	checkpoint("staged-durable", stage)
	if err := publishStagedRoot(ctx, stage, target); err != nil {
		return err
	}
	checkpoint("published", target)
	if err := fsyncDirectory(ctx, filepath.Dir(target)); err != nil {
		return err
	}
	checkpoint("parent-durable", target)
	return validateToolTree(ctx, target, entries, modeInstalled)
}

func sealToolStage(ctx context.Context, stage string, entries []governance.LockedObject) error {
	directories := map[string]bool{}
	for _, entry := range entries {
		name := filepath.Join(stage, filepath.FromSlash(entry.Path))
		mode := os.FileMode(0o400)
		if entry.Executable {
			mode = 0o500
		}
		if err := os.Chmod(name, mode); err != nil {
			return err
		}
		if err := fsyncFile(name); err != nil {
			return err
		}
		for parent := path.Dir(entry.Path); parent != "."; parent = path.Dir(parent) {
			directories[parent] = true
		}
	}
	ordered := slices.Collect(mapKeys(directories))
	slices.SortFunc(ordered, func(a, b string) int { return strings.Count(b, "/") - strings.Count(a, "/") })
	for _, directory := range ordered {
		name := filepath.Join(stage, filepath.FromSlash(directory))
		if err := os.Chmod(name, 0o500); err != nil { // #nosec G302 -- A sealed installed directory is owner read and search only.
			return err
		}
		if err := fsyncDirectory(ctx, name); err != nil {
			return err
		}
	}
	return nil
}

func mapKeys(m map[string]bool) func(func(string) bool) {
	return func(yield func(string) bool) {
		for key := range m {
			if !yield(key) {
				return
			}
		}
	}
}
