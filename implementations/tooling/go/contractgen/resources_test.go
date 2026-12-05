package contractgen

import (
	"archive/zip"
	"bytes"
	"encoding/hex"
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

func resourceFS() fstest.MapFS {
	files := fstest.MapFS{}
	for _, name := range authoringResources {
		files[name] = &fstest.MapFile{Data: []byte("content of " + name)}
	}
	return files
}

func TestResourcesArchiveTheAllowlist(t *testing.T) {
	output, err := Resources(resourceFS())
	if err != nil {
		t.Fatal(err)
	}
	var archive []byte
	for n := 0; ; n++ {
		piece, ok := output[fmt.Sprintf("%s%04d", resourceRoot, n)]
		if !ok {
			break
		}
		decoded, decodeErr := hex.DecodeString(strings.TrimSpace(string(piece)))
		if decodeErr != nil {
			t.Fatal(decodeErr)
		}
		archive = append(archive, decoded...)
	}
	reader, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatal(err)
	}
	if len(reader.File) != len(authoringResources) {
		t.Fatalf("archive has %d files, want %d", len(reader.File), len(authoringResources))
	}
	for i, file := range reader.File {
		if file.Name != authoringResources[i] {
			t.Errorf("archive file %d = %q, want %q", i, file.Name, authoringResources[i])
		}
	}
}

func TestResourcesRefuseMissingOrIrregularSources(t *testing.T) {
	missing := resourceFS()
	delete(missing, authoringResources[0])
	if _, err := Resources(missing); err == nil {
		t.Error("Resources(missing source) error = nil")
	}
	directory := resourceFS()
	directory[authoringResources[0]] = &fstest.MapFile{Mode: fs.ModeDir}
	if _, err := Resources(directory); err == nil {
		t.Error("Resources(directory source) error = nil")
	}
}
