package archive

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

func TestUnsupportedHostRefusesTheArchiveBeforeWriting(t *testing.T) {
	supported := host
	host = unsupportedHost()
	t.Cleanup(func() { host = supported })
	directory := t.TempDir()
	archive, err := Open(filepath.Join(directory, "archive"), archiveCompilerReference{})
	if category, ok := fault.CategoryOf(err); archive != nil || !ok || category != fault.Operational {
		t.Fatalf("Open on an unsupported host = %v, %v", archive, err)
	}
	if _, err = os.Lstat(filepath.Join(directory, "archive")); !os.IsNotExist(err) {
		t.Fatalf("refused archive created its directory: %v", err)
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if err = publishArchiveBytes(root, "record.sdl", []byte("source")); err == nil {
		t.Fatal("unsupported host published archive bytes")
	}
	if _, err = host.openNoFollow(root, "record.sdl", os.O_RDONLY, 0); !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("unsupported open = %v", err)
	}
	if entries, err := os.ReadDir(directory); err != nil || len(entries) != 0 {
		t.Fatalf("refused archive left files: %v, %v", entries, err)
	}
}
