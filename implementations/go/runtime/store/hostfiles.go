package store

import (
	"errors"
	"io/fs"
	"os"
)

// hostFiles holds the file primitives that differ between host systems.
type hostFiles struct {
	// supported permits the SQLite store. copies permits backup and restore.
	supported, copies bool

	openNoFollow func(root *os.Root, name string, flag int, mode fs.FileMode) (*os.File, error)
	// tryLock reports false when another descriptor holds the exclusive kernel lock.
	tryLock func(file *os.File) (bool, error)
	// owned reports whether the effective user owns the file.
	owned      func(info fs.FileInfo) bool
	singleLink func(info fs.FileInfo) bool
	// renameExclusive never replaces an existing destination.
	renameExclusive func(directory *os.File, from, to string) error
}

// A supported host binds its primitives once, before callers run.
var host = unsupportedHost() //nolint:gochecknoglobals // A platform implementation is bound once during package initialization.

func unsupportedHost() hostFiles {
	return hostFiles{
		openNoFollow:    func(*os.Root, string, int, fs.FileMode) (*os.File, error) { return nil, errors.ErrUnsupported },
		tryLock:         func(*os.File) (bool, error) { return false, errors.ErrUnsupported },
		owned:           func(fs.FileInfo) bool { return false },
		singleLink:      func(fs.FileInfo) bool { return false },
		renameExclusive: func(*os.File, string, string) error { return errors.ErrUnsupported },
	}
}
