package researchcapture

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildClosureRequiresExactUnlinkedRegularBytes(t *testing.T) {
	root := t.TempDir()
	name := filepath.Join(root, "build.json")
	raw := []byte(`{"Standard":true}`)
	if err := os.WriteFile(name, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readBuildClosure(name, digest(raw)); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct{ name, pin string }{{"relative.json", digest(raw)}, {name, strings.Repeat("0", 64)}, {root, digest(raw)}} {
		if _, err := readBuildClosure(row.name, row.pin); err == nil {
			t.Fatal("unsafe build closure admitted")
		}
	}
	link := filepath.Join(root, "linked")
	if err := os.Symlink(name, link); err != nil {
		t.Fatal(err)
	}
	if _, err := readBuildClosure(link, digest(raw)); err == nil {
		t.Fatal("linked build closure admitted")
	}
}
func TestPreparationArgumentsRequireUniquePinnedClosures(t *testing.T) {
	valid := []string{"--output-dir", "prepared", "--build-closure", "/tmp/build.json=" + strings.Repeat("a", 64)}
	opts, err := parseCaptureOptions(prepareCommand, valid)
	if err != nil || len(opts.buildClosures) != 1 {
		t.Fatalf("options: %v", err)
	}
	if _, err := parseCaptureOptions(prepareCommand, append(valid, "--build-closure", valid[3])); err == nil {
		t.Fatal("duplicate build closure admitted")
	}
	for _, value := range []string{"relative=pin", "/tmp/build.json=pin", "/tmp/build.json"} {
		if _, err := parseCaptureOptions(prepareCommand, []string{"--build-closure", value}); err == nil {
			t.Fatal("unbound build closure admitted")
		}
	}
}

func TestPreparedInputsUseAtomicPrivateStaging(t *testing.T) {
	root := t.TempDir()
	store := openRetainedStore(t, root, testFormalFamily)
	files := map[string][]byte{snapshotFile: []byte("{}"), analysisFile: []byte("{}"), runFile: []byte("{}"), sourceInventoryFile: []byte("{}")}
	if err := store.writePrepared(t.Context(), "prepared/family", files); err != nil {
		t.Fatal(err)
	}
	if err := store.writePrepared(t.Context(), "prepared/family", files); err != nil {
		t.Fatal(err)
	}
	files[snapshotFile] = []byte("changed")
	if err := store.writePrepared(t.Context(), "prepared/family", files); err == nil {
		t.Fatal("prepared observations were overwritten")
	}
	info, err := os.Stat(filepath.Join(root, stageRoot))
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatal("unsafe prepared staging directory")
	}
}
