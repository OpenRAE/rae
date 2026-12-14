package conformance

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"syscall"
	"unicode/utf8"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

func (a *probeArchive) directoryFor(run string, create bool) (*os.Root, error) {
	parent := a.root
	owned := false
	for _, name := range []string{"runs", run, "attestations"} {
		child, err := openArchiveDirectory(parent, name, create)
		if owned {
			closeErr := parent.Close()
			if closeErr != nil && err == nil {
				err = archiveFailure(closeErr, !create)
			}
		}
		if err != nil {
			if child != nil {
				_ = child.Close()
			}
			return nil, err
		}
		parent = child
		owned = true
	}
	return parent, nil
}
func openArchiveDirectory(parent *os.Root, name string, create bool) (*os.Root, error) {
	if create {
		if err := parent.Mkdir(name, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, archiveFailure(err, false)
		}
	}
	before, err := parent.Lstat(name)
	if err != nil {
		return nil, archiveFailure(err, true)
	}
	if !before.IsDir() || before.Mode().Perm() != 0o700 {
		return nil, archiveFailure(os.ErrInvalid, true)
	}
	child, err := parent.OpenRoot(name)
	if err != nil {
		return nil, archiveFailure(err, true)
	}
	actual, statErr := child.Stat(".")
	after, entryErr := parent.Lstat(name)
	if statErr != nil || entryErr != nil || !after.IsDir() || !os.SameFile(before, actual) || !os.SameFile(after, actual) {
		return nil, errors.Join(archiveFailure(os.ErrInvalid, true), archiveFailure(child.Close(), true))
	}
	return child, nil
}
func readArchiveBytes(directory *os.Root, name string) (data []byte, err error) {
	file, err := directory.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, archiveFailure(err, true)
	}
	defer func() { err = errors.Join(err, archiveFailure(file.Close(), true)) }()
	info, err := file.Stat()
	if err != nil {
		return nil, archiveFailure(err, true)
	}
	maximum := sdl.DefaultLimits().MaxInputBytes
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 || info.Size() > maximum {
		return nil, archiveFailure(os.ErrInvalid, true)
	}
	data, err = io.ReadAll(io.LimitReader(file, maximum+1))
	if err != nil {
		return nil, archiveFailure(err, true)
	}
	if int64(len(data)) > maximum || !utf8.Valid(data) {
		return nil, archiveFailure(os.ErrInvalid, true)
	}
	return data, nil
}
func publishArchiveBytes(directory *os.Root, name string, data []byte) (err error) {
	temporary := ".attestation-" + nonce() + ".tmp"
	file, err := directory.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return archiveFailure(err, false)
	}
	defer func() { err = errors.Join(err, archiveFailure(directory.Remove(temporary), false)) }()
	written, writeErr := file.Write(data)
	syncErr := file.Sync()
	closeErr := file.Close()
	if writeErr != nil || syncErr != nil || closeErr != nil || written != len(data) {
		return archiveFailure(os.ErrInvalid, false)
	}
	if err = directory.Link(temporary, name); err != nil && !errors.Is(err, fs.ErrExist) {
		return archiveFailure(err, false)
	}
	if err = syncArchiveDirectory(directory); err != nil {
		return err
	}
	retained, err := readArchiveBytes(directory, name)
	if err != nil {
		return err
	}
	if !bytes.Equal(retained, data) {
		return fault.New(fault.Conflict, "conformance-archive-identity-conflict", nil)
	}
	return nil
}
func syncArchiveDirectory(directory *os.Root) (err error) {
	file, err := directory.OpenFile(".", os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return archiveFailure(err, false)
	}
	defer func() { err = errors.Join(err, archiveFailure(file.Close(), false)) }()
	return archiveFailure(file.Sync(), false)
}
