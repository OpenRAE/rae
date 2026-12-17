package researchcapture

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

const (
	documentLimit = 2 << 20
	historyLimit  = 512 << 10
	receiptLimit  = 4096
	stageRoot     = ".cache/raes-sdl/research-captures"
)

type document = map[string]any

type evidenceStore struct {
	root            string
	repo            *os.Root
	family          family
	now             func() time.Time
	moduleFileLimit int64
}

func (s evidenceStore) moduleSourceLimit() int64 {
	// Crossing opts into a fixed compiled-module budget. Other commands keep
	// their original document-size limit; no input selects an arbitrary bound.
	if s.moduleFileLimit == 16<<20 {
		return 16 << 20
	}
	return documentLimit
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func safePath(name string) bool {
	if name == "" || !utf8.ValidString(name) || !filepath.IsLocal(name) || strings.ContainsAny(name, "\\\x00") {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if part == ".." || part == ".secrets" {
			return false
		}
	}
	return true
}

func (s evidenceStore) file(name string, limit int64, noLinks bool) ([]byte, error) {
	const unsafeArtifactPrefix = "missing or unsafe repository artifact "
	if !safePath(name) {
		return nil, refusal(unsafeArtifactPrefix + name)
	}
	flags := os.O_RDONLY | syscall.O_NONBLOCK
	if noLinks {
		flags |= syscall.O_NOFOLLOW
	}
	file, err := s.repo.OpenFile(name, flags, 0)
	if err != nil {
		return nil, refusal(unsafeArtifactPrefix + name)
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, refusal(unsafeArtifactPrefix + name)
	}
	if info.Size() > limit {
		return nil, refusal("repository artifact exceeds byte limit")
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, refusal("repository artifact exceeds byte limit")
	}
	return data, nil
}

func decodeDocument(data []byte, limit int) (document, error) {
	if !utf8.Valid(data) {
		return nil, refusal("repository artifact is not valid UTF-8")
	}
	value, err := ingress.Parse(data, ingress.Limits{MaxBytes: limit}, ingress.Object)
	if err != nil {
		return nil, refusal("repository artifact is not a bounded JSON object: " + err.Error())
	}
	return object(value), nil
}

func (s evidenceStore) json(name string, limit int) (document, []byte, error) {
	data, err := s.file(name, int64(limit), false)
	if err != nil {
		return nil, nil, err
	}
	doc, err := decodeDocument(data, limit)
	return doc, data, err
}

func canonical(value any, pretty bool) ([]byte, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	compact, err := canonjson.Sorted(data, true)
	if err != nil || !pretty {
		return compact, err
	}
	var result bytes.Buffer
	if err := json.Indent(&result, compact, "", "  "); err != nil {
		return nil, err
	}
	return append(result.Bytes(), '\n'), nil
}

func object(value any) document {
	doc, _ := value.(document)
	return doc
}

func values(value any) []any {
	list, _ := value.([]any)
	return list
}

func text(value any) string {
	str, _ := value.(string)
	return str
}

func hasKeys(doc document, keys ...string) bool {
	if len(doc) != len(keys) {
		return false
	}
	for _, key := range keys {
		if _, ok := doc[key]; !ok {
			return false
		}
	}
	return true
}

func (s evidenceStore) entries(name string, optional bool) ([]fs.DirEntry, error) {
	if !safePath(name) {
		return nil, refusal("unsafe evidence directory")
	}
	entries, err := fs.ReadDir(s.repo.FS(), name)
	if optional && errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, refusal("unsafe or missing evidence directory")
	}
	return entries, nil
}

func (s evidenceStore) ensureDir(name string) error {
	if !safePath(name) || name == "." {
		return refusal("unsafe destination directory")
	}
	for end := range len(name) + 1 {
		if end < len(name) && name[end] != '/' {
			continue
		}
		dir := name[:end]
		if err := s.repo.Mkdir(dir, 0o700); err == nil {
			if syncErr := s.syncDir(path.Dir(dir)); syncErr != nil {
				return syncErr
			}
		} else if !errors.Is(err, fs.ErrExist) {
			return err
		}
		info, err := s.repo.Lstat(dir)
		if err != nil || !info.IsDir() {
			return refusal("unsafe destination directory")
		}
	}
	return nil
}

func (s evidenceStore) syncDir(name string) error {
	dir, err := s.repo.Open(name)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	return dir.Sync()
}

func (s evidenceStore) familyLock(ctx context.Context) (func(), error) {
	if err := s.ensureDir(stageRoot); err != nil {
		return nil, err
	}
	private, err := s.repo.Lstat(stageRoot)
	if err != nil || !ownedPrivate(private, true) {
		return nil, refusal("unsafe capture staging directory")
	}
	name := stageRoot + "/" + s.family.name + ".lock"
	lock, err := s.repo.OpenFile(name, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0o600)
	if err != nil {
		return nil, refusal("unsafe capture writer lock")
	}
	info, err := lock.Stat()
	if err != nil || !ownedPrivate(info, false) {
		_ = lock.Close()
		return nil, refusal("unsafe capture writer lock")
	}
	if err := waitLock(ctx, lock); err != nil {
		_ = lock.Close()
		return nil, err
	}
	return func() { _ = lock.Close() }, nil
}

func ownedPrivate(info fs.FileInfo, directory bool) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == os.Geteuid() && info.Mode().Perm()&0o077 == 0 &&
		(directory && info.IsDir() || !directory && info.Mode().IsRegular() && stat.Nlink == 1)
}

func waitLock(ctx context.Context, file *os.File) error {
	bounded, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	poll := time.NewTicker(25 * time.Millisecond)
	defer poll.Stop()
	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			return refusal("capture writer lock failed")
		}
		select {
		case <-poll.C:
		case <-bounded.Done():
			return refusal("capture writer lock timed out or was cancelled")
		}
	}
}

func (s evidenceStore) stage() (string, error) {
	temporary, err := os.MkdirTemp(filepath.Join(s.root, stageRoot), "stage-")
	if err != nil {
		return "", err
	}
	return path.Join(stageRoot, filepath.Base(temporary)), nil
}

func (s evidenceStore) createSized(name string, content []byte) error {
	file, err := s.repo.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(content)
	return errors.Join(writeErr, file.Sync(), file.Close())
}

func (s evidenceStore) exclusiveReceipt(name string, data []byte) error {
	if err := s.ensureDir(path.Dir(name)); err != nil {
		return err
	}
	stage, err := s.stage()
	if err != nil {
		return err
	}
	defer func() { _ = s.repo.RemoveAll(stage) }()
	temporary := path.Join(stage, "receipt.json")
	if err := s.createSized(temporary, data); err != nil {
		return err
	}
	if err := s.repo.Link(temporary, name); err != nil {
		return err
	}
	return s.syncDir(path.Dir(name))
}

func sortedPaths[T any](files map[string]T) []string {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
