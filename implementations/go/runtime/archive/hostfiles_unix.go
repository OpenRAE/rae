//go:build linux || darwin

package archive

import (
	"io/fs"
	"os"
	"syscall"
)

func init() { //nolint:gochecknoinits // Bind the Unix primitive once while other hosts retain a fail-closed implementation.
	host = hostFiles{supported: true, openNoFollow: openUnixNoFollow}
}

func openUnixNoFollow(directory *os.Root, name string, flag int, mode fs.FileMode) (*os.File, error) {
	return directory.OpenFile(name, flag|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, mode)
}
