package researchcapture

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

func TestCaptureDocumentByteLimit(t *testing.T) {
	t.Parallel()

	const template = testFormalFolder + "/" + testFormalBundle
	const prepared = "prepared-snapshot.json"
	root, name := newCaptureTestRoot(t, testFormalFamily)
	manifest := readCaptureObject(t, root, template)
	snapshot := paddedCaptureJSON(t, root, text(manifest["snapshot_path"]), 2<<20)
	record := []string{"record", name, "--template", template, "--snapshot", prepared, "--analysis", text(manifest["analysis_path"])}
	writeCaptureFile(t, root, prepared, snapshot)
	captureSuccess(t, root, record...)
	writeCaptureFile(t, root, prepared, append(snapshot, ' '))
	if got := captureRefused(t, root, record...); got != "repository artifact exceeds byte limit" {
		t.Fatalf("oversized snapshot refused for the wrong reason: %q", got)
	}
}

func TestCaptureInventoryByteLimits(t *testing.T) {
	t.Parallel()

	for _, spec := range []struct {
		name, file string
		size       int
		want       refusal
	}{
		{"history", testFormalFolder + "/published-history.json", 512 << 10, "published research history pin is invalid"},
		{"receipt", testFormalFolder + "/capture-records/" + testFormalRecord + ".json", 4096, "repository artifact exceeds byte limit"},
	} {
		t.Run(spec.name, func(t *testing.T) {
			root, name := newCaptureTestRoot(t, testFormalFamily)
			family, _ := evidenceFamily(name)
			store := newCaptureLimitStore(t, root)
			store.family = family
			data := paddedCaptureJSON(t, root, spec.file, spec.size)
			for _, input := range []struct {
				data []byte
				want error
			}{{data, nil}, {append(data, ' '), spec.want}} {
				writeCaptureFile(t, root, spec.file, input.data)
				if spec.name == "history" {
					// Bind the synthetic history so a bad digest cannot mask a size regression.
					store.family.history = testFileDigest(input.data)
				}
				if _, err := store.inventory(t.Context(), verifyCommand); !errors.Is(err, input.want) {
					t.Fatalf("inventory at %d bytes returned %v; want %v", len(input.data), err, input.want)
				}
			}
		})
	}
}

func paddedCaptureJSON(t *testing.T, root, name string, size int) []byte {
	t.Helper()
	data := readCaptureFile(t, root, name)
	if len(data) > size {
		t.Fatalf("fixture %q is already over %d bytes", name, size)
	}
	return append(data, bytes.Repeat([]byte{' '}, size-len(data))...)
}

const (
	fixtureSourceCount = 10000
	fixtureLargeFiles  = 64
	fixtureSourceBytes = 2 << 20
)

func TestCapturePythonSourceLimits(t *testing.T) {
	t.Parallel()

	store := newCaptureLimitStore(t, t.TempDir())
	names := writeSourceLimitFixture(t, store.root, pythonPackages, ".py")
	writeCaptureFile(t, store.root, "implementations/python/pyproject.toml", nil)
	writeCaptureFile(t, store.root, "implementations/python/uv.lock", nil)
	if _, err := store.pythonSourceDigest(); err != nil {
		t.Fatalf("Python source at the file-count and byte limits was refused: %v", err)
	}
	writeCaptureFile(t, store.root, names[len(names)-1], []byte("x"))
	if _, err := store.pythonSourceDigest(); !errors.Is(err, refusal("implementation source budget exceeded")) {
		t.Fatalf("Python source one byte over the limit returned %v", err)
	}
	writeCaptureFile(t, store.root, fixtureSourcePath(pythonPackages, ".py", len(names)), nil)
	if _, err := store.pythonSourceDigest(); !errors.Is(err, refusal("reference implementation file count is invalid")) {
		t.Fatalf("Python source one file over the limit returned %v", err)
	}
}

func TestCaptureGoSourceLimits(t *testing.T) {
	t.Parallel()

	const folder = "implementations/go"
	store := newCaptureLimitStore(t, t.TempDir())
	names := writeSourceLimitFixture(t, store.root, folder, ".go")
	revision := strings.Repeat("a", 40)
	large, empty := testFileDigest(make([]byte, fixtureSourceBytes)), testFileDigest(nil)
	rows := make([]any, 0, len(names)+1)
	for i, name := range names {
		pin := empty
		if i < fixtureLargeFiles {
			pin = large
		}
		rows = append(rows, document{"repository": referenceRepo, "commit": revision, "path": name, "sha256": pin})
	}
	state := document{"sources": rows, "source_repository": referenceRepo, "base_revision": revision, "checkout_state": "modified"}
	if _, err := store.goSourcePins(t.Context(), state, true); err != nil {
		t.Fatalf("Go source at the file-count and byte limits was refused: %v", err)
	}
	last := len(names) - 1
	writeCaptureFile(t, store.root, names[last], []byte("x"))
	object(rows[last])["sha256"] = testFileDigest([]byte("x"))
	if _, err := store.goSourcePins(t.Context(), state, true); !errors.Is(err, refusal("implementation source budget exceeded or a source file is unavailable")) {
		t.Fatalf("Go source one byte over the limit returned %v", err)
	}
	extra := fixtureSourcePath(folder, ".go", len(names))
	writeCaptureFile(t, store.root, extra, nil)
	state["sources"] = append(rows, document{"repository": referenceRepo, "commit": revision, "path": extra, "sha256": empty})
	if _, err := store.goSourcePins(t.Context(), state, true); !errors.Is(err, refusal("Go source inventory is empty or oversized")) {
		t.Fatalf("Go source one file over the limit returned %v", err)
	}
}

func newCaptureLimitStore(t *testing.T, root string) evidenceStore {
	t.Helper()
	repo, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	return evidenceStore{root: root, repo: repo}
}

func writeSourceLimitFixture(t *testing.T, root, folder, extension string) []string {
	t.Helper()
	paths := make([]string, fixtureSourceCount)
	if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(folder)), 0o700); err != nil {
		t.Fatal(err)
	}
	for i := range paths {
		paths[i] = fixtureSourcePath(folder, extension, i)
		name := filepath.Join(root, filepath.FromSlash(paths[i]))
		if err := os.WriteFile(name, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		// Sparse fixtures reach 128 MiB without writing that much to disk.
		if i < fixtureLargeFiles {
			if err := os.Truncate(name, fixtureSourceBytes); err != nil {
				t.Fatal(err)
			}
		}
	}
	return paths
}

func fixtureSourcePath(folder, extension string, index int) string {
	return path.Join(folder, fmt.Sprintf("fixture-%05d%s", index, extension))
}
