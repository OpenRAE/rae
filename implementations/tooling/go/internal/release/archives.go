package release

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"syscall"

	"github.com/OpenRAE/rae/implementations/tooling/go/archive"
)

func digestBytes(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }

func readRegularBytes(root *os.Root, name string, limit int) ([]byte, error) {
	file, err := openRegular(root, name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, int64(limit)+1))
	if err != nil {
		return nil, refuse("release-input-unavailable")
	}
	if len(data) > limit {
		return nil, refuse("release-input-oversized")
	}
	return data, nil
}

type extractionSink struct{ root *os.Root }

func (s extractionSink) Directory(name string) error { return s.root.MkdirAll(name, 0o700) }
func (s extractionSink) File(name string, content io.Reader, size int64) (string, error) {
	file, err := s.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()
	digest, err := archive.CopyExact(file, content, size)
	if err != nil {
		return "", err
	}
	if checkErr := file.Close(); checkErr != nil {
		return "", checkErr
	}
	return digest, nil
}
func (extractionSink) Symlink(string, string) error { return refuse("admission-archive-invalid") }

func extractArchive(ctx context.Context, data []byte, destination string) error {
	root, err := createOutput(destination)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	limits := archive.Ceiling
	limits.Bytes = artifactLimit
	entries, err := archive.Tree(ctx, archive.TarGz, bytes.NewReader(data), limits, extractionSink{root: root})
	if err != nil {
		return refuse("admission-archive-invalid")
	}
	for _, entry := range entries {
		if entry.Executable && entry.Kind == archive.Regular {
			if checkErr := root.Chmod(entry.Path, 0o700); checkErr != nil {
				return refuse("release-output-unavailable")
			}
		}
	}
	return nil
}

func packageExecutable(ctx context.Context, binary, sourceRoot string, profile releaseProfile, info *debug.BuildInfo) ([]byte, asset, error) {
	name := profile.Binary
	parent, err := openDirectory(filepath.Dir(binary))
	if err != nil {
		return nil, asset{}, err
	}
	defer func() { _ = parent.Close() }()
	bytesBinary, err := readRegularBytes(parent, name, artifactLimit)
	if err != nil {
		return nil, asset{}, err
	}
	root, err := openDirectory(sourceRoot)
	if err != nil {
		return nil, asset{}, err
	}
	defer func() { _ = root.Close() }()
	license, err := readRegularBytes(root, "LICENSE", evidenceLimit)
	if err != nil {
		return nil, asset{}, err
	}
	notices, err := readRegularBytes(root, "THIRD_PARTY_NOTICES.md", evidenceLimit)
	if err != nil {
		return nil, asset{}, err
	}
	notices, err = compiledNotices(ctx, filepath.Join(sourceRoot, profile.ModuleDir), info, notices)
	if err != nil {
		return nil, asset{}, err
	}
	var output bytes.Buffer
	gz := gzip.NewWriter(&output)
	tw := tar.NewWriter(gz)
	for _, entry := range []struct {
		name string
		data []byte
		mode int64
	}{{name, bytesBinary, 0o755}, {"LICENSE", license, 0o644}, {"THIRD_PARTY_NOTICES.md", notices, 0o644}} {
		if checkErr := tw.WriteHeader(&tar.Header{Name: entry.name, Mode: entry.mode, Size: int64(len(entry.data)), Typeflag: tar.TypeReg}); checkErr != nil {
			return nil, asset{}, checkErr
		}
		if _, checkErr := tw.Write(entry.data); checkErr != nil {
			return nil, asset{}, checkErr
		}
	}
	if checkErr := tw.Close(); checkErr != nil {
		return nil, asset{}, checkErr
	}
	if checkErr := gz.Close(); checkErr != nil {
		return nil, asset{}, checkErr
	}
	return output.Bytes(), asset{Filename: name, Size: int64(len(bytesBinary)), SHA256: digestBytes(bytesBinary)}, nil
}
