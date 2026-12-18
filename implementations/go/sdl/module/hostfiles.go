package module

import (
	"errors"
	"io/fs"
	"os"
)

// hostFiles holds the file primitives that differ between host systems.
// openNoFollow refuses a link in the last path element. tryLock reports
// false when another descriptor holds the exclusive kernel lock.
type hostFiles struct {
	supported    bool
	openNoFollow func(root *os.Root, name string, flag int, mode fs.FileMode) (*os.File, error)
	tryLock      func(file *os.File) (bool, error)
}

// A supported host binds its primitives once, before callers run.
var host = unsupportedHost() //nolint:gochecknoglobals // A platform implementation is bound once during package initialization.

func unsupportedHost() hostFiles {
	return hostFiles{
		openNoFollow: func(*os.Root, string, int, fs.FileMode) (*os.File, error) { return nil, errors.ErrUnsupported },
		tryLock:      func(*os.File) (bool, error) { return false, errors.ErrUnsupported },
	}
}

// requireStorage refuses persistent storage before the first write on a host
// that has no primitives for it.
func requireStorage() error {
	if !host.supported {
		return operational(errors.ErrUnsupported)
	}
	return nil
}
