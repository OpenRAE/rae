//go:build linux || darwin

package store

import (
	"errors"
	"io/fs"
	"os"
	"syscall"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func init() { //nolint:gochecknoinits // Bind the Unix primitives once while other hosts retain a fail-closed implementation.
	host.supported = true
	host.openNoFollow = openUnixNoFollow
	host.tryLock = tryUnixLock
	host.owned = ownedUnixFile
	host.singleLink = singleUnixLink
}

func openUnixNoFollow(root *os.Root, name string, flag int, mode fs.FileMode) (*os.File, error) {
	return root.OpenFile(name, flag|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, mode)
}

func tryUnixLock(file *os.File) error {
	err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
		return provider.ErrConflict
	}
	if err != nil {
		return errUnavailableStore
	}
	return nil
}

func ownedUnixFile(info fs.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int64(stat.Uid) == int64(os.Geteuid())
}

func singleUnixLink(info fs.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Nlink == 1
}
