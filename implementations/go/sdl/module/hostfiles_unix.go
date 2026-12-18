//go:build linux || darwin

package module

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

func init() { //nolint:gochecknoinits // Bind the Unix primitives once while other hosts retain a fail-closed implementation.
	host = hostFiles{supported: true, openNoFollow: openUnixNoFollow, tryLock: tryUnixLock}
}

func openUnixNoFollow(root *os.Root, name string, flag int, mode fs.FileMode) (*os.File, error) {
	return root.OpenFile(name, flag|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, mode)
}

func tryUnixLock(file *os.File) (bool, error) {
	err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
		return false, nil
	}
	return err == nil, err
}
