package acquire

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"syscall"
)

const hashChunk = 1024 * 1024

var errChanged = errors.New("input changed or is not a bounded regular file")

// openRegular opens a regular file without following a final link and checks
// that the opened inode is the one that lstat saw.
func openRegular(name string) (*os.File, os.FileInfo, error) {
	before, err := os.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, nil, errChanged
	}
	file, err := os.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0) // #nosec G304 -- The caller names the input; O_NOFOLLOW and the inode check admit only the regular file that lstat saw.
	if err != nil {
		return nil, nil, err
	}
	opened, err := file.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(before, opened) {
		_ = file.Close()
		return nil, nil, errChanged
	}
	return file, opened, nil
}

// unchanged reports whether name still names the opened inode.
func unchanged(name string, opened os.FileInfo) bool {
	after, err := os.Lstat(name)
	return err == nil && os.SameFile(opened, after) && after.Size() == opened.Size()
}

// readBounded reads a regular file of at most limit bytes from one opened inode.
func readBounded(name string, limit int64) ([]byte, error) {
	before, err := os.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() || before.Size() > limit {
		return nil, errChanged
	}
	file, opened, err := openRegular(name)
	if err != nil {
		return nil, err
	}
	payload, err := io.ReadAll(io.LimitReader(file, limit+1))
	_ = file.Close()
	if err != nil {
		return nil, err
	}
	if int64(len(payload)) > limit || int64(len(payload)) != opened.Size() || !unchanged(name, opened) {
		return nil, errChanged
	}
	return payload, nil
}

// copyBounded copies one opened source inode into the caller's existing
// destination while hashing it.
func copyBounded(source, destination string, request Request) (bool, error) {
	file, opened, err := openRegular(source)
	if err != nil {
		return false, err
	}
	defer func() { _ = file.Close() }()
	if opened.Size() != request.Size {
		return false, nil
	}
	output, err := os.OpenFile(destination, os.O_WRONLY|os.O_TRUNC|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0) // #nosec G304 -- The caller owns the existing private staging file; O_NOFOLLOW refuses a link.
	if err != nil {
		return false, err
	}
	digest := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(output, digest), io.LimitReader(file, request.Size+1))
	syncErr := output.Sync()
	closeErr := output.Close()
	if err := errors.Join(copyErr, syncErr, closeErr); err != nil {
		return false, err
	}
	return unchanged(source, opened) && written == request.Size && hex.EncodeToString(digest.Sum(nil)) == request.SHA256, nil
}

// fileMatches hashes one opened inode against the lock.
func fileMatches(name string, request Request) (bool, error) {
	file, opened, err := openRegular(name)
	if err != nil {
		return false, err
	}
	defer func() { _ = file.Close() }()
	if opened.Size() != request.Size {
		return false, nil
	}
	digest := sha256.New()
	total, err := io.CopyBuffer(digest, io.LimitReader(file, request.Size+1), make([]byte, hashChunk))
	if err != nil {
		return false, err
	}
	after, err := os.Lstat(name)
	if err != nil {
		return false, err
	}
	return os.SameFile(opened, after) && total == request.Size && hex.EncodeToString(digest.Sum(nil)) == request.SHA256, nil
}
