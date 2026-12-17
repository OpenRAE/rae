package researchcapture

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/mod/sumdb/dirhash"
)

func TestModuleArchiveAuthenticatesAClosureFromALargeModule(t *testing.T) {
	root := t.TempDir()
	store := openRetainedStore(t, root, testFormalFamily)
	const name = "example.org/large"
	const version = "v1.0.0"
	checksum, entries := largeModuleArchive(t, root, name, version)
	archive, err := store.openModuleArchive(name+"@"+version, name, version, checksum)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = archive.reader.Close() })
	if err = archive.check("input.go", []byte(entries["input.go"])); err != nil {
		t.Fatal(err)
	}
	if err = archive.check("input.go", []byte("changed")); err == nil {
		t.Fatal("cache tampering admitted")
	}
	if err = archive.check("foreign.go", nil); err == nil {
		t.Fatal("unpublished module source admitted")
	}
	if _, err = store.openModuleArchive(name+"@"+version, name, version, "h1:"+strings.Repeat("A", 43)+"="); err == nil {
		t.Fatal("wrong archive checksum admitted")
	}
}

func largeModuleArchive(t *testing.T, root, name, version string) (string, map[string]string) {
	t.Helper()
	archivePath := filepath.Join(root, "cache/download/example.org/large/@v/v1.0.0.zip")
	if err := os.MkdirAll(filepath.Dir(archivePath), 0o700); err != nil {
		t.Fatal(err)
	}
	// #nosec G304 -- The archive is a fixed fixture under t.TempDir().
	file, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	entries := map[string]string{"go.mod": "module example.org/large\n", "input.go": "package large\n"}
	for i := range sourceCount {
		entries[fmt.Sprintf("testdata/%05d.txt", i)] = "reference\n"
	}
	entries["generated.go"] = strings.Repeat("// generated source\n", 200000)
	for relative, text := range entries {
		entry, createErr := writer.Create(name + "@" + version + "/" + relative)
		if createErr != nil {
			t.Fatal(createErr)
		}
		if _, err = entry.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err = file.Close(); err != nil {
		t.Fatal(err)
	}
	checksum, err := dirhash.HashZip(archivePath, dirhash.Hash1)
	if err != nil {
		t.Fatal(err)
	}

	return checksum, entries
}
