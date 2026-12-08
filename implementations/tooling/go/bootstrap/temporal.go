package bootstrap

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"unicode/utf8"

	"github.com/OpenRAE/rae/implementations/tooling/go/archive"
	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

const (
	errTemporalLayout = refusal("Temporal CLI input has an invalid executable layout")
	temporalArtifact  = "temporal-cli-runtime-test"
	errUnpinned       = refusal("artifact lock does not pin an executable Temporal CLI test input")
)

func utf8Valid(data []byte) bool { return utf8.Valid(data) }

// InstallTemporal installs the reviewed Temporal CLI test executable from an
// explicit archive. It is a hosted integration-test input, not a product
// runtime dependency.
func InstallTemporal(root, archivePath, destination string) error {
	versions, err := governance.LockedVersions(root, temporalArtifact)
	if err != nil {
		return err
	}
	if len(versions) == 0 {
		return errUnpinned
	}
	selection, err := governance.SelectArtifact(root, governance.ArtifactRequest{ArtifactID: temporalArtifact, Version: versions[0], PlatformID: platformLinuxX8664, ProfileID: "public-linux-x86_64"})
	if err != nil {
		return err
	}
	raws, installed := selection.Raw(), selection.Installed()
	if len(installed) == 0 || len(raws) == 0 {
		return errUnpinned
	}
	raw, binary := raws[0], installed[0]
	data, matched, err := readInput(archivePath, raw.Size)
	if err != nil {
		return failure("Temporal CLI input could not be read")
	}
	sum := sha256.Sum256(data)
	if !matched || hex.EncodeToString(sum[:]) != raw.SHA256 {
		return refusal("Temporal CLI input does not match its reviewed identity")
	}
	content, err := temporalExecutable(data, binary.Size)
	if err != nil {
		return err
	}
	executableSum := sha256.Sum256(content)
	if int64(len(content)) != binary.Size || hex.EncodeToString(executableSum[:]) != binary.SHA256 {
		return refusal("Temporal CLI executable does not match its reviewed identity")
	}
	if err := publishExecutable(destination, content); err != nil {
		return failure("Temporal CLI executable could not be installed")
	}
	return nil
}

// readInput opens the explicit archive without blocking and reads it only
// when the opened descriptor is a regular file of the reviewed size. It
// reports false for another file type or size.
func readInput(name string, size int64) ([]byte, bool, error) {
	file, err := os.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0) // #nosec G304 -- The explicit archive that the caller names; its identity is checked before use.
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return nil, false, err
	}
	if !info.Mode().IsRegular() || info.Size() != size {
		return nil, false, nil
	}
	data, err := io.ReadAll(io.LimitReader(file, size+1))
	if err != nil {
		return nil, false, err
	}
	return data, int64(len(data)) == size, nil
}

// temporalExecutable returns the one regular member named temporal.
func temporalExecutable(data []byte, size int64) ([]byte, error) {
	stream := decompressed(data)
	reader := tar.NewReader(stream)
	var content []byte
	matches := 0
	budget := traversalBudget{limits: kitLimits}
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil || budget.admit(header) != nil {
			return nil, errTemporalLayout
		}
		if header.Name != "temporal" && header.Name != "./temporal" {
			continue
		}
		matches++
		if content, err = temporalMember(header, reader, size); err != nil {
			return nil, err
		}
	}
	if archive.DrainTrailer(stream) != nil || matches != 1 {
		return nil, errTemporalLayout
	}
	return content, nil
}

// temporalMember reads the one executable member of its reviewed size.
func temporalMember(header *tar.Header, reader io.Reader, size int64) ([]byte, error) {
	if header.Typeflag != tar.TypeReg || header.Size != size {
		return nil, errTemporalLayout
	}
	content, err := io.ReadAll(io.LimitReader(reader, size+1))
	if err != nil {
		return nil, errTemporalLayout
	}
	return content, nil
}

func decompressed(data []byte) io.Reader {
	buffered := bufio.NewReader(bytes.NewReader(data))
	if magic, err := buffered.Peek(2); err == nil && magic[0] == 0x1f && magic[1] == 0x8b {
		if reader, err := gzip.NewReader(buffered); err == nil {
			return reader
		}
	}
	return buffered
}

// publishExecutable writes a private executable through a durable temporary
// file and an atomic replace.
func publishExecutable(destination string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(destination), 0o750); err != nil {
		return err
	}
	output, err := os.CreateTemp(filepath.Dir(destination), "."+filepath.Base(destination)+"-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(output.Name()) }()
	_, writeErr := output.Write(content)
	syncErr := output.Sync()
	closeErr := output.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return err
	}
	if err := os.Chmod(output.Name(), 0o700); err != nil { // #nosec G302 -- A private executable needs the owner execute bit.
		return err
	}
	return os.Rename(output.Name(), destination)
}
