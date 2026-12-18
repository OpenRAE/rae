package release

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime/debug"
	"testing"
)

func TestNativePackagingRefusesMissingRequiredInputs(t *testing.T) {
	for _, kind := range []string{"binary-parent", "binary", "source", "license", "notices", "toolchain"} {
		t.Run(kind, func(t *testing.T) {
			f := nativeFixture(t)
			root, bin := t.TempDir(), t.TempDir()
			binary := filepath.Join(bin, f.profile.Binary)
			writeFixture(t, binary, []byte("executable"))
			writeFixture(t, filepath.Join(root, "LICENSE"), []byte("license"))
			writeFixture(t, filepath.Join(root, "THIRD_PARTY_NOTICES.md"), []byte("notices"))
			binary, root = removePackagingInput(t, kind, binary, root)
			data, record, err := packageExecutable(t.Context(), binary, root, f.profile, &debug.BuildInfo{})
			if err == nil || len(data) != 0 || record != (asset{}) {
				t.Fatalf("missing %s accepted: %v", kind, err)
			}
		})
	}
}

func removePackagingInput(t *testing.T, kind, binary, root string) (string, string) {
	t.Helper()
	var remove string
	switch kind {
	case "binary-parent":
		binary = filepath.Join(t.TempDir(), "absent", "raes-mcp")
	case "binary":
		remove = binary
	case "source":
		root = filepath.Join(root, "absent")
	case "license":
		remove = filepath.Join(root, "LICENSE")
	case "notices":
		remove = filepath.Join(root, "THIRD_PARTY_NOTICES.md")
	case "toolchain":
		t.Setenv("PATH", t.TempDir())
	}
	if remove != "" {
		if err := os.Remove(remove); err != nil {
			t.Fatal(err)
		}
	}
	return binary, root
}

func TestNativeExtractionRejectsInvalidOrRepeatedOutputs(t *testing.T) {
	destination := filepath.Join(t.TempDir(), "extracted")
	if err := extractArchive(t.Context(), []byte("invalid gzip"), destination); failureCode(err) != "admission-archive-invalid" {
		t.Fatalf("invalid archive accepted: %v", err)
	}
	if err := extractArchive(t.Context(), nil, destination); failureCode(err) != "release-output-unavailable" {
		t.Fatalf("existing extraction output accepted: %v", err)
	}
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	sink := extractionSink{root: root}
	if _, checkErr := sink.File("short", bytes.NewReader([]byte("x")), 2); checkErr == nil {
		t.Fatal("short archive entry accepted")
	}
	if _, checkErr := sink.File("short", bytes.NewReader(nil), 0); checkErr == nil {
		t.Fatal("duplicate archive entry accepted")
	}
	if checkErr := sink.Symlink("link", "outside"); failureCode(checkErr) != "admission-archive-invalid" {
		t.Fatalf("archive link accepted: %v", checkErr)
	}
}

func TestNativeReservedOutputsRefuseAbsentParentsAndUnsafeNames(t *testing.T) {
	for _, path := range []string{filepath.Join(t.TempDir(), "absent", "dist"), filepath.Join(t.TempDir(), "a=b")} {
		if output, err := reserveOutput(path); err == nil || output != nil {
			t.Fatalf("unsafe output accepted: %v", err)
		}
	}
}
