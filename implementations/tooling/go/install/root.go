package install

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/OpenRAE/rae/implementations/tooling/go/archive"
)

// Installation refusals.
const (
	errUnsafeRoot      = archive.Error("unsafe-private-root")
	errFileIntegrity   = archive.Error("file-integrity-failure")
	errCacheIntegrity  = archive.Error("cache-integrity-failure")
	errLegacyIntegrity = archive.Error("legacy-integrity-failure")
	errRawIntegrity    = archive.Error("raw-integrity-failure")
	errRawMismatch     = archive.Error("raw-manifest-mismatch")
	errInvalidSelect   = archive.Error("invalid-selection")
	errUnsafeLock      = archive.Error("unsafe-lock-file")
	errLockTimeout     = archive.Error("lock-timeout")
	errStorage         = archive.Error("storage-exhausted")
	errFilesystem      = archive.Error("filesystem-failure")
	errMissing         = archive.Error("installation-missing")
)

// Host seams. Tests replace them to model other hosts and crash points.
var (
	renameNeedsWritableSource = runtime.GOOS == "darwin"                                      //nolint:gochecknoglobals // Host seam; tests model the APFS rename rule.
	darwinHost                = runtime.GOOS == "darwin"                                      //nolint:gochecknoglobals // Host seam; tests model the macOS directory sync.
	syncExecutable            = "/bin/sync"                                                   //nolint:gochecknoglobals // Test seam for the fixed system executable; production never reassigns it.
	checkpoint                = func(string, string) { /* Production has no crash point. */ } //nolint:gochecknoglobals // Test seam for crash points; production keeps the no-op.
	getentExecutable          = "/usr/bin/getent"                                             //nolint:gochecknoglobals // Test seam for the fixed system account database client.
	lockPoll                  = 50 * time.Millisecond                                         //nolint:gochecknoglobals // Test seam for the fixed lock poll interval.
)

const (
	directoryFlags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
	opSync         = "sync"
	// syncWall bounds the macOS system sync command.
	syncWall = 10 * time.Second
)

func lstat(name string) (*unix.Stat_t, error) {
	var state unix.Stat_t
	if err := unix.Lstat(name, &state); err != nil {
		return nil, &fs.PathError{Op: "lstat", Path: name, Err: err}
	}
	return &state, nil
}

func fstat(fd int) (*unix.Stat_t, error) {
	var state unix.Stat_t
	if err := unix.Fstat(fd, &state); err != nil {
		return nil, &fs.PathError{Op: "fstat", Path: "", Err: err}
	}
	return &state, nil
}

func sameFile(a, b *unix.Stat_t) bool { return a.Dev == b.Dev && a.Ino == b.Ino }

func kind(state *unix.Stat_t) uint32 { return modeBits(state) & unix.S_IFMT }

func permissions(state *unix.Stat_t) uint32 { return modeBits(state) & 0o777 }

func ownedByMe(state *unix.Stat_t) bool { return int(state.Uid) == os.Geteuid() }

// crossPrincipalWritable reports whether another OS principal can write.
func crossPrincipalWritable(ctx context.Context, state *unix.Stat_t) bool {
	return state.Mode&0o002 != 0 || state.Mode&0o020 != 0 && groupHasOtherPrincipal(ctx, state.Gid)
}

// groupHasOtherPrincipal reports whether a group admits a principal other than
// the current user, from its explicit members and the accounts whose primary
// group it is. Both come from the system account database through the name
// service, as the reference's grp and pwd lookups do. A lookup failure, or a
// host without that client, counts as another principal.
func groupHasOtherPrincipal(ctx context.Context, gid uint32) bool {
	current, err := user.LookupId(strconv.Itoa(os.Geteuid()))
	if err != nil {
		return true
	}
	members, complete := groupPrincipals(ctx, strconv.FormatUint(uint64(gid), 10))
	if !complete {
		return true
	}
	delete(members, current.Username)
	return len(members) > 0
}

const accountOutputLimit = 16 * 1024 * 1024

// groupPrincipals returns the explicit members of a group and the accounts
// whose primary group it is. It reports false when the group is absent or the
// account database cannot be read completely.
func groupPrincipals(ctx context.Context, group string) (map[string]bool, bool) {
	members := map[string]bool{}
	found := false
	if err := scanAccounts(ctx, []string{"group", group}, func(fields []string) {
		found = addGroupMembers(members, fields, group) || found
	}); err != nil || !found {
		return nil, false
	}
	if err := scanAccounts(ctx, []string{"passwd"}, func(fields []string) {
		if len(fields) >= 4 && fields[3] == group {
			members[fields[0]] = true
		}
	}); err != nil {
		return nil, false
	}
	return members, true
}

// addGroupMembers adds the explicit members of one group entry when it names
// the group, and reports whether it did.
func addGroupMembers(members map[string]bool, fields []string, group string) bool {
	if len(fields) < 4 || fields[2] != group {
		return false
	}
	for name := range strings.SplitSeq(fields[3], ",") {
		if name != "" {
			members[name] = true
		}
	}
	return true
}

// limitedOutput keeps at most accountOutputLimit bytes of child output.
type limitedOutput struct {
	data     strings.Builder
	exceeded bool
}

func (o *limitedOutput) Write(data []byte) (int, error) {
	if o.data.Len()+len(data) > accountOutputLimit {
		o.exceeded = true
		return len(data), nil
	}
	o.data.Write(data)
	return len(data), nil
}

// scanAccounts reads one account database through the fixed getent client.
func scanAccounts(ctx context.Context, args []string, visit func([]string)) error {
	run, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	command := exec.CommandContext(run, getentExecutable, args...) // #nosec G204 G702 -- Fixed system client and fixed database names.
	command.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin"}
	output := &limitedOutput{}
	command.Stdout = output
	if err := command.Run(); err != nil {
		return err
	}
	if output.exceeded {
		return errors.New("account database output exceeds its limit")
	}
	for line := range strings.SplitSeq(output.data.String(), "\n") {
		if line != "" {
			visit(strings.Split(line, ":"))
		}
	}
	return nil
}

func privateDirectoryState(ctx context.Context, state *unix.Stat_t, exact uint32) error {
	if kind(state) != unix.S_IFDIR || !ownedByMe(state) || crossPrincipalWritable(ctx, state) {
		return errUnsafeRoot
	}
	if exact != 0 && permissions(state) != exact {
		return errUnsafeRoot
	}
	return nil
}

func privateDirectory(ctx context.Context, name string, exact uint32) error {
	state, err := lstat(name)
	if err != nil {
		return err
	}
	return privateDirectoryState(ctx, state, exact)
}

// trustedAnchor checks every ancestor of the checkout. Only a sticky ancestor
// may be writable by another principal; the checkout itself never may.
func trustedAnchor(ctx context.Context, repoRoot string) (string, error) {
	anchor, err := filepath.Abs(repoRoot)
	if err != nil {
		return "", err
	}
	for current := anchor; ; current = filepath.Dir(current) {
		state, err := lstat(current)
		if err != nil {
			return "", errUnsafeRoot
		}
		if kind(state) != unix.S_IFDIR {
			return "", errUnsafeRoot
		}
		sticky := current != anchor && state.Mode&unix.S_ISVTX != 0
		if crossPrincipalWritable(ctx, state) && !sticky {
			return "", errUnsafeRoot
		}
		if current == filepath.Dir(current) {
			break
		}
	}
	return anchor, privateDirectory(ctx, anchor, 0)
}

// RequirePrivateDirectory checks dir as the installation guard checks a
// checkout: dir is a directory that the current user owns and that no other
// principal can write, and only a sticky ancestor may be writable by another
// principal.
func RequirePrivateDirectory(ctx context.Context, dir string) error {
	_, err := trustedAnchor(ctx, dir)
	return err
}

type heldDirectory struct {
	fd   int
	path string
}

// withPrivateRoot holds no-follow descriptors for the trusted namespace while
// run executes, creating the private installation root when it is absent.
func withPrivateRoot(ctx context.Context, repoRoot, installRoot string, run func() error) error {
	anchor, err := trustedAnchor(ctx, repoRoot)
	if err != nil {
		return err
	}
	relative, err := filepath.Rel(repoRoot, installRoot)
	if err != nil || relative == "." || strings.HasPrefix(relative, "..") {
		return errUnsafeRoot
	}
	held := []heldDirectory{}
	defer func() {
		for _, item := range slices.Backward(held) {
			_ = unix.Close(item.fd)
		}
	}()
	fd, err := unix.Open(anchor, directoryFlags, 0)
	if err != nil {
		return errUnsafeRoot
	}
	held = append(held, heldDirectory{fd, anchor})
	if !heldUnchanged(held[0]) {
		return errUnsafeRoot
	}
	if err := holdPrivateChain(ctx, &held, strings.Split(relative, string(filepath.Separator))); err != nil {
		return err
	}
	if err := run(); err != nil {
		return err
	}
	for _, item := range held {
		if !heldUnchanged(item) {
			return errUnsafeRoot
		}
	}
	return nil
}

// holdPrivateChain creates and holds each component below the last held
// directory. Every component must be private; the last must be exactly 0700.
func holdPrivateChain(ctx context.Context, held *[]heldDirectory, parts []string) error {
	parent := (*held)[len(*held)-1]
	for i, part := range parts {
		exact := uint32(0)
		if i == len(parts)-1 {
			exact = 0o700
		}
		child, err := holdPrivateChild(parent, part)
		if err != nil {
			return err
		}
		*held = append(*held, child)
		if privateHeld(ctx, child, exact) != nil {
			return errUnsafeRoot
		}
		parent = child
	}
	return nil
}

// holdPrivateChild creates one owner-only component if it is absent and
// opens it without following a link.
func holdPrivateChild(parent heldDirectory, part string) (heldDirectory, error) {
	if err := unix.Mkdirat(parent.fd, part, 0o700); err != nil && !errors.Is(err, unix.EEXIST) {
		return heldDirectory{}, errUnsafeRoot
	}
	child, err := unix.Openat(parent.fd, part, directoryFlags, 0)
	if err != nil {
		return heldDirectory{}, errUnsafeRoot
	}
	return heldDirectory{child, filepath.Join(parent.path, part)}, nil
}

// privateHeld checks a held component's state and that its path still names
// the held directory.
func privateHeld(ctx context.Context, item heldDirectory, exact uint32) error {
	state, err := fstat(item.fd)
	if err != nil || privateDirectoryState(ctx, state, exact) != nil || !heldUnchanged(item) {
		return errUnsafeRoot
	}
	return nil
}

func heldUnchanged(item heldDirectory) bool {
	opened, err := fstat(item.fd)
	if err != nil {
		return false
	}
	current, err := lstat(item.path)
	return err == nil && sameFile(opened, current)
}

// ensurePrivateSubdirectory creates each component below the installation
// root as an owner-only directory and checks it exactly.
func ensurePrivateSubdirectory(ctx context.Context, name, root string) error {
	relative, err := filepath.Rel(root, name)
	if err != nil || strings.HasPrefix(relative, "..") {
		return errUnsafeRoot
	}
	if err := privateDirectory(ctx, root, 0o700); err != nil {
		return err
	}
	current := root
	if relative == "." {
		return nil
	}
	for part := range strings.SplitSeq(relative, string(filepath.Separator)) {
		current = filepath.Join(current, part)
		if err := os.Mkdir(current, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		if err := privateDirectory(ctx, current, 0o700); err != nil {
			return err
		}
	}
	return nil
}

// fsyncDirectory makes a directory entry durable. APFS refuses fsync on a
// directory descriptor, so macOS uses the system sync command.
func fsyncDirectory(ctx context.Context, name string) error {
	if darwinHost {
		return systemSync(ctx, name)
	}
	fd, err := unix.Open(name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return &fs.PathError{Op: "open", Path: name, Err: err}
	}
	defer func() { _ = unix.Close(fd) }()
	if err := unix.Fsync(fd); err != nil {
		return &fs.PathError{Op: "fsync", Path: name, Err: err}
	}
	return nil
}

// systemSync runs the system sync command under its own fixed wall. The wall
// is independent of caller cancellation, so durability is never cut short. A
// child that outlives the wall is killed and not awaited.
func systemSync(ctx context.Context, name string) error {
	run, cancel := context.WithTimeout(context.WithoutCancel(ctx), syncWall)
	defer cancel()
	command := exec.CommandContext(run, syncExecutable) // #nosec G204 -- fixed system executable.
	done := make(chan error, 1)
	if err := command.Start(); err != nil {
		return &fs.PathError{Op: opSync, Path: name, Err: unix.EIO}
	}
	go func() { done <- command.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return &fs.PathError{Op: opSync, Path: name, Err: unix.EIO}
		}
	case <-run.Done():
		_ = command.Process.Kill()
		return &fs.PathError{Op: opSync, Path: name, Err: unix.EIO}
	}
	return nil
}

func present(name string) bool {
	_, err := lstat(name)
	return err == nil
}

// makeNonExecutable removes execute permission from a quarantined object.
func makeNonExecutable(name string) {
	state, err := lstat(name)
	if err != nil || kind(state) == unix.S_IFLNK {
		return
	}
	if kind(state) == unix.S_IFREG {
		_ = os.Chmod(name, 0o600)
		return
	}
	if kind(state) != unix.S_IFDIR {
		return
	}
	_ = os.Chmod(name, 0o700) // #nosec G302 -- An owner-only directory needs the search bit to stay traversable.
	root, err := os.OpenRoot(name)
	if err != nil {
		return
	}
	defer func() { _ = root.Close() }()
	_ = fs.WalkDir(root.FS(), ".", func(child string, entry fs.DirEntry, err error) error {
		if err != nil || entry.Type()&fs.ModeSymlink != 0 || child == "." {
			return nil //nolint:nilerr // Hardening is best effort; an unreadable child keeps its mode and the walk continues.
		}
		mode := fs.FileMode(0o600)
		if entry.IsDir() {
			mode = 0o700
		}
		_ = root.Chmod(child, mode)
		return nil
	})
}

// quarantine moves an untrusted object aside. Quarantine content is never
// deleted and never stays executable.
func quarantine(ctx context.Context, name, root, prefix string) error {
	if err := privateDirectory(ctx, root, 0o700); err != nil {
		return err
	}
	destination := filepath.Join(root, prefix+"-"+randomHex())
	if state, err := lstat(name); err == nil && kind(state) == unix.S_IFDIR && ownedByMe(state) {
		_ = os.Chmod(name, 0o700) // #nosec G302 -- An owner-only directory needs the search bit to stay traversable.
	}
	if err := os.Rename(name, destination); err != nil {
		return err
	}
	makeNonExecutable(destination)
	if err := fsyncDirectory(ctx, filepath.Dir(name)); err != nil {
		return err
	}
	return fsyncDirectory(ctx, root)
}

func privateLockState(state *unix.Stat_t, exact bool) bool {
	private := state.Mode&0o177 == 0
	if exact {
		private = permissions(state) == 0o600
	}
	return kind(state) == unix.S_IFREG && ownedByMe(state) && state.Nlink == 1 && private
}

// withLock holds a native exclusive lock on a private lock file.
func withLock(name string, timeout time.Duration, run func() error) error {
	if state, err := lstat(name); err == nil && !privateLockState(state, false) {
		return errUnsafeLock
	}
	fd, err := unix.Open(name, unix.O_RDWR|unix.O_CREAT|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return &fs.PathError{Op: "open", Path: name, Err: err}
	}
	defer func() { _ = unix.Close(fd) }()
	_ = unix.Fchmod(fd, 0o600)
	// A timer measures the wait on the monotonic clock, never wall time.
	expired := time.NewTimer(timeout)
	defer expired.Stop()
	for {
		lockErr := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB)
		if lockErr == nil {
			break
		}
		if !errors.Is(lockErr, unix.EWOULDBLOCK) && !errors.Is(lockErr, unix.EINTR) {
			return &fs.PathError{Op: "flock", Path: name, Err: lockErr}
		}
		select {
		case <-expired.C:
			return errLockTimeout
		default:
		}
		time.Sleep(lockPoll)
	}
	defer func() { _ = unix.Flock(fd, unix.LOCK_UN) }()
	state, err := lstat(name)
	if err != nil || !privateLockState(state, true) {
		return errUnsafeLock
	}
	return run()
}

// statTimes returns the modification and change times of a file.
func statTimes(state *unix.Stat_t) [2]unix.Timespec { return [2]unix.Timespec{state.Mtim, state.Ctim} }
