package store

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const (
	databaseName     = "control-plane.sqlite3"
	lockName         = "runtime-owner.lock"
	privateDirectory = 0o700
	privateFile      = 0o600
)

func sidecarSuffixes() [3]string { return [3]string{"-wal", "-shm", "-journal"} }

type localOwner struct {
	path                string
	root                *os.Root
	dir                 *os.File
	lock                *os.File
	dirID, lockID, dbID fs.FileInfo
	create              bool
}

func storeDirectory(path string) (string, error) {
	if path == "" || strings.ContainsRune(path, 0) || len(path) > 4096 {
		return "", errInvalidScope
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", errUnavailableStore
	}
	parent, err := resolveParents(filepath.Dir(absolute))
	if err != nil {
		return "", errUnavailableStore
	}
	return filepath.Join(parent, filepath.Base(absolute)), nil
}

func resolveParents(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil || !errors.Is(err, fs.ErrNotExist) {
		return resolved, err
	}
	parent := filepath.Dir(path)
	if parent == path {
		return "", err
	}
	resolved, err = resolveParents(parent)
	return filepath.Join(resolved, filepath.Base(path)), err
}

func writableDirectory(path string, create, strict bool) (*os.Root, *os.File, fs.FileInfo, error) {
	metadata, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) && create {
		if createErr := os.MkdirAll(path, privateDirectory); createErr != nil {
			return nil, nil, nil, errUnavailableStore
		}
		metadata, err = os.Lstat(path)
	}
	if err != nil || !safeDirectory(metadata) || strict && metadata.Mode().Perm() != privateDirectory {
		return nil, nil, nil, errUnavailableStore
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, nil, nil, errUnavailableStore
	}
	dir, err := root.Open(".")
	if err != nil {
		_ = root.Close()
		return nil, nil, nil, errUnavailableStore
	}
	opened, err := dir.Stat()
	if err != nil || !safeDirectory(opened) || !os.SameFile(metadata, opened) ||
		opened.Mode().Perm() != privateDirectory && dir.Chmod(privateDirectory) != nil {
		_ = dir.Close()
		_ = root.Close()
		return nil, nil, nil, errUnavailableStore
	}
	return root, dir, metadata, nil
}

func safeDirectory(info fs.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && info.IsDir() && int64(stat.Uid) == int64(os.Geteuid())
}

func safeFile(info fs.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && info.Mode().IsRegular() && int64(stat.Uid) == int64(os.Geteuid()) && stat.Nlink == 1
}

func inspectedFile(root *os.Root, name string, fixMode bool) (fs.FileInfo, error) {
	info, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil //nolint:nilnil // No filesystem entry exists at this name.
	}
	if err != nil || !safeFile(info) {
		return nil, errUnavailableStore
	}
	if info.Mode().Perm() == privateFile {
		return info, nil
	}
	if !fixMode {
		return nil, errUnavailableStore
	}
	file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, errUnavailableStore
	}
	defer func() { _ = file.Close() }()
	opened, err := file.Stat()
	if err != nil || !safeFile(opened) || !os.SameFile(info, opened) || file.Chmod(privateFile) != nil {
		return nil, errUnavailableStore
	}
	return samePrivateFile(root, name, opened)
}

func samePrivateFile(root *os.Root, name string, want fs.FileInfo) (fs.FileInfo, error) {
	info, err := root.Lstat(name)
	if err != nil || !safeFile(info) || !os.SameFile(info, want) || info.Mode().Perm() != privateFile {
		return nil, errOwnerLost
	}
	return info, nil
}

func verifySidecars(root *os.Root, name string, allow bool) error {
	for _, suffix := range sidecarSuffixes() {
		info, err := inspectedFile(root, name+suffix, false)
		if err != nil {
			return err
		}
		if info != nil && !allow {
			return provider.ErrConflict
		}
	}
	return nil
}

func requireSingleWorker() error {
	for _, key := range []string{"WEB_CONCURRENCY", "UVICORN_WORKERS"} {
		value := strings.TrimSpace(os.Getenv(key))
		if value == "" {
			continue
		}
		count, err := strconv.Atoi(value)
		if err != nil || count != 1 {
			return errUnavailableStore
		}
	}
	return nil
}

func acquireLocal(ctx context.Context, path string, create, strict bool) (*localOwner, error) {
	if err := requireSingleWorker(); err != nil {
		return nil, err
	}
	root, dir, id, err := writableDirectory(path, create, strict)
	if err != nil {
		return nil, err
	}
	owner := &localOwner{path: path, root: root, dir: dir, dirID: id, create: create}
	if err := owner.acquire(ctx); err != nil {
		_ = owner.close()
		return nil, err
	}
	return owner, nil
}

func tryLock(file *os.File) error {
	err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
		return provider.ErrConflict
	}
	if err != nil {
		return errUnavailableStore
	}
	return nil
}

func (l *localOwner) acquire(ctx context.Context) error {
	if err := tryLock(l.dir); err != nil {
		return err
	}
	if _, err := inspectedFile(l.root, lockName, true); err != nil {
		return err
	}
	var err error
	l.lock, err = l.root.OpenFile(lockName, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, privateFile)
	if err != nil {
		return errUnavailableStore
	}
	l.lockID, err = l.lock.Stat()
	if err != nil || !safeFile(l.lockID) || l.lockID.Mode().Perm() != privateFile {
		return errUnavailableStore
	}
	if err := tryLock(l.lock); err != nil {
		return err
	}
	return l.check(ctx)
}

func (l *localOwner) check(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := os.Lstat(l.path)
	if err != nil || !safeDirectory(info) || info.Mode().Perm() != privateDirectory || !os.SameFile(info, l.dirID) {
		return errOwnerLost
	}
	if _, err := samePrivateFile(l.root, lockName, l.lockID); err != nil {
		return err
	}
	if l.dbID != nil {
		if _, err := samePrivateFile(l.root, databaseName, l.dbID); err != nil {
			return err
		}
	}
	return verifySidecars(l.root, databaseName, true)
}

func (l *localOwner) close() error {
	var lockErr error
	if l.lock != nil {
		lockErr = l.lock.Close()
	}
	if err := errors.Join(lockErr, l.dir.Close(), l.root.Close()); err != nil {
		return errUnavailableStore
	}
	return nil
}

func syncDirectory(dir *os.File) error {
	err := dir.Sync()
	if err == nil || errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.ENOTSUP) {
		return nil
	}
	return errUnavailableStore
}
