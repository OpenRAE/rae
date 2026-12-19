package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func useHost(t *testing.T, replacement hostFiles) {
	t.Helper()
	supported := host
	host = replacement
	t.Cleanup(func() { host = supported })
}

func TestUnsupportedHostRefusesTheSQLiteStoreBeforeWriting(t *testing.T) {
	dir := openTestCopyDirectory(t)
	useHost(t, unsupportedHost())
	path := filepath.Join(dir.path, "ledger")
	store, err := NewSQLite(path)
	expectStoreError(t, err, nil)
	_, err = store.Acquire(t.Context(), "target:stub")
	expectStoreError(t, err, errUnavailableStore)
	_, err = os.Lstat(path)
	expectStoreError(t, err, fs.ErrNotExist)
	expectStoreError(t, host.tryLock(dir.dir), errUnavailableStore)
	info, err := dir.root.Stat(".")
	expectStoreError(t, err, nil)
	if safeDirectory(info) || safeFile(info) || host.singleLink(info) {
		t.Fatal("unsupported host accepted file ownership")
	}
	_, err = host.openNoFollow(dir.root, "ledger", os.O_RDONLY, 0)
	expectStoreError(t, err, errors.ErrUnsupported)
	expectStoreError(t, host.renameExclusive(dir.dir, "from", "to"), errors.ErrUnsupported)
	memory := NewMemory()
	if memory == nil {
		t.Fatal("the memory store needs host file primitives")
	}
}

func TestHostWithoutExclusiveRenameRefusesCopiesBeforeWriting(t *testing.T) {
	dir := openTestCopyDirectory(t)
	store := filepath.Join(dir.path, "ledger")
	seedCut(t, store, 1)
	image := filepath.Join(dir.path, "image.sqlite3")
	maintenance(t, 0, "backup", store, image)
	limited := host
	limited.copies = false
	limited.renameExclusive = unsupportedHost().renameExclusive
	useHost(t, limited)
	maintenance(t, 0, checkVerb, store)
	maintenance(t, 1, "backup", store, filepath.Join(dir.path, "copies", "backup.sqlite3"))
	maintenance(t, 1, restoreVerb, image, filepath.Join(dir.path, "restored"))
	for _, name := range []string{"copies", "restored"} {
		_, err := dir.root.Lstat(name)
		expectStoreError(t, err, fs.ErrNotExist)
	}
	expectStoreError(t, dir.root.WriteFile("stage", []byte("new"), privateFile), nil)
	published, err := dir.publish("stage", "published", nil)
	if published {
		t.Fatal("host without an exclusive rename published a copy")
	}
	expectStoreError(t, err, errUnavailableStore)
}
