package module

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"maps"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
)

func TestPublishedBundleMatchesPythonByteProfile(t *testing.T) {
	fixture := readModuleReference(t)

	actual, err := buildBundle(map[string][]byte{fixture.Root: fixture.Source}, defaultResourceLimits())
	if err != nil {
		t.Fatal(err)
	}
	requireSameTar(t, actual, fixture.Artifact.Bundle)
}

func TestPublisherPathAndWindowByteProfiles(t *testing.T) {
	raw, err := readCompressedFixture("testdata/python-bundles.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name   string            `json:"name"`
			Files  map[string][]byte `json:"files"`
			Bundle []byte            `json:"bundle"`
		} `json:"cases"`
	}
	if err = json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	for _, row := range fixture.Cases {
		t.Run(row.Name, func(t *testing.T) {
			bundle, err := buildBundle(row.Files, defaultResourceLimits())
			if err != nil {
				t.Fatal(err)
			}
			requireSameTar(t, bundle, row.Bundle)
			root := slices.Min(slices.Collect(maps.Keys(row.Files)))
			if _, err = inspectArchive(row.Bundle, digest.SHA256(row.Bundle), root, defaultResourceLimits()); err != nil {
				t.Fatal("Python bundle was refused", err)
			}
		})
	}
}

func TestPublisherBoundsCompressedBytes(t *testing.T) {
	raw := []byte("bounded publisher input")
	complete, err := publisherGzip(raw, defaultResourceLimits().bundleBytes)
	if err != nil {
		t.Fatal(err)
	}
	size := int64(len(complete))
	if exact, err := publisherGzip(raw, size); err != nil || !bytes.Equal(exact, complete) {
		t.Fatal("publisher refused a bundle at the exact limit", err)
	}
	if result, err := publisherGzip(raw, size-1); result != nil || err == nil {
		t.Fatal("publisher exceeded the compressed limit")
	}
}

// requireSameTar compares uncompressed bytes. The compressed bytes can differ.
func requireSameTar(t *testing.T, actual, expected []byte) {
	t.Helper()
	got, want := expandBundle(t, actual), expandBundle(t, expected)
	if bytes.Equal(got, want) {
		return
	}
	for index := range min(len(got), len(want)) {
		if got[index] != want[index] {
			t.Fatalf("tar byte profile differs at %d: %d / %d", index, got[index], want[index])
		}
	}
	t.Fatalf("tar lengths differ: %d / %d", len(got), len(want))
}

func expandBundle(t *testing.T, raw []byte) []byte {
	t.Helper()
	reader, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()
	value, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return value
}
