package researchcapture

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReplayInputsRequireExactContainedRegularBytes(t *testing.T) {
	t.Parallel()
	root, name := newCaptureTestRoot(t, testCoverageFamily)
	store := openRetainedStore(t, root, name)
	const input = "examples/fixture.sdl.yaml"
	const inventory = "inputs.json"
	content := []byte("name: fixture\n")
	writeCaptureFile(t, root, input, content)
	raw := mustFixtureJSON(t, document{"version": 1, "files": []any{document{"path": input, "sha256": testFileDigest(content)}}})
	writeCaptureFile(t, root, inventory, raw)
	opts := captureOptions{replayInputs: inventory, replayInputsSHA: testFileDigest(raw)}
	pins, err := store.replayInputPins(opts)
	if err != nil || pins[input] != testFileDigest(content) {
		t.Fatalf("input pins %v, %v", pins, err)
	}
	for _, spec := range []struct{ name, file, digest string }{
		{"escaping", "../outside", testFileDigest(content)},
		{"secret", "implementations/.secrets/entry", testFileDigest(content)},
		{"unapproved-tree", ".git/config", testFileDigest(content)},
		{"wrong-digest", input, testFileDigest([]byte("other"))},
	} {
		t.Run(spec.name, func(t *testing.T) {
			data := mustFixtureJSON(t, document{"version": 1, "files": []any{document{"path": spec.file, "sha256": spec.digest}}})
			writeCaptureFile(t, root, inventory, data)
			if _, err := store.replayInputPins(captureOptions{replayInputs: inventory, replayInputsSHA: testFileDigest(data)}); err == nil {
				t.Fatal("an unsafe or unbound replay input was admitted")
			}
		})
	}
	writeCaptureFile(t, root, inventory, raw)
	if err := os.Remove(filepath.Join(root, input)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(inventory, filepath.Join(root, input)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.replayInputPins(opts); err == nil {
		t.Fatal("a linked replay input was admitted")
	}
	if _, err := store.replayInputPins(captureOptions{replayInputs: inventory}); err == nil {
		t.Fatal("an unpinned input inventory was admitted")
	}
}
