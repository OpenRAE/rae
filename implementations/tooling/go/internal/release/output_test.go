package release

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNativeOutputCleanupKeepsItsReservedParent(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	parent := filepath.Join(root, "parent")
	if checkErr := os.Mkdir(parent, 0o700); checkErr != nil {
		t.Fatal(checkErr)
	}
	output, err := reserveOutput(filepath.Join(parent, "dist"))
	if err != nil {
		t.Fatal(err)
	}
	defer output.close()
	writeFixture(t, filepath.Join(parent, "dist", "partial"), []byte("partial"))
	writeFixture(t, filepath.Join(outside, "dist", "original"), []byte("keep"))
	if checkErr := os.Rename(parent, filepath.Join(root, "moved")); checkErr != nil {
		t.Fatal(checkErr)
	}
	if checkErr := os.Symlink(outside, parent); checkErr != nil {
		t.Fatal(checkErr)
	}
	if checkErr := output.discard(); checkErr != nil {
		t.Fatal(checkErr)
	}
	data, err := os.ReadFile(filepath.Join(outside, "dist", "original")) // #nosec G304 -- Test-owned sentinel in t.TempDir, never an operator path.
	if err != nil || string(data) != "keep" {
		t.Errorf("outside sentinel=%q, %v", data, err)
	}
	if _, checkErr := os.Lstat(filepath.Join(root, "moved", "dist")); !os.IsNotExist(checkErr) {
		t.Errorf("reserved output remains: %v", checkErr)
	}
}
