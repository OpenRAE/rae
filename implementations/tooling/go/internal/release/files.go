package release

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

var digestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

const secretStoreComponent = ".secrets"

func safeName(name string) bool {
	return fs.ValidPath(name) && !strings.ContainsAny(name, "/\\\r\n\x00=") && name != gitMetadataName && name != secretStoreComponent && utf8.ValidString(name)
}

func openDirectory(name string) (*os.Root, error) {
	abs, err := filepath.Abs(name)
	if err != nil {
		return nil, refuse("release-path-unsafe")
	}
	current := string(filepath.Separator)
	for part := range strings.SplitSeq(strings.TrimPrefix(abs, current), string(filepath.Separator)) {
		if part == secretStoreComponent || part == gitMetadataName {
			return nil, refuse("release-path-unsafe")
		}
		current = filepath.Join(current, part)
		info, statErr := os.Lstat(current)
		if statErr != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, refuse("release-path-unsafe")
		}
	}
	root, err := os.OpenRoot(abs)
	if err != nil {
		return nil, refuse("release-path-unsafe")
	}
	return root, nil
}

func openRegular(root *os.Root, name string) (*os.File, error) {
	if !fs.ValidPath(name) || strings.Contains(name, "\\") {
		return nil, refuse("release-path-unsafe")
	}
	if err := checkFileParents(root, name); err != nil {
		return nil, err
	}
	before, err := root.Lstat(name)
	if err != nil || !before.Mode().IsRegular() {
		return nil, refuse("release-path-unsafe")
	}
	file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, refuse("release-path-unsafe")
	}
	opened, err := file.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(before, opened) {
		_ = file.Close()
		return nil, refuse("release-path-unsafe")
	}
	return file, nil
}

func checkFileParents(root *os.Root, name string) error {
	parts := strings.Split(name, "/")
	for i, part := range parts {
		if part == secretStoreComponent || part == gitMetadataName {
			return refuse("release-path-unsafe")
		}
		info, err := root.Lstat(strings.Join(parts[:i+1], "/"))
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return refuse("release-path-unsafe")
		}
		if i < len(parts)-1 && !info.IsDir() {
			return refuse("release-path-unsafe")
		}
	}
	return nil
}

func fileIdentity(root *os.Root, name string) (asset, error) {
	file, err := openRegular(root, name)
	if err != nil {
		return asset{}, err
	}
	defer func() { _ = file.Close() }()
	before, err := file.Stat()
	if err != nil || before.Size() > artifactLimit {
		return asset{}, refuse("release-input-oversized")
	}
	digest := sha256.New()
	size, err := io.Copy(digest, io.LimitReader(file, artifactLimit+1))
	if err != nil {
		return asset{}, refuse("release-input-unavailable")
	}
	after, err := root.Lstat(name)
	if err != nil || !os.SameFile(before, after) || after.Size() != size || size != before.Size() || size > artifactLimit {
		return asset{}, refuse("release-input-changed")
	}
	return asset{Filename: name, Size: size, SHA256: hex.EncodeToString(digest.Sum(nil))}, nil
}

func readDocument(root *os.Root, name, oversized, unparsable string) ([]byte, error) {
	file, err := openRegular(root, name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, evidenceLimit+1))
	if err != nil {
		return nil, refuse(unparsable)
	}
	if len(data) > evidenceLimit {
		return nil, refuse(oversized)
	}
	if !utf8.Valid(data) {
		return nil, refuse(unparsable)
	}
	if _, checkErr := ingress.Parse(data, ingress.Limits{MaxBytes: evidenceLimit, MaxDepth: 512}, ingress.Object); checkErr != nil {
		return nil, refuse(unparsable)
	}
	return data, nil
}

func decodeDocument(data []byte, value any) error {
	if checkErr := json.Unmarshal(data, value); checkErr != nil {
		return refuse("admission-index-unsupported")
	}
	return nil
}

func writeNewJSON(root *os.Root, name string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return writeNew(root, name, append(data, '\n'))
}

func writeNew(root *os.Root, name string, data []byte) error {
	if !safeName(name) {
		return refuse("release-path-unsafe")
	}
	file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return refuse("release-output-unavailable")
	}
	ok := false
	defer func() {
		_ = file.Close()
		if !ok {
			_ = root.Remove(name)
		}
	}()
	if _, checkErr := file.Write(data); checkErr != nil {
		return refuse("release-output-unavailable")
	}
	if checkErr := file.Sync(); checkErr != nil {
		return refuse("release-output-unavailable")
	}
	if checkErr := file.Close(); checkErr != nil {
		return refuse("release-output-unavailable")
	}
	ok = true
	return nil
}
