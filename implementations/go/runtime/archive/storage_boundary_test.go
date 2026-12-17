package archive

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

func boundaryArchiveStorage(t *testing.T) (*os.Root, string) {
	t.Helper()
	path := t.TempDir()
	root, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := root.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	return root, path
}

func TestArchiveBoundaryStorageRejectsUnprotectedBytes(t *testing.T) {
	root, path := boundaryArchiveStorage(t)
	var err error
	if _, err = openArchiveDirectory(root, "absent", false); err == nil {
		t.Fatal("an absent archive directory supplied evidence")
	}
	if err = os.Mkdir(filepath.Join(path, "unprotected"), 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err = openArchiveDirectory(root, "unprotected", false); err == nil {
		t.Fatal("an unprotected directory was admitted")
	}
	for _, row := range []struct {
		name string
		data []byte
		mode os.FileMode
	}{
		{"wide-mode", []byte("valid"), 0o644},
		{"invalid-utf8", []byte{0xff}, 0o600},
	} {
		if err = os.WriteFile(filepath.Join(path, row.name), row.data, row.mode); err != nil {
			t.Fatal(err)
		}
		if _, err = readArchiveBytes(root, row.name); err == nil {
			t.Fatal("unprotected or malformed archive bytes were admitted")
		}
	}
	if _, err = readArchiveBytes(root, "absent"); err == nil {
		t.Fatal("an absent archive record supplied bytes")
	}
	if _, err = readArchiveBytes(root, "unprotected"); err == nil {
		t.Fatal("a directory supplied archive bytes")
	}
}

func TestArchiveBoundaryPublicationRetainsExactIdentity(t *testing.T) {
	root, _ := boundaryArchiveStorage(t)
	var err error
	if err = publishArchiveBytes(root, "record", []byte("first")); err != nil {
		t.Fatal(err)
	}
	if err = publishArchiveBytes(root, "record", []byte("first")); err != nil {
		t.Fatal("an exact retained record was not idempotent")
	}
	if err = publishArchiveBytes(root, "record", []byte("other")); err == nil {
		t.Fatal("different bytes replaced an existing archive identity")
	} else if category, ok := fault.CategoryOf(err); !ok || category != fault.Conflict {
		t.Fatal("an archive identity collision lost its conflict category")
	}
	data, err := readArchiveBytes(root, "record")
	if err != nil || string(data) != "first" {
		t.Fatal("an identity collision changed the retained bytes")
	}
}

func TestArchiveBoundaryClosedStorageCannotPublish(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = root.Close(); err != nil {
		t.Fatal(err)
	}
	for _, err = range []error{
		publishArchiveBytes(root, "record", []byte("closed")),
		syncArchiveDirectory(root),
	} {
		if err == nil {
			t.Fatal("closed archive storage acquired publication evidence")
		}
	}
	if _, err = openArchiveDirectory(root, "record", true); err == nil {
		t.Fatal("closed archive storage supplied a directory")
	}
}

func TestArchiveDistinguishesChangedEvidenceFromHostFailure(t *testing.T) {
	for _, row := range []struct {
		err      error
		retained bool
		want     fault.Category
	}{
		{syscall.EIO, true, fault.Operational}, {os.ErrNotExist, true, fault.EvidenceIntegrity},
		{syscall.ELOOP, true, fault.EvidenceIntegrity}, {os.ErrPermission, true, fault.EvidenceIntegrity},
		{os.ErrInvalid, true, fault.EvidenceIntegrity}, {os.ErrNotExist, false, fault.Operational},
	} {
		got := archiveFailure(row.err, row.retained)
		if category, _ := fault.CategoryOf(got); category != row.want {
			t.Fatalf("archive error category=%v, want %v", category, row.want)
		}
	}
}
