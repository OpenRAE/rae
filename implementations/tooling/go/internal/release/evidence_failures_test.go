package release

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
)

func TestNativeEvidenceWriterRefusesUnusableOrExistingOutputs(t *testing.T) {
	for _, kind := range []string{"tag", "module", "digest", "sidecar", "workflow", "toolchain", "inventory", "index", "subjects"} {
		t.Run(kind, func(t *testing.T) {
			f := nativeFixture(t)
			opts := commandContextFixture(t, f)
			result := buildResult{subjects: f.index.Subjects, info: &debug.BuildInfo{GoVersion: "go1.27.5", Main: debug.Module{Path: f.profile.ModulePath}, Settings: []debug.BuildSetting{{Key: "CGO_ENABLED", Value: "0"}, {Key: "GOOS", Value: "linux"}, {Key: "GOARCH", Value: "amd64"}}}, mod: []byte("module " + f.profile.ModulePath + "\ngo 1.27.5\n"), toolchain: "1.27.5"}
			dir := t.TempDir()
			mutateEvidenceWriter(t, kind, dir, &opts, &f.identity, &result)
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = root.Close() }()
			if checkErr := writeReleaseEvidence(opts, f.identity, f.profile, f.policy, root, result); checkErr == nil {
				t.Fatalf("unusable %s accepted", kind)
			}
		})
	}
}

func mutateEvidenceWriter(t *testing.T, kind, dir string, opts *options, identity *releaseIdentity, result *buildResult) {
	t.Helper()
	switch kind {
	case "tag":
		identity.Tag = "invalid"
	case "module":
		result.mod = []byte("invalid")
	case "digest":
		result.subjects[0].File.SHA256 = "invalid"
	case "sidecar":
		writeFixture(t, filepath.Join(dir, result.subjects[0].File.Filename+".cdx.json"), []byte("original"))
	case "workflow":
		opts.repo = t.TempDir()
	case "toolchain":
		result.toolchain = "1.0.0"
	case "inventory":
		writeFixture(t, filepath.Join(dir, inventoryFilename), []byte("original"))
	case "index":
		writeFixture(t, filepath.Join(dir, indexFilename), []byte("original"))
	case "subjects":
		result.subjects[0].Executable = result.subjects[1].Executable
	}
}

func TestNativeDocumentsAndOutputsRefuseUnsafeBytes(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	writeFixture(t, filepath.Join(dir, "invalid.json"), []byte{'{', '"', 'x', '"', ':', '"', 0xff, '"', '}'})
	if _, checkErr := readDocument(root, "invalid.json", "oversized", "unparsable"); failureCode(checkErr) != "unparsable" {
		t.Fatalf("invalid UTF-8 accepted: %v", checkErr)
	}
	if _, checkErr := openRegular(root, "../outside"); failureCode(checkErr) != "release-path-unsafe" {
		t.Fatalf("parent traversal accepted: %v", checkErr)
	}
	if checkErr := writeNew(root, "a=b", nil); failureCode(checkErr) != "release-path-unsafe" {
		t.Fatalf("unsafe output name accepted: %v", checkErr)
	}
	records := []asset{{Filename: "archive", Size: 0, SHA256: strings.Repeat("a", 64)}}
	if checkErr := writeHandoff(filepath.Join(dir, "a=b"), records); failureCode(checkErr) != "admission-publication-output-unsafe" {
		t.Fatalf("unsafe handoff path accepted: %v", checkErr)
	}
	if checkErr := writeNewJSON(root, "invalid.json", func() {}); checkErr == nil {
		t.Fatal("unencodable output accepted")
	}
}
