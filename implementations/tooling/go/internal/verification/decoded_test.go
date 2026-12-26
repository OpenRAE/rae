package verification

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

func gzipped(t *testing.T, text string) []byte {
	t.Helper()
	var out bytes.Buffer
	stream := gzip.NewWriter(&out)
	if _, err := stream.Write([]byte(text)); err != nil {
		t.Fatal(err)
	}
	if err := stream.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestDecodedFixturesGiveEachTextToTheScanner(t *testing.T) {
	whole, split := gzipped(t, "whole text"), gzipped(t, "split text")
	files := fstest.MapFS{
		"module/testdata/inputs/a":   {Data: whole},
		"module/testdata/inputs/b":   {Data: []byte(`{"parts":2}`)},
		"module/testdata/inputs/c":   {Data: []byte(`{"name":"plain"}`)},
		"module/testdata/pieces/b/0": {Data: append([]byte{0}, split[:9]...)},
		"module/testdata/pieces/b/1": {Data: append([]byte{0}, split[9:]...)},
		"module/code.go":             {Data: []byte("package module\n")},
		"module/empty":               {},
	}
	target := t.TempDir()
	count, err := decodeFixtures(t.Context(), files, "module", target)
	if err != nil || count != 2 {
		t.Fatalf("decoded %d fixtures: %v", count, err)
	}
	texts := map[string]bool{}
	entries, err := os.ReadDir(target)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		text, err := os.ReadFile(filepath.Join(target, entry.Name())) // #nosec G304 -- A file of the private test directory.
		if err != nil {
			t.Fatal(err)
		}
		texts[string(text)] = true
	}
	if len(texts) != 2 || !texts["whole text"] || !texts["split text"] {
		t.Fatalf("decoded texts = %v", texts)
	}
	for name, data := range map[string][]byte{
		"module/testdata/inputs/a":   whole[:len(whole)-4],
		"module/testdata/inputs/b":   []byte(`{"parts":3}`),
		"module/testdata/inputs/c":   []byte(`{"parts":-1}`),
		"module/testdata/pieces/b/1": split[9:],
	} {
		original := files[name]
		files[name] = &fstest.MapFile{Data: data}
		if _, err := decodeFixtures(t.Context(), files, "module", t.TempDir()); err == nil {
			t.Errorf("damaged fixture %s was admitted", name)
		}
		files[name] = original
	}
}
