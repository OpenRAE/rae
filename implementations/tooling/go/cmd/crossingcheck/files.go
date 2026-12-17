package main

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

func digest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}
func jsonDigest(v any) (string, error) {
	raw, err := encoded(v)
	if err != nil {
		return "", err
	}
	return digest(raw[:len(raw)-1]), nil
}

// Every component is opened beneath its already admitted parent. Unlike a
// rooted path alone, this rejects internal links and directory replacement.
func readFile(root *os.Root, name string, limit int) ([]byte, error) {
	if !fs.ValidPath(name) || len(name) > 256 || strings.ContainsAny(name, "\\\x00") {
		return nil, invalid(termUnsafeModelArtifactPath)
	}
	parts := strings.Split(name, "/")
	current := root
	var owned *os.Root
	defer func() {
		if owned != nil {
			_ = owned.Close()
		}
	}()
	for _, part := range parts[:len(parts)-1] {
		next, err := openDirectory(current, part)
		if err != nil {
			return nil, err
		}
		if owned != nil {
			_ = owned.Close()
		}
		owned, current = next, next
	}
	return readLeaf(current, parts[len(parts)-1], limit)
}
func readLeaf(current *os.Root, leaf string, limit int) ([]byte, error) {
	before, err := current.Lstat(leaf)
	if err != nil || !before.Mode().IsRegular() || before.Size() > int64(limit) {
		return nil, invalid("invalid model artifact file")
	}
	file, err := current.OpenFile(leaf, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, invalid("model artifact is unavailable or unsafe")
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(before, info) || info.Size() > int64(limit) {
		return nil, invalid("invalid model artifact file")
	}
	raw, err := io.ReadAll(io.LimitReader(file, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > limit {
		return nil, invalid("model artifact exceeds byte limit")
	}
	after, err := current.Lstat(leaf)
	if err != nil || !after.Mode().IsRegular() || !os.SameFile(info, after) || after.Size() != int64(len(raw)) {
		return nil, invalid("model artifact changed during read")
	}
	return raw, nil
}
func decodeObject(raw []byte, limit int) (map[string]any, error) {
	v, err := ingress.Parse(raw, ingress.Limits{MaxBytes: limit, MaxDepth: 32}, ingress.Object)
	if err != nil {
		return nil, invalid("invalid crossing JSON")
	}
	doc, ok := v.(map[string]any)
	if !ok {
		return nil, invalid("invalid crossing JSON")
	}
	return doc, nil
}
func boundedBundle(files map[string][]byte, perFile, totalLimit int) error {
	total := 0
	for name, raw := range files {
		if !fs.ValidPath(name) || path.Base(name) != name || len(raw) > perFile {
			return invalid("invalid crossing inventory")
		}
		total += len(raw)
		if total > totalLimit {
			return invalid("invalid crossing inventory")
		}
	}
	return nil
}
func writeBundle(root *os.Root, files map[string][]byte) error {
	for name, raw := range files {
		if !fs.ValidPath(name) || path.Base(name) != name {
			return invalid("unsafe model output")
		}
		f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = f.Write(raw)
		closeErr := f.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

func openDirectory(current *os.Root, part string) (*os.Root, error) {
	if part == ".secrets" {
		return nil, invalid(termUnsafeModelArtifactPath)
	}
	info, err := current.Lstat(part)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, invalid(termUnsafeModelArtifactPath)
	}
	next, err := current.OpenRoot(part)
	if err != nil {
		return nil, invalid(termUnsafeModelArtifactPath)
	}
	opened, err := next.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		_ = next.Close()
		return nil, invalid(termUnsafeModelArtifactPath)
	}
	return next, nil
}

func openRoot(name string) (*os.Root, error) {
	absolute, err := filepath.Abs(name)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot("/")
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return openDirectoryPath(root, strings.TrimPrefix(filepath.ToSlash(absolute), "/"))
}
func openDirectoryPath(root *os.Root, name string) (*os.Root, error) {
	current, err := root.OpenRoot(".")
	if err != nil {
		return nil, err
	}
	for part := range strings.SplitSeq(name, "/") {
		if part == "" {
			continue
		}
		next, openErr := openDirectory(current, part)
		_ = current.Close()
		if openErr != nil {
			return nil, openErr
		}
		current = next
	}
	return current, nil
}
