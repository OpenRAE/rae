package store

import (
	"os"

	"golang.org/x/sys/unix"
)

func init() { //nolint:gochecknoinits // Bind the Linux primitive once while other hosts retain a fail-closed implementation.
	host.copies = true
	host.renameExclusive = renameLinuxExclusive
}

func renameLinuxExclusive(directory *os.File, from, to string) error {
	descriptor := int(directory.Fd())
	return unix.Renameat2(descriptor, from, descriptor, to, unix.RENAME_NOREPLACE)
}
