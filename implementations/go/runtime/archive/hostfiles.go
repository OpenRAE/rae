package archive

import (
	"errors"
	"io/fs"
	"os"
)

// hostFiles holds the file primitive that differs between host systems.
// openNoFollow refuses a link in the last path element.
type hostFiles struct {
	supported    bool
	openNoFollow func(directory *os.Root, name string, flag int, mode fs.FileMode) (*os.File, error)
}

// A supported host binds its primitive once, before callers run.
var host = unsupportedHost() //nolint:gochecknoglobals // A platform implementation is bound once during package initialization.

func unsupportedHost() hostFiles {
	return hostFiles{
		openNoFollow: func(*os.Root, string, int, fs.FileMode) (*os.File, error) { return nil, errors.ErrUnsupported },
	}
}
