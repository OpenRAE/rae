package evidence

import (
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"os"
	"testing"
)

// assemblyVectors reads the gzip-compressed assembly vectors with a bounded
// expansion.
func assemblyVectors(t *testing.T) []byte {
	t.Helper()
	compressed, err := fs.ReadFile(os.DirFS("testdata"), "assembly-vectors.json.gz")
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
