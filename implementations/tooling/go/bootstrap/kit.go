package bootstrap

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/OpenRAE/rae/implementations/tooling/go/archive"
	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
	"github.com/OpenRAE/rae/implementations/tooling/go/install"
)

// KitPath is one installed kit path, relative to the kit root.
type KitPath struct {
	ArtifactID string `json:"artifact_id"`
	Path       string `json:"path"`
	ExtraPath  string `json:"extra_path,omitempty"`
}

// InstallGo installs the locked Go toolchain. The path is its GOROOT.
func InstallGo(ctx context.Context, root, hostProfileID, kit, artifactID string) (KitPath, error) {
	return installRooted(ctx, root, hostProfileID, kit, artifactID, rootedPayload{label: "Go", rootName: "go", prefix: "go/go"})
}

// InstallPython installs one locked relocatable CPython.
func InstallPython(ctx context.Context, root, hostProfileID, kit, artifactID string) (KitPath, error) {
	return installRooted(ctx, root, hostProfileID, kit, artifactID, rootedPayload{label: "Python", rootName: "python", prefix: "python/cpython-"})
}

// rootedPayload names one single-root kit payload: its message label, its
// archive root and its destination prefix.
type rootedPayload struct {
	label, rootName, prefix string
}

func installRooted(ctx context.Context, root, hostProfileID, kit, artifactID string, payload rootedPayload) (KitPath, error) {
	label, rootName, prefix := payload.label, payload.rootName, payload.prefix
	version, archive, err := lockedArchive(ctx, root, hostProfileID, kit, artifactID, label)
	if err != nil {
		return KitPath{}, err
	}
	defer func() { _ = archive.Close() }()
	if !portableComponent(path.Base(prefix) + version) {
		return KitPath{}, refusal(bootstrapPrefix + label + " version is not a portable path component")
	}
	relative := prefix + version
	destination := filepath.Join(kit, filepath.FromSlash(relative))
	if _, statErr := os.Lstat(destination); statErr == nil {
		return KitPath{}, refusal(bootstrapPrefix + label + " destination must be new")
	}
	if mkdirErr := os.MkdirAll(filepath.Dir(destination), 0o750); mkdirErr != nil {
		return KitPath{}, failure(bootstrapPrefix + label + " destination could not be created")
	}
	err = withStage(kit, "."+rootName+"-extract-", func(stage string) error {
		return placeRootedPayload(archive, stage, destination, label, rootName)
	})
	if err != nil {
		return KitPath{}, err
	}
	return KitPath{ArtifactID: artifactID, Path: relative}, nil
}

// portableComponent reports whether a name is one portable path component.
func portableComponent(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\\x00")
}

// singleRoot admits a non-empty archive whose every member is below rootName.
func singleRoot(rootName string) func([]*tar.Header) bool {
	return func(members []*tar.Header) bool {
		for _, member := range members {
			if firstComponent(member.Name) != rootName {
				return false
			}
		}
		return len(members) > 0
	}
}

// placeRootedPayload extracts a single-root archive into stage and moves its
// root to destination.
func placeRootedPayload(archive *os.File, stage, destination, label, rootName string) error {
	if err := extractArchive(archive, stage, singleRoot(rootName)); err != nil {
		if errors.Is(err, errUnexpectedShape) {
			return refusal(bootstrapPrefix + label + " archive has an unexpected root")
		}
		return refusal(bootstrapPrefix + label + " archive could not be extracted safely")
	}
	extracted := filepath.Join(stage, rootName)
	if !regularDirectory(extracted) {
		return refusal(bootstrapPrefix + label + " archive omits its payload root")
	}
	if err := os.Rename(extracted, destination); err != nil {
		return failure(bootstrapPrefix + label + " payload could not be moved into the kit root")
	}
	return nil
}

// InstallUV installs the locked uv and uvx clients into the kit's bin directory.
func InstallUV(ctx context.Context, root, hostProfileID, kit, artifactID string) (KitPath, error) {
	_, archive, err := lockedArchive(ctx, root, hostProfileID, kit, artifactID, "uv")
	if err != nil {
		return KitPath{}, err
	}
	defer func() { _ = archive.Close() }()
	destination := filepath.Join(kit, "bin")
	if mkdirErr := os.MkdirAll(destination, 0o750); mkdirErr != nil {
		return KitPath{}, failure("bootstrap uv destination could not be created")
	}
	err = withStage(kit, ".uv-extract-", func(stage string) error {
		rootName := ""
		if extractErr := extractArchive(archive, stage, uvShape(&rootName)); extractErr != nil {
			if errors.Is(extractErr, errUnexpectedShape) {
				return refusal("bootstrap uv archive has an unexpected shape")
			}
			return refusal("bootstrap uv archive could not be extracted safely")
		}
		return installUVClients(kit, filepath.Join(filepath.Base(stage), rootName))
	})
	if err != nil {
		return KitPath{}, err
	}
	return KitPath{ArtifactID: artifactID, Path: "bin/uv", ExtraPath: "bin/uvx"}, nil
}

// installUVClients opens the kit once and places the clients below it.
func installUVClients(kit, extracted string) error {
	root, err := os.OpenRoot(kit)
	if err != nil {
		return failure("bootstrap uv destination could not be opened")
	}
	defer func() { _ = root.Close() }()
	return placeUVClients(root, extracted, "bin")
}

// uvShape admits a non-empty archive of regular files and directories below
// one root, and records that root.
func uvShape(rootName *string) func([]*tar.Header) bool {
	return func(members []*tar.Header) bool {
		roots := map[string]bool{}
		for _, member := range members {
			roots[firstComponent(member.Name)] = true
			if member.Typeflag != tar.TypeReg && member.Typeflag != tar.TypeDir {
				return false
			}
			*rootName = firstComponent(member.Name)
		}
		return len(members) > 0 && len(roots) == 1 && !roots[""]
	}
}

// placeUVClients installs uv and uvx together. It checks both sources and
// destinations before it moves either client, and removes a client that this
// call moved when the other cannot be installed. The paths are relative to
// root, which confines each operation to the kit directory.
func placeUVClients(root *os.Root, extracted, destination string) error {
	names := []string{"uv", "uvx"}
	for _, name := range names {
		source, target := filepath.Join(extracted, name), filepath.Join(destination, name)
		if info, err := root.Lstat(source); err != nil || !info.Mode().IsRegular() {
			return refusal("bootstrap uv archive omits its " + name + " client")
		}
		if _, err := root.Lstat(target); err == nil {
			return refusal("bootstrap uv destination " + name + " must be new")
		}
	}
	placed := []string{}
	for _, name := range names {
		target := filepath.Join(destination, name)
		if err := moveUVClient(root, filepath.Join(extracted, name), target); err != nil {
			for _, done := range placed {
				_ = root.Remove(done)
			}
			return failure("bootstrap uv payload could not install its " + name + " client in the kit root")
		}
		placed = append(placed, target)
	}
	return nil
}

// moveUVClient makes one client executable, then moves it into the kit.
func moveUVClient(root *os.Root, source, target string) error {
	info, err := root.Stat(source)
	if err != nil {
		return err
	}
	if err := root.Chmod(source, info.Mode().Perm()|0o111); err != nil {
		return err
	}
	return renameClient(root, source, target)
}

// renameClient is the uv client move. Tests replace it to inject failure.
var renameClient = (*os.Root).Rename //nolint:gochecknoglobals // Test seam for the client move; production never reassigns it.

// lockedArchive returns the host-selected version and the open imported
// archive after an exact lock check. The kit must be private, and the caller
// reads the same descriptor that was verified, then closes it.
func lockedArchive(ctx context.Context, root, hostProfileID, kit, artifactID, label string) (string, *os.File, error) {
	_, artifacts, err := hostSelection(root, hostProfileID)
	if err != nil {
		return "", nil, err
	}
	artifact, ok := artifacts[artifactID]
	if !ok {
		return "", nil, refusal(bootstrapPrefix + label + " payload is not selected by the host profile")
	}
	raws := artifact.Raw()
	if len(raws) != 1 {
		return "", nil, refusal(bootstrapPrefix + label + " payload must have exactly one raw archive")
	}
	if requirePrivateKit(ctx, kit) != nil {
		return "", nil, errPrivateKit
	}
	file, verified, err := openVerified(filepath.Join(kit, "archives", artifactID, filepath.FromSlash(raws[0].Path)), raws[0])
	if err != nil {
		return "", nil, failure(bootstrapPrefix + label + " archive could not be read")
	}
	if !verified {
		return "", nil, refusal(bootstrapPrefix + label + " archive differs from the validated lock")
	}
	return artifact.Version(), file, nil
}

var errPrivateKit = refusal("bootstrap kit directory must be private to the current user")

// requirePrivateKit is the private-directory check. Tests replace it to model
// a shared kit.
var requirePrivateKit = install.RequirePrivateDirectory //nolint:gochecknoglobals // Test seam for the private-directory check; production never reassigns it.

// openVerified opens a regular file without following a link or blocking on
// a special file, and checks its type, size and digest from that descriptor. It returns the open file, rewound,
// only when it matches; a missing or mismatched file is not verified.
func openVerified(name string, raw governance.LockedObject) (*os.File, bool, error) {
	file, err := os.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0) // #nosec G304 -- The kit archive path that the lock selects.
	if err != nil {
		return nil, false, nil //nolint:nilerr // A missing or linked archive is unverified, not a read failure.
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != raw.Size {
		_ = file.Close()
		return nil, false, nil //nolint:nilerr // A non-regular or resized archive is unverified.
	}
	digest := sha256.New()
	if _, err := io.Copy(digest, io.LimitReader(file, raw.Size+1)); err != nil {
		_ = file.Close()
		return nil, false, err
	}
	if hex.EncodeToString(digest.Sum(nil)) != raw.SHA256 {
		_ = file.Close()
		return nil, false, nil
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		_ = file.Close()
		return nil, false, err
	}
	return file, true, nil
}

// withStage holds one private temporary directory inside the kit.
func withStage(kit, prefix string, run func(string) error) error {
	stage, err := os.MkdirTemp(kit, prefix)
	if err != nil {
		return failure("bootstrap kit extraction directory could not be created")
	}
	runErr := run(stage)
	if err := os.RemoveAll(stage); err != nil && runErr == nil {
		return failure("bootstrap kit extraction directory could not be removed")
	}
	return runErr
}

// firstComponent returns the first component of a member name after the
// normalization that Python's PurePosixPath applies.
func firstComponent(name string) string {
	for part := range strings.SplitSeq(name, "/") {
		if part != "" && part != "." {
			return part
		}
	}
	return ""
}

var errUnexpectedShape = errors.New("archive has an unexpected shape")

// extractArchive extracts a gzip tar archive into stage with the rules of
// Python's data filter: no absolute or escaping names, links only inside the
// stage, no special files, and no setuid, setgid, sticky or group or other
// write bits.
func extractArchive(file *os.File, stage string, admit func([]*tar.Header) bool) error {
	members, err := readMembers(file)
	if err != nil {
		return err
	}
	if !admit(members) {
		return errUnexpectedShape
	}
	if _, seekErr := file.Seek(0, io.SeekStart); seekErr != nil {
		return seekErr
	}
	decompressed, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(stage)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	reader := tar.NewReader(decompressed)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return archive.DrainTrailer(decompressed)
		}
		if err != nil && !errors.Is(err, tar.ErrInsecurePath) {
			return err
		}
		if err := extractMember(root, stage, header, reader); err != nil {
			return err
		}
	}
}

// readMembers reads every member header of the verified archive descriptor
// from its start.
func readMembers(file *os.File) ([]*tar.Header, error) {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	decompressed, err := gzip.NewReader(file)
	if err != nil {
		return nil, err
	}
	reader := tar.NewReader(decompressed)
	members := []*tar.Header{}
	budget := traversalBudget{limits: kitLimits}
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return members, archive.DrainTrailer(decompressed)
		}
		if err != nil && !errors.Is(err, tar.ErrInsecurePath) {
			return nil, err
		}
		if err := budget.admit(header); err != nil {
			return nil, err
		}
		members = append(members, header)
	}
}

// kitLimits bounds every bootstrap archive traversal with the archive
// package's implementation-owned tree ceiling.
var kitLimits = archive.Ceiling //nolint:gochecknoglobals // Test seam for the immutable tree ceiling; production never reassigns it.

var errTraversalLimit = errors.New("archive exceeds the tree traversal limits")

// traversalBudget counts members and expanded bytes of one traversal.
type traversalBudget struct {
	limits         archive.Limits
	members, bytes int64
}

func (b *traversalBudget) admit(header *tar.Header) error {
	b.members++
	if header.Size > 0 {
		b.bytes += header.Size
	}
	if b.members > b.limits.Files || header.Size < 0 || b.bytes > b.limits.Bytes {
		return errTraversalLimit
	}
	return nil
}

// realpath resolves each component in order through existing links and
// applies a missing component lexically, as Python's non-strict realpath does.
func realpath(name string) string {
	if !filepath.IsAbs(name) {
		if absolute, err := filepath.Abs(name); err == nil {
			name = absolute
		}
	}
	return resolveComponents("/", strings.Split(filepath.ToSlash(name), "/"), 0)
}

const maxLinkDepth = 40

func resolveComponents(current string, parts []string, depth int) string {
	for _, part := range parts {
		switch part {
		case "", ".":
			continue
		case "..":
			current = filepath.Dir(current)
			continue
		}
		candidate := filepath.Join(current, part)
		info, err := os.Lstat(candidate)
		if err != nil || info.Mode()&os.ModeSymlink == 0 || depth >= maxLinkDepth {
			current = candidate
			continue
		}
		target, err := os.Readlink(candidate)
		if err != nil {
			current = candidate
			continue
		}
		base := current
		if filepath.IsAbs(target) {
			base = "/"
		}
		current = resolveComponents(base, strings.Split(filepath.ToSlash(target), "/"), depth+1)
	}
	return current
}

// confinedPath returns the stage-relative destination of a member path when
// it stays inside the stage. The member path is resolved before any lexical
// cleaning, so a link to the stage root cannot carry ".." outside it.
func confinedPath(stage, name string) (string, bool) {
	root := realpath(stage)
	target := resolveComponents(root, strings.Split(name, "/"), 0)
	if target != root && !strings.HasPrefix(target, root+string(filepath.Separator)) {
		return "", false
	}
	relative, err := filepath.Rel(root, target)
	if err != nil || !filepath.IsLocal(relative) && relative != "." {
		return "", false
	}
	return relative, true
}

// extractMember writes one admitted member through root, which confines
// every filesystem operation to the stage. The lexical check keeps the
// reference refusals; root also refuses any escape through a link.
func extractMember(root *os.Root, stage string, header *tar.Header, content io.Reader) error {
	if strings.HasPrefix(header.Name, "/") {
		return errors.New("absolute member name")
	}
	target, ok := confinedPath(stage, header.Name)
	if !ok {
		return errors.New("member outside the destination")
	}
	switch header.Typeflag {
	case tar.TypeDir:
		return root.MkdirAll(target, 0o750)
	case tar.TypeReg:
		return extractFile(root, target, os.FileMode(header.Mode&0o7777), content)
	case tar.TypeSymlink:
		if strings.HasPrefix(header.Linkname, "/") {
			return errors.New("absolute link")
		}
		if _, ok := confinedPath(stage, path.Dir(header.Name)+"/"+header.Linkname); !ok {
			return errors.New("link outside the destination")
		}
		if err := root.MkdirAll(filepath.Dir(target), 0o750); err != nil {
			return err
		}
		return root.Symlink(header.Linkname, target)
	case tar.TypeLink:
		source, ok := confinedPath(stage, header.Linkname)
		if !ok || strings.HasPrefix(header.Linkname, "/") {
			return errors.New("link outside the destination")
		}
		return root.Link(source, target)
	default:
		return errors.New("special member")
	}
}

// extractFile writes one regular member without setuid, setgid, sticky or
// group or other write bits. A file that its owner cannot execute is not
// executable by anyone.
func extractFile(root *os.Root, target string, mode os.FileMode, content io.Reader) error {
	mode &= 0o755
	if mode&0o100 == 0 {
		mode &^= 0o011
	}
	mode |= 0o600
	if err := root.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return err
	}
	output, err := root.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(output, content)
	closeErr := output.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	return root.Chmod(target, mode)
}
