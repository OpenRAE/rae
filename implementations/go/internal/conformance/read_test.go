package conformance

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
)

// A bounded read keeps one byte past its limit and digests the whole file.
func TestReadBoundedKeepsTheLimitAndDigestsEveryByte(t *testing.T) {
	content := strings.Repeat("a", 100)
	files := fstest.MapFS{"big.json": file(content), "dir": dir()}
	for _, limit := range []int{10, 99, 100, 200} {
		data, sum, err := readBounded(files, "big.json", limit)
		if err != nil {
			t.Fatal(err)
		}
		if len(data) != min(limit+1, len(content)) || sum != digest.SHA256([]byte(content)) {
			t.Errorf("limit %d: kept %d bytes, digest %s", limit, len(data), sum)
		}
	}
	for _, name := range []string{"absent.json", "dir"} {
		if _, _, err := readBounded(files, name, 10); err == nil {
			t.Errorf("readBounded(%q) read a missing file or a directory", name)
		}
	}
}
