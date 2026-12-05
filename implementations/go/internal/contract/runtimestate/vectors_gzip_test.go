package runtimestate

import (
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"testing"
)

// gunzipFile reads one gzip-compressed vector file with a bounded expansion.
func gunzipFile(t *testing.T, fsys fs.FS, name string) []byte {
	t.Helper()
	compressed, err := fs.ReadFile(fsys, name)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := reader.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	raw, err := io.ReadAll(io.LimitReader(reader, 64<<20+1))
	if err != nil || len(raw) > 64<<20 {
		t.Fatal("bounded vector read", err)
	}
	return raw
}
